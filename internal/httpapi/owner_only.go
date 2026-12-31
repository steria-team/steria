package httpapi

import (
	"github.com/steria-team/steria/internal/auth"
	"net/http"
	"regexp"
	"strings"
)

const ownerGateHeader = "X-Steria-Owner-Gate"

var canonicalSession = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)

func ownerSessionStatus(visitors *auth.Service, r *http.Request) int {
	values := r.Header.Values("Authorization")
	if len(values) != 1 || visitors == nil {
		return http.StatusUnauthorized
	}
	token, ok := strings.CutPrefix(values[0], "Bearer ")
	if !ok || len(token) > 4096 || !canonicalSession.MatchString(token) {
		return http.StatusUnauthorized
	}
	if user, valid := visitors.User(token); !valid || user == "" {
		return http.StatusUnauthorized
	}
	if !visitors.Owner(token) {
		return http.StatusForbidden
	}
	return http.StatusOK
}
func writeOwnerGateDenied(w http.ResponseWriter, status int) {
	privateOwnerHeaders(w.Header())
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set(ownerGateHeader, "denied")
	w.Header().Set("Access-Control-Expose-Headers", ownerGateHeader)
	reason := "owner_session_required"
	msg := "Owner sign-in required"
	if status == http.StatusForbidden {
		reason = "owner_access_denied"
		msg = "Owner access required"
	}
	writeJSON(w, status, map[string]any{"reason": reason, "message": map[string]string{"Error": msg}})
}
func privateOwnerHeaders(h http.Header) {
	h.Set("Cache-Control", "private, no-store, max-age=0")
	h.Set("Pragma", "no-cache")
	h.Set("Expires", "0")
	h.Set("Surrogate-Control", "no-store")
	h.Set("CDN-Cache-Control", "no-store")
	exists := false
	for _, v := range h.Values("Vary") {
		for _, piece := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(piece), "Authorization") {
				exists = true
			}
		}
	}
	if !exists {
		h.Add("Vary", "Authorization")
	}
}

// Existing photo proxy and search handlers set public cache headers. Override
// at the final write, not just at middleware entry. No streaming endpoints.
type privateOwnerWriter struct {
	http.ResponseWriter
	wrote         bool
	compatibility bool
}

func (w *privateOwnerWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	// Preserve old exact "no-store" header for compatibility when already
	// non-cacheable; it forbids both private and shared storage.
	alreadyNoStore := w.compatibility && w.Header().Get("Cache-Control") == "no-store"
	privateOwnerHeaders(w.Header())
	if alreadyNoStore {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.wrote = true
	w.ResponseWriter.WriteHeader(status)
}
func (w *privateOwnerWriter) Write(p []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}
func publicOwnerRoute(r *http.Request) bool {
	// Decode and cleaning discrepancies never create an auth exemption:
	// canonical literal path only, no path parameters or escaped separators.
	if r.URL.EscapedPath() != r.URL.Path {
		return false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		switch r.URL.Path {
		case "/test", "/v1/version", "/v1/auth", "/v1/auth/owner":
			return true
		}
		if r.Method == http.MethodGet && (r.URL.Path == "/v1/auth/start" || r.URL.Path == CallbackPath) {
			return true
		}
	case http.MethodPost:
		if r.URL.Path == "/v1/auth/session" {
			return true
		}
	}
	return false
}
func ownerOnlyHandler(next http.Handler, visitors *auth.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		// CORS never invokes an application data handler or authenticates a
		// visitor. Broad method advertisement is not route authorization.
		if r.Method == http.MethodOptions {
			privateOwnerHeaders(w.Header())
			preflight("GET, HEAD, POST, OPTIONS")(w, r)
			return
		}
		if !publicOwnerRoute(r) {
			status := ownerSessionStatus(visitors, r)
			if status != http.StatusOK {
				writeOwnerGateDenied(w, status)
				return
			}
			// No URL session token, even alongside a valid header.
			for key := range r.URL.Query() {
				switch strings.ToLower(key) {
				case "token", "session", "authorization", "access_token":
					privateOwnerHeaders(w.Header())
					writeError(w, http.StatusBadRequest, "Session accepted only in Authorization header")
					return
				}
			}
		}
		privateOwnerHeaders(w.Header())
		writer := &privateOwnerWriter{ResponseWriter: w}
		next.ServeHTTP(writer, r)
		if !writer.wrote {
			privateOwnerHeaders(writer.Header())
		}
	})
}

// Keep legacy public behavior during rollout but never cache responses to
// active owner bearer requests. This lets the new UI verify authenticated
// media transport before server-side enforcement is switched on.
func ownerPrivacyCompatibility(next http.Handler, visitors *auth.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ownerSessionStatus(visitors, r) != http.StatusOK {
			next.ServeHTTP(w, r)
			return
		}
		privateOwnerHeaders(w.Header())
		writer := &privateOwnerWriter{ResponseWriter: w, compatibility: true}
		next.ServeHTTP(writer, r)
		if !writer.wrote {
			privateOwnerHeaders(writer.Header())
		}
	})
}

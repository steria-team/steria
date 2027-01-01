package httpapi

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/auth"
)

// Guests may read, as the owner asked on 1 January 2027: whoever signs in
// with Yandex sees the whole collected catalogue and can start nothing that
// costs money. It is on by default. PUBLIC_READ_ONLY_ENABLED=false or
// PUBLIC_READ_ONLY_EMERGENCY_OFF=true leaves only the owner, and so does any
// value that is not understood. Without the owner mode there are no guests.
func guestReadsEnabled() bool {
	flag, off := os.Getenv("PUBLIC_READ_ONLY_ENABLED"), os.Getenv("PUBLIC_READ_ONLY_EMERGENCY_OFF")
	return (flag == "" || flag == "true") && (off == "" || off == "false") && auth.OwnerOnlyEnabled()
}

type publicReadKind string

const (
	publicCities    publicReadKind = "cities"
	publicFeed      publicReadKind = "feed"
	publicMap       publicReadKind = "map"
	publicOSMSearch publicReadKind = "osm_search"
	publicOSMDetail publicReadKind = "osm_detail"
	publicCard      publicReadKind = "card"
	publicHouseRead publicReadKind = "house"
	publicLegacyID  publicReadKind = "legacy_id"
	publicNearby    publicReadKind = "nearby"
	publicArchitect publicReadKind = "architect"
	publicSuggest   publicReadKind = "suggest"
	publicUnified   publicReadKind = "unified"
	publicPurpose   publicReadKind = "purpose"
	publicBiography publicReadKind = "biography"
	publicPhoto     publicReadKind = "photo"
	publicDrawing   publicReadKind = "drawing"
)

type publicReadRoute struct {
	kind    publicReadKind
	id      string
	variant string
	query   []string
}

var publicID = regexp.MustCompile(`^[A-Za-z0-9:_-]{1,120}$`)

// Classify only canonical literal paths and methods. Never forward an
// ambiguous path to ServeMux's redirect/cleaning machinery as a guest.
func publicRoute(r *http.Request) (publicReadRoute, bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead ||
		r.URL.EscapedPath() != r.URL.Path || path.Clean(r.URL.Path) != r.URL.Path {
		return publicReadRoute{}, false
	}
	switch r.URL.Path {
	case "/v1/cities":
		return publicReadRoute{kind: publicCities}, true
	case "/v1/city/houses":
		return publicReadRoute{kind: publicFeed, query: []string{"city", "offset", "limit"}}, true
	case "/v1/map/features":
		return publicReadRoute{kind: publicMap, query: []string{"city", "bbox", "zoom"}}, true
	case "/v1/osm/search":
		return publicReadRoute{kind: publicOSMSearch, query: []string{"city", "q", "limit"}}, true
	case "/v1/house":
		return publicReadRoute{kind: publicHouseRead, query: []string{"city", "address"}}, true
	case "/v1/house/nearby":
		return publicReadRoute{kind: publicNearby, query: []string{"city", "address", "feature_id", "lat", "lon"}}, true
	case "/v1/architect":
		return publicReadRoute{kind: publicArchitect, query: []string{"city", "name"}}, true
	case "/v1/suggest":
		return publicReadRoute{kind: publicSuggest, query: []string{"city", "q"}}, true
	case "/v1/architect/biography":
		return publicReadRoute{kind: publicBiography, query: []string{"city", "name"}}, true
	}
	pieces := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if len(pieces) < 3 || len(pieces) > 4 || pieces[0] != "v1" || !publicID.MatchString(pieces[2]) {
		return publicReadRoute{}, false
	}
	if len(pieces) == 3 {
		switch pieces[1] {
		case "feature":
			return publicReadRoute{kind: publicCard, id: pieces[2], query: []string{"city", "enrichment"}}, true
		case "building-research":
			return publicReadRoute{kind: publicUnified, id: pieces[2], query: []string{"city", "accuracy"}}, true
		case "purpose":
			return publicReadRoute{kind: publicPurpose, id: pieces[2]}, true
		case "photo":
			return publicReadRoute{kind: publicPhoto, id: pieces[2], variant: "photo"}, true
		case "illustration":
			return publicReadRoute{kind: publicDrawing, id: pieces[2], variant: "classic", query: []string{"city", "feature_id", "v"}}, true
		}
	} else {
		switch pieces[1] {
		case "feature":
			if pieces[3] == "osm" {
				return publicReadRoute{kind: publicOSMDetail, id: pieces[2], query: []string{"city"}}, true
			}
		case "house":
			if pieces[2] == "id" && legacyShareID.MatchString(pieces[3]) {
				return publicReadRoute{kind: publicLegacyID, id: pieces[3], query: []string{"city"}}, true
			}
		case "illustration":
			if pieces[3] == "beta" || pieces[3] == "approximate" {
				return publicReadRoute{kind: publicDrawing, id: pieces[2], variant: pieces[3], query: []string{"city", "feature_id", "v"}}, true
			}
		}
	}
	return publicReadRoute{}, false
}

func queryCredentials(r *http.Request) bool {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return true
	}
	for k, values := range q {
		switch strings.ToLower(k) {
		case "token", "session", "session_token", "authorization", "access_token":
			return true
		case "code", "state", "signin", "provider", "challenge":
			if strings.HasPrefix(r.URL.Path, "/v1/auth/") && len(values) != 1 {
				return true
			}
		}
	}
	return false
}

func validPublicQuery(r *http.Request, route publicReadRoute) bool {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		return false
	}
	for _, name := range []string{"X-HTTP-Method-Override", "X-Method-Override", "X-HTTP-Method"} {
		if len(r.Header.Values(name)) != 0 {
			return false
		}
	}
	for k, v := range q {
		if len(v) != 1 || !containsPublicKey(route.query, k) {
			return false
		}
	}
	return true
}
func containsPublicKey(keys []string, k string) bool {
	for _, key := range keys {
		if key == k {
			return true
		}
	}
	return false
}

// Internal buffer is bounded and used only for the explicitly listed local
// read handlers. Their output is never sent directly to a guest.
const publicResponseMax = 32 << 20

type publicCapture struct {
	header   http.Header
	body     bytes.Buffer
	status   int
	overflow bool
}

func (c *publicCapture) Header() http.Header { return c.header }
func (c *publicCapture) WriteHeader(n int) {
	if c.status == 0 {
		c.status = n
	}
}
func (c *publicCapture) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	if c.overflow || len(p) > publicResponseMax-c.body.Len() {
		c.overflow = true
		return 0, errors.New("public read response too large")
	}
	return c.body.Write(p)
}

// Guests share the disk readers of the map with the owner, so only a few of
// their requests work at once. The others wait a little and then are asked to
// come back. Pictures have their own places: Commons may answer slowly.
const (
	guestReadSlots  = 2
	guestMediaSlots = 8
)

var guestSlotWait = 5 * time.Second

func guestSlot(w http.ResponseWriter, r *http.Request, slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	default:
	}
	timer := time.NewTimer(guestSlotWait)
	defer timer.Stop()
	select {
	case slots <- struct{}{}:
		return true
	case <-timer.C:
		w.Header().Set("Retry-After", "2")
		writePublicJSON(w, r, http.StatusServiceUnavailable, map[string]string{"message": "busy, try again"})
	case <-r.Context().Done():
	}
	return false
}

// guestReadHandler deliberately separates guest and owner routes before any
// content router, private cache or mutation handler. A guest is somebody
// signed in with Yandex who is not the owner; without a valid session nothing
// but the sign-in is open.
func guestReadHandler(local, private http.Handler, visitors *auth.Service, reads *cityLocalReads) http.Handler {
	readSlots, mediaSlots := make(chan struct{}, guestReadSlots), make(chan struct{}, guestMediaSlots)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		privateOwnerHeaders(w.Header())
		if queryCredentials(r) {
			writeError(w, http.StatusBadRequest, "Session accepted only in Authorization header")
			return
		}
		if r.Method == http.MethodOptions || publicOwnerRoute(r) {
			private.ServeHTTP(w, r)
			return
		}
		status := ownerSessionStatus(visitors, r)
		if status == http.StatusOK {
			private.ServeHTTP(w, r)
			return
		}
		route, ok := publicRoute(r)
		if status == http.StatusForbidden && !visitors.Yandex(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")) {
			status = http.StatusUnauthorized
		}
		if !ok || status != http.StatusForbidden {
			writeOwnerGateDenied(w, status)
			return
		}
		if !validPublicQuery(r, route) {
			writeError(w, http.StatusBadRequest, "invalid public read")
			return
		}
		media := route.kind == publicPhoto || route.kind == publicDrawing
		slots := readSlots
		if media {
			slots = mediaSlots
		}
		if !guestSlot(w, r, slots) {
			return
		}
		defer func() { <-slots }()
		if reads != nil && (route.kind == publicMap || route.kind == publicFeed) {
			servePublicCityRead(w, r, route, *reads)
			return
		}
		if local == nil {
			writeError(w, http.StatusServiceUnavailable, "public data unavailable")
			return
		}
		// A guest never carries a bearer, cookie, explicit intent, or an
		// implicit POST through the private data handlers. HEAD is projected
		// from the same GET and suppresses the final response body.
		read := r.Clone(r.Context())
		read.Method = http.MethodGet
		read.Header = make(http.Header)
		read.Body = http.NoBody
		c := &publicCapture{header: make(http.Header)}
		local.ServeHTTP(c, read)
		if media {
			writeGuestPicture(w, r, c)
			return
		}
		if c.overflow {
			writeError(w, http.StatusServiceUnavailable, "public data unavailable")
			return
		}
		if c.status != http.StatusOK {
			// Non-ready internal purpose/biography jobs are not public
			// workflow statuses. Guests just lack a stored result.
			if (route.kind == publicPurpose || route.kind == publicBiography) &&
				(c.status == http.StatusAccepted || c.status == http.StatusTooManyRequests || c.status == http.StatusBadGateway || c.status == http.StatusServiceUnavailable) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			// The original SPB address lookup uses 500 for a missing or
			// ambiguous address, not an internal failure. Public guests receive
			// ordinary 404 without the legacy message containing input text.
			if route.kind == publicHouseRead && c.status == http.StatusInternalServerError &&
				(read.URL.Query().Get("city") == "" || read.URL.Query().Get("city") == "spb") {
				writePublicJSON(w, r, http.StatusNotFound, map[string]string{"message": "building not found"})
				return
			}
			switch c.status {
			case http.StatusNoContent:
				w.WriteHeader(http.StatusNoContent)
			case http.StatusBadRequest, http.StatusNotFound, http.StatusTooManyRequests, http.StatusServiceUnavailable:
				writePublicJSON(w, r, c.status, map[string]string{"message": http.StatusText(c.status)})
			default:
				writePublicJSON(w, r, http.StatusServiceUnavailable, map[string]string{"message": "public data unavailable"})
			}
			return
		}
		out, allowed := projectPublicRead(route, c.body.Bytes())
		if !allowed {
			if route.kind == publicPurpose || route.kind == publicBiography {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			writePublicJSON(w, r, http.StatusServiceUnavailable, map[string]string{"message": "public data unavailable"})
			return
		}
		// The attribution header is generated locally by the existing
		// city/legacy handlers. No private, cache or provider headers pass.
		if credit := c.header.Get("X-Data-Attribution"); credit != "" {
			w.Header().Set("X-Data-Attribution", credit)
			w.Header().Set("Access-Control-Expose-Headers", "X-Data-Attribution")
		}
		writePublicJSON(w, r, http.StatusOK, out)
	})
}

// writeGuestPicture passes a finished photo or drawing. A guest cannot start
// or follow a drawing, so for them one that is not ready does not exist.
func writeGuestPicture(w http.ResponseWriter, r *http.Request, c *publicCapture) {
	kind := c.header.Get("Content-Type")
	switch {
	case !c.overflow && c.status == http.StatusOK && strings.HasPrefix(kind, "image/"):
	case !c.overflow && c.status == http.StatusBadGateway:
		writePublicJSON(w, r, http.StatusBadGateway, map[string]string{"message": "could not load the picture"})
		return
	default:
		writePublicJSON(w, r, http.StatusNotFound, map[string]string{"message": "no such picture"})
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if link := c.header.Get("Link"); link != "" {
		w.Header().Set("Link", link)
	}
	w.Header().Set("Content-Length", strconv.Itoa(c.body.Len()))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(c.body.Bytes())
	}
}

func writePublicJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	// Encode before status in case a projected value cannot be serialized.
	b, e := json.Marshal(payload)
	if e != nil || len(b) > publicResponseMax {
		status = http.StatusServiceUnavailable
		b = []byte(`{"message":"public data unavailable"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Add("Vary", "Accept-Encoding")
	compress := len(b) > 1024 && acceptsGzip(r.Header.Get("Accept-Encoding"))
	if compress {
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	if !compress {
		_, _ = w.Write(b)
		return
	}
	compressed := gzipWriters.Get().(*gzip.Writer)
	defer gzipWriters.Put(compressed)
	compressed.Reset(w)
	_, _ = compressed.Write(b)
	_ = compressed.Close()
}

package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func addUnifiedResearch(mux *http.ServeMux, m *citymap.Map, index *houses.Index, purposes Purposes, visitors *auth.Service) {
	const path = "/v1/building-research/{id}"
	purpose := func(h houses.House) *houses.Purpose {
		if purposes == nil {
			return h.KnownPurpose()
		}
		p, _ := purposes.Look(h)
		return p
	}
	addUnifiedExperiment(mux, m, index, purpose, visitors)
	serve := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		city, id := r.URL.Query().Get("city"), r.PathValue("id")
		accuracy, validAccuracy := citymap.UnifiedAccuracy(r.URL.Query().Get("accuracy"))
		if !validAccuracy {
			writeError(w, 400, "unsupported accuracy")
			return
		}
		if city == "" || !citymap.ValidCity(city) {
			writeError(w, http.StatusBadRequest, "unsupported city")
			return
		}
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		user, owner := "", false
		if token != "" && visitors != nil {
			if uid, ok := visitors.User(token); ok {
				user, owner = uid, visitors.Owner(token)
			}
		}
		if r.Method == http.MethodPost {
			if user == "" {
				writeError(w, http.StatusUnauthorized, "sign in to find building facts")
				return
			}
			if !explicitPaidAdmission(w, r) {
				return
			}
			d, status, e := m.UnifiedStart(city, id, user, owner, index, purpose)
			if e != nil {
				writeError(w, http.StatusServiceUnavailable, "building research unavailable")
				return
			}
			if status == 404 {
				writeError(w, status, "building not found")
				return
			}
			if status == 202 {
				w.Header().Set("Retry-After", "3")
			}
			writeJSON(w, status, citymap.ProjectUnifiedAccuracy(d, accuracy))
			return
		}
		d, ok := m.UnifiedRead(city, id, user, owner, index, purpose)
		if !ok {
			writeError(w, http.StatusNotFound, "building not found")
			return
		}
		writeJSON(w, http.StatusOK, citymap.ProjectUnifiedAccuracy(d, accuracy))
	}
	mux.HandleFunc("GET "+path, serve)
	mux.HandleFunc("POST "+path, serve)
	mux.HandleFunc("OPTIONS "+path, preflight("GET, HEAD, POST, OPTIONS"))
	mux.HandleFunc("GET /v1/admin/building-research/usage", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || visitors == nil || !visitors.Owner(token) {
			writeError(w, http.StatusForbidden, "owner required")
			return
		}
		offset, limit := 0, 100
		var e error
		if r.URL.Query().Has("offset") {
			offset, e = strconv.Atoi(r.URL.Query().Get("offset"))
			if e != nil || offset < 0 {
				writeError(w, 400, "invalid offset")
				return
			}
		}
		if r.URL.Query().Has("limit") {
			limit, e = strconv.Atoi(r.URL.Query().Get("limit"))
			if e != nil || limit < 1 || limit > 200 {
				writeError(w, 400, "invalid limit")
				return
			}
		}
		d, ok := m.UnifiedUsage(r.URL.Query().Get("day"), offset, limit)
		if !ok {
			writeError(w, 404, "usage unavailable")
			return
		}
		writeJSON(w, 200, d)
	})
	mux.HandleFunc("OPTIONS /v1/admin/building-research/usage", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("GET /v1/admin/building-research/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || visitors == nil || !visitors.Owner(token) {
			writeError(w, 403, "owner required")
			return
		}
		d, ok := m.UnifiedJobTrace(r.PathValue("id"))
		if !ok {
			writeError(w, 404, "job unavailable")
			return
		}
		writeJSON(w, 200, d)
	})
	mux.HandleFunc("OPTIONS /v1/admin/building-research/jobs/{id}", preflight("GET, HEAD, OPTIONS"))
}

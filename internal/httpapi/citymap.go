package httpapi

import (
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"net/http"
	"strconv"
	"strings"
)

func addCityMap(mux *http.ServeMux, m *citymap.Map, illustrator Illustrator, purposes Purposes, visitors *auth.Service) {
	mux.HandleFunc("GET /v1/cities", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]any{"cities": m.Cities()}) })
	mux.HandleFunc("GET /v1/map/features", func(w http.ResponseWriter, r *http.Request) {
		city := r.URL.Query().Get("city")
		if !citymap.ValidCity(city) {
			writeError(w, 400, "unsupported city")
			return
		}
		pieces := strings.Split(r.URL.Query().Get("bbox"), ",")
		var b citymap.Bounds
		if len(pieces) != 4 {
			writeError(w, 400, "bbox must be west,south,east,north")
			return
		}
		for i, p := range pieces {
			v, err := strconv.ParseFloat(p, 64)
			if err != nil {
				writeError(w, 400, "invalid bbox")
				return
			}
			b[i] = v
		}
		zoom, err := strconv.Atoi(r.URL.Query().Get("zoom"))
		if err != nil || zoom < 1 || zoom > 22 || !b.Valid() {
			writeError(w, 400, "invalid bbox or zoom")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mapAttribution(w)
		writeJSON(w, 200, m.Features(city, b, zoom))
	})
	for _, method := range []string{"GET /v1/feature/{id}", "POST /v1/feature/{id}/research"} {
		mux.HandleFunc(method, func(w http.ResponseWriter, r *http.Request) {
			city := r.URL.Query().Get("city")
			if !citymap.ValidCity(city) {
				writeError(w, 400, "unsupported city")
				return
			}
			id := r.PathValue("id")
			w.Header().Set("Cache-Control", "no-store")
			detail, ok := m.Detail(city, id)
			if !ok {
				writeError(w, 404, "feature not found")
				return
			}
			status := 200
			if r.Method == http.MethodPost {
				token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
				if visitors == nil {
					writeError(w, 401, "sign in to research")
					return
				}
				user, ok := visitors.User(token)
				if !ok {
					writeError(w, 401, "sign in to research")
					return
				}
				var err error
				detail, status, err = m.Start(r.Context(), city, id, user)
				if err != nil {
					writeError(w, 500, "research unavailable")
					return
				}
			}
			if h, ok := detail.House.(houses.House); ok {
				detail.House = describe(illustrator, purposes, h)
			}
			if status == 202 {
				w.Header().Set("Retry-After", "3")
			}
			mapAttribution(w)
			writeJSON(w, status, detail)
		})
	}
	for _, path := range []string{"/v1/cities", "/v1/map/features", "/v1/feature/{id}", "/v1/feature/{id}/research"} {
		mux.HandleFunc("OPTIONS "+path, preflight("GET, POST, OPTIONS"))
	}
}

func mapAttribution(w http.ResponseWriter) {
	w.Header().Set("X-Data-Attribution", "(c) OpenStreetMap contributors; (c) how-old-is-this.house, 2024; ODbL 1.0")
	w.Header().Set("Access-Control-Expose-Headers", "X-Data-Attribution")
}

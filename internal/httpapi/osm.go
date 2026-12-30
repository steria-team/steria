package httpapi

import (
	"net/http"

	"github.com/steria-team/steria/internal/citymap"
)

func addOSMEnrichment(mux *http.ServeMux, m *citymap.Map) {
	if !m.OSMEnabled() && !m.OSMEnabledForCity("bangkok") {
		return
	}
	mux.HandleFunc("GET /v1/feature/{id}/osm", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		city := r.URL.Query().Get("city")
		if city != "samui" && city != "bangkok" {
			writeError(w, 400, "unsupported city")
			return
		}
		identity, ok := m.OSMDetail(city, r.PathValue("id"))
		if !ok {
			writeError(w, 404, "feature not found")
			return
		}
		mapCityAttribution(w, city)
		writeJSON(w, 200, identity)
	})
	mux.HandleFunc("OPTIONS /v1/feature/{id}/osm", preflight("GET, HEAD, OPTIONS"))
}

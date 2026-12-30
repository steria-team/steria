package httpapi

import (
	"github.com/steria-team/steria/internal/citymap"
	"net/http"
	"strings"
)

func cityArchitect(m *citymap.Map, illustrator Illustrator, purposes Purposes) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		city, name := r.URL.Query().Get("city"), r.URL.Query().Get("name")
		if strings.TrimSpace(name) == "" || len(name) > 2400 {
			writeError(w, 400, "name required")
			return
		}
		out, e := m.ArchitectWorks(city, name)
		if e != nil {
			writeError(w, 503, e.Error())
			return
		}
		if len(out.Works) == 0 {
			writeError(w, 404, "no building records with this exact architect credit")
			return
		}
		for i := range out.Works {
			out.Works[i] = describe(illustrator, purposes, out.Works[i])
		}
		mapCityAttribution(w, city)
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, out)
	}
}
func cityArchitectBiography(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if strings.TrimSpace(r.URL.Query().Get("name")) == "" {
		writeError(w, 400, "name required")
		return
	}
	writeError(w, 404, "architect identity and biography are not independently established in this city")
}

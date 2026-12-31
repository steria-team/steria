package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func addUnifiedExperiment(mux *http.ServeMux, m *citymap.Map, index *houses.Index, purpose func(houses.House) *houses.Purpose, visitors *auth.Service) {
	const route = "/v1/admin/building-research/experiment"
	owner := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		w.Header().Set("Cache-Control", "no-store")
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || len(r.Header.Values("Authorization")) != 1 || token == "" || visitors == nil || !visitors.Owner(token) {
			writeError(w, 403, "owner required")
			return "", false
		}
		user, ok := visitors.User(token)
		if !ok || m == nil {
			writeError(w, 503, "owner experiment unavailable")
			return "", false
		}
		return user, true
	}
	response := func(w http.ResponseWriter, s citymap.UnifiedExperimentState, e error) {
		if e != nil {
			code := 503
			if errors.Is(e, citymap.ErrUnifiedExperimentConflict) {
				code = 409
			} else if errors.Is(e, citymap.ErrUnifiedExperimentInvalid) {
				code = 400
			}
			writeError(w, code, e.Error())
			return
		}
		writeJSON(w, 200, s)
	}
	mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := owner(w, r); !ok {
			return
		}
		s, e := m.UnifiedExperimentStatus()
		response(w, s, e)
	})
	decode := func(w http.ResponseWriter, r *http.Request, v any, intent string) bool {
		if r.Header.Get("X-Steria-Intent") != intent {
			writeError(w, 428, "explicit owner action required")
			return false
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		d.DisallowUnknownFields()
		if r.URL.RawQuery != "" || d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
			writeError(w, 400, "invalid explicit action")
			return false
		}
		return true
	}
	mux.HandleFunc("POST "+route+"/begin", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := owner(w, r); !ok {
			return
		}
		var in struct {
			Budget  int  `json:"budget_milli_rub"`
			Confirm bool `json:"confirm"`
		}
		if !decode(w, r, &in, "explicit-experiment") {
			return
		}
		if !in.Confirm {
			writeError(w, 400, "confirmation required")
			return
		}
		s, e := m.UnifiedExperimentBegin(in.Budget)
		response(w, s, e)
	})
	mux.HandleFunc("POST "+route+"/{session}/stop", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := owner(w, r); !ok {
			return
		}
		var in struct {
			Confirm bool `json:"confirm"`
		}
		if !decode(w, r, &in, "explicit-experiment") {
			return
		}
		if !in.Confirm {
			writeError(w, 400, "confirmation required")
			return
		}
		s, e := m.UnifiedExperimentStop(r.PathValue("session"))
		response(w, s, e)
	})
	mux.HandleFunc("POST "+route+"/{session}/review", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := owner(w, r); !ok {
			return
		}
		var in struct {
			Confirm   bool   `json:"confirm"`
			JobID     string `json:"job_id"`
			Decision  string `json:"decision"`
			Field     string `json:"field"`
			SourceURL string `json:"source_url"`
		}
		if !decode(w, r, &in, "explicit-review") {
			return
		}
		if !in.Confirm {
			writeError(w, 400, "confirmation required")
			return
		}
		s, e := m.UnifiedExperimentReview(r.PathValue("session"), in.JobID, in.Decision, in.Field, in.SourceURL)
		response(w, s, e)
	})
	mux.HandleFunc("POST "+route+"/{session}/search", func(w http.ResponseWriter, r *http.Request) {
		user, ok := owner(w, r)
		if !ok {
			return
		}
		var in struct {
			Confirm    bool   `json:"confirm"`
			BuildingID string `json:"building_id"`
		}
		if !decode(w, r, &in, "explicit-search") {
			return
		}
		if !in.Confirm {
			writeError(w, 400, "confirmation required")
			return
		}
		d, status, e := m.UnifiedExperimentSearch(r.PathValue("session"), "msk", in.BuildingID, user, true, index, purpose)
		if e != nil {
			writeError(w, 503, "owner experiment unavailable")
			return
		}
		if status == 404 {
			writeError(w, 404, "building not found")
			return
		}
		writeJSON(w, status, citymap.ProjectUnifiedAccuracy(d, "expanded"))
	})
	mux.HandleFunc("OPTIONS "+route, preflight("GET, HEAD, OPTIONS"))
	for _, p := range []string{"/begin", "/{session}/stop", "/{session}/review", "/{session}/search"} {
		mux.HandleFunc("OPTIONS "+route+p, preflight("POST, OPTIONS"))
	}
}

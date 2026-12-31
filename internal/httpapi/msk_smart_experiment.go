package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/pictures"
)

type mskSmartExperimentService interface {
	MskSmartExperimentStatus() (pictures.MskSmartStatus, error)
	MskSmartExperiment(context.Context, string, string) (pictures.MskSmartStatus, error)
}

func addMskSmartExperiment(mux *http.ServeMux, illustrator Illustrator, visitors *auth.Service, maps *citymap.Map) {
	const route = "/v1/admin/msk-smart-experiment"
	const dispatch = route + "/start"
	owner := func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Cache-Control", "no-store")
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || visitors == nil || !visitors.Owner(token) {
			writeError(w, http.StatusForbidden, "owner required")
			return false
		}
		return true
	}
	stateResponse := func(w http.ResponseWriter, s pictures.MskSmartStatus) {
		for _, id := range s.AllowedIDs {
			if maps.MoscowSmartExperimentAddress(id) == "" {
				s.Enabled = false
			}
		}
		writeJSON(w, http.StatusOK, s)
	}
	mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		s, ok := illustrator.(mskSmartExperimentService)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "experiment unavailable")
			return
		}
		state, e := s.MskSmartExperimentStatus()
		if e != nil {
			writeError(w, http.StatusServiceUnavailable, "experiment journal unavailable")
			return
		}
		stateResponse(w, state)
	})
	mux.HandleFunc("POST "+dispatch, func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) || !explicitPaidAdmission(w, r) {
			return
		}
		var input struct {
			ID      string `json:"building_id"`
			Confirm bool   `json:"confirm"`
		}
		body := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
		body.DisallowUnknownFields()
		if r.URL.RawQuery != "" || body.Decode(&input) != nil || !input.Confirm || body.Decode(new(any)) != io.EOF {
			writeError(w, http.StatusBadRequest, "explicit experiment confirmation required")
			return
		}
		address := maps.MoscowSmartExperimentAddress(input.ID)
		if address == "" {
			writeError(w, http.StatusForbidden, "target not in exact development pack")
			return
		}
		s, ok := illustrator.(mskSmartExperimentService)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "experiment unavailable")
			return
		}
		_, e := s.MskSmartExperiment(r.Context(), input.ID, address)
		if e != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(e, pictures.ErrMskSmartDenied) {
				status = http.StatusForbidden
			}
			if errors.Is(e, pictures.ErrMskSmartLimit) {
				status = http.StatusConflict
			}
			writeError(w, status, e.Error())
			return
		}
		state, e := s.MskSmartExperimentStatus()
		if e != nil {
			writeError(w, http.StatusServiceUnavailable, "experiment journal unavailable")
			return
		}
		stateResponse(w, state)
	})
	mux.HandleFunc("OPTIONS "+route, preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS "+dispatch, preflight("POST, OPTIONS"))
}

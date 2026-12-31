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

type mskSmartExperimentV2Service interface {
	MskSmartExperimentV2Status() (pictures.MskSmartStatus, error)
	MskSmartExperimentV2(context.Context, string, string) (pictures.MskSmartStatus, error)
}

func addMskSmartExperiment(mux *http.ServeMux, illustrator Illustrator, visitors *auth.Service, maps *citymap.Map) {
	var status func() (pictures.MskSmartStatus, error)
	var start func(context.Context, string, string) (pictures.MskSmartStatus, error)
	if s, ok := illustrator.(mskSmartExperimentService); ok {
		status = s.MskSmartExperimentStatus
		start = s.MskSmartExperiment
	}
	addMskDiscovery(mux, "/v1/admin/msk-smart-experiment", status, start, visitors, maps)
}
func addMskSmartExperimentV2(mux *http.ServeMux, illustrator Illustrator, visitors *auth.Service, maps *citymap.Map) {
	var status func() (pictures.MskSmartStatus, error)
	var start func(context.Context, string, string) (pictures.MskSmartStatus, error)
	if s, ok := illustrator.(mskSmartExperimentV2Service); ok {
		status = s.MskSmartExperimentV2Status
		start = s.MskSmartExperimentV2
	}
	addMskDiscovery(mux, "/v1/admin/msk-smart-experiment-v2", status, start, visitors, maps)
}
func addMskDiscovery(mux *http.ServeMux, route string, statusFn func() (pictures.MskSmartStatus, error), startFn func(context.Context, string, string) (pictures.MskSmartStatus, error), visitors *auth.Service, maps *citymap.Map) {
	dispatch := route + "/start"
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
		if statusFn == nil {
			writeError(w, http.StatusServiceUnavailable, "experiment unavailable")
			return
		}
		state, e := statusFn()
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
		if startFn == nil || statusFn == nil {
			writeError(w, http.StatusServiceUnavailable, "experiment unavailable")
			return
		}
		_, e := startFn(r.Context(), input.ID, address)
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
		state, e := statusFn()
		if e != nil {
			writeError(w, http.StatusServiceUnavailable, "experiment journal unavailable")
			return
		}
		stateResponse(w, state)
	})
	mux.HandleFunc("OPTIONS "+route, preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS "+dispatch, preflight("POST, OPTIONS"))
}

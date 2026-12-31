package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/pictures"
)

type mskPhotoExperimentService interface {
	MskPhotoExperimentStatus() (pictures.MskPhotoExperimentStatus, error)
	MskPhotoExperiment(context.Context, string, string, int) (pictures.MskPhotoExperimentStatus, error)
}

func addMskPhotoExperiment(mux *http.ServeMux, illustrator Illustrator, visitors *auth.Service, maps *citymap.Map) {
	const route = "/v1/admin/msk-photo-experiment"
	const dispatch = route + "/{id}/{variant}"
	owner := func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Cache-Control", "no-store")
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || visitors == nil || !visitors.Owner(token) {
			writeError(w, http.StatusForbidden, "owner required")
			return false
		}
		return true
	}
	mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		s, ok := illustrator.(mskPhotoExperimentService)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "experiment unavailable")
			return
		}
		state, e := s.MskPhotoExperimentStatus()
		if e != nil {
			writeError(w, http.StatusServiceUnavailable, "experiment journal unavailable")
			return
		}
		for _, id := range state.AllowedIDs {
			if maps.MoscowPhotoExperimentAddress(id) == "" {
				state.Enabled = false
			}
		}
		writeJSON(w, http.StatusOK, state)
	})
	mux.HandleFunc("POST "+dispatch, func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) || !explicitPaidAdmission(w, r) {
			return
		}
		if r.URL.RawQuery != "" || r.ContentLength != 0 {
			writeError(w, http.StatusBadRequest, "no experiment body or query parameters")
			return
		}
		id := r.PathValue("id")
		variant, e := strconv.Atoi(r.PathValue("variant"))
		if e != nil || variant != 1 || strconv.Itoa(variant) != r.PathValue("variant") {
			writeError(w, http.StatusBadRequest, "invalid variant")
			return
		}
		address := maps.MoscowPhotoExperimentAddress(id)
		if address == "" {
			writeError(w, http.StatusForbidden, "target not in exact development pack")
			return
		}
		s, ok := illustrator.(mskPhotoExperimentService)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "experiment unavailable")
			return
		}
		state, e := s.MskPhotoExperiment(r.Context(), id, address, variant)
		if e != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(e, pictures.ErrMskPhotoExperimentDenied) {
				status = http.StatusForbidden
			}
			if errors.Is(e, pictures.ErrMskPhotoExperimentLimit) {
				status = http.StatusConflict
			}
			writeError(w, status, e.Error())
			return
		}
		writeJSON(w, http.StatusOK, state)
	})
	mux.HandleFunc("OPTIONS "+route, preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS "+dispatch, preflight("POST, OPTIONS"))
}

type mskPhotoExperimentV2Service interface {
	MskPhotoExperimentV2Status() (pictures.MskPhotoExperimentStatus, error)
	MskPhotoExperimentV2(context.Context, string, string, int) (pictures.MskPhotoExperimentStatus, error)
}

func addMskPhotoExperimentV2(mux *http.ServeMux, illustrator Illustrator, visitors *auth.Service, maps *citymap.Map) {
	const route = "/v1/admin/msk-photo-experiment-v2"
	const dispatch = route + "/{id}/{variant}"
	owner := func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Cache-Control", "no-store")
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || visitors == nil || !visitors.Owner(token) {
			writeError(w, http.StatusForbidden, "owner required")
			return false
		}
		return true
	}
	mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		s, ok := illustrator.(mskPhotoExperimentV2Service)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "experiment unavailable")
			return
		}
		state, e := s.MskPhotoExperimentV2Status()
		if e != nil {
			writeError(w, http.StatusServiceUnavailable, "experiment journal unavailable")
			return
		}
		for _, id := range state.AllowedIDs {
			if maps.MoscowPhotoExperimentAddress(id) == "" {
				state.Enabled = false
			}
		}
		writeJSON(w, http.StatusOK, state)
	})
	mux.HandleFunc("POST "+dispatch, func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) || !explicitPaidAdmission(w, r) {
			return
		}
		if r.URL.RawQuery != "" || r.ContentLength != 0 {
			writeError(w, http.StatusBadRequest, "no experiment body or query parameters")
			return
		}
		id := r.PathValue("id")
		variant, e := strconv.Atoi(r.PathValue("variant"))
		if e != nil || variant != 2 || strconv.Itoa(variant) != r.PathValue("variant") {
			writeError(w, http.StatusBadRequest, "invalid variant")
			return
		}
		address := maps.MoscowPhotoExperimentAddress(id)
		if address == "" {
			writeError(w, http.StatusForbidden, "target not in exact development pack")
			return
		}
		s, ok := illustrator.(mskPhotoExperimentV2Service)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "experiment unavailable")
			return
		}
		state, e := s.MskPhotoExperimentV2(r.Context(), id, address, variant)
		if e != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(e, pictures.ErrMskPhotoExperimentDenied) {
				status = http.StatusForbidden
			}
			if errors.Is(e, pictures.ErrMskPhotoExperimentLimit) {
				status = http.StatusConflict
			}
			writeError(w, status, e.Error())
			return
		}
		writeJSON(w, http.StatusOK, state)
	})
	mux.HandleFunc("OPTIONS "+route, preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS "+dispatch, preflight("POST, OPTIONS"))
}

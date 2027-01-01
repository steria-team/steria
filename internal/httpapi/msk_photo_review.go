package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
)

func addMskPhotoReview(mux *http.ServeMux, visitors *auth.Service, maps *citymap.Map, photos *photoProxy, file citymap.PhotoFile) {
	const route = "/v1/admin/msk-photo-review"
	owner := func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Cache-Control", "no-store")
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || len(r.Header.Values("Authorization")) != 1 || token == "" || visitors == nil || !visitors.Owner(token) {
			writeError(w, 403, "owner required")
			return false
		}
		if maps == nil {
			writeError(w, 503, "photo review unavailable")
			return false
		}
		return true
	}
	fail := func(w http.ResponseWriter, e error) {
		code := 503
		switch {
		case errors.Is(e, citymap.ErrPhotoReviewNotFound):
			code = 404
		case errors.Is(e, citymap.ErrPhotoReviewConflict):
			code = 409
		case errors.Is(e, citymap.ErrPhotoReviewInvalid):
			code = 400
		}
		writeError(w, code, e.Error())
	}
	mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		offset, limit := 0, 20
		for k, v := range r.URL.Query() {
			if len(v) != 1 || (k != "offset" && k != "limit") {
				writeError(w, 400, "invalid paging")
				return
			}
			n, e := strconv.Atoi(v[0])
			if e != nil {
				writeError(w, 400, "invalid paging")
				return
			}
			if k == "offset" {
				offset = n
			} else {
				limit = n
			}
		}
		p, e := maps.MskPhotoReviewPage(offset, limit)
		if e != nil {
			fail(w, e)
			return
		}
		writeJSON(w, 200, p)
	})
	mux.HandleFunc("GET "+route+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		if r.URL.RawQuery != "" {
			writeError(w, 400, "invalid query")
			return
		}
		c, e := maps.MskPhotoReviewDetail(r.PathValue("id"))
		if e != nil {
			fail(w, e)
			return
		}
		writeJSON(w, 200, c)
	})
	mux.HandleFunc("GET "+route+"/{id}/preview", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		sources, ok := maps.MskPhotoReviewPictures(r.PathValue("id"))
		if !ok {
			writeError(w, 404, "candidate not found")
			return
		}
		got, _, e := photos.first(r.Context(), "review-"+r.PathValue("id"), sources)
		if e == nil {
			w.Header().Set("Content-Type", got.contentType)
			w.Header().Set("Content-Length", strconv.Itoa(len(got.body)))
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Write(got.body)
			return
		}
		log.Printf("photo review %s: %v", r.PathValue("id"), e)
		writeError(w, 502, "Could not load the photo")
	})
	mux.HandleFunc("POST "+route+"/{id}/decision", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		if r.Header.Get("X-Steria-Intent") != "explicit-review" {
			writeError(w, 428, "explicit owner review required")
			return
		}
		var in citymap.PhotoReviewInput
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		d.DisallowUnknownFields()
		if r.URL.RawQuery != "" || d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || !in.Confirm {
			writeError(w, 400, "invalid explicit review")
			return
		}
		if in.Decision == "accept" {
			sources, ok := maps.MskPhotoReviewPictures(r.PathValue("id"))
			if !ok {
				writeError(w, 404, "candidate not found")
				return
			}
			// The owner has seen the picture in the app. Wikimedia refusing
			// the server at this moment does not undo the decision.
			_, in.Picture, _ = photos.first(r.Context(), "review-"+r.PathValue("id"), sources)
		}
		c, p, e := maps.MskPhotoReviewDecide(r.Context(), r.PathValue("id"), in, file)
		if e != nil {
			fail(w, e)
			return
		}
		writeJSON(w, 200, struct {
			Candidate citymap.PhotoReviewCandidate `json:"candidate"`
			Total     int                          `json:"total"`
			Pending   int                          `json:"pending"`
			Accepted  int                          `json:"accepted"`
			Rejected  int                          `json:"rejected"`
			Unknown   int                          `json:"unknown"`
		}{c, p.Total, p.Pending, p.Accepted, p.Rejected, p.Unknown})
	})
	for _, path := range []string{route, route + "/{id}", route + "/{id}/preview"} {
		mux.HandleFunc("OPTIONS "+path, preflight("GET, HEAD, OPTIONS"))
	}
	mux.HandleFunc("OPTIONS "+route+"/{id}/decision", preflight("POST, OPTIONS"))
}

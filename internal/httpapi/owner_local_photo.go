package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

const ownerLocalPhotoRoute = "/v1/admin/msk-owner-photo"

func ownerLocalError(w http.ResponseWriter, e error) {
	code := http.StatusServiceUnavailable
	switch {
	case errors.Is(e, citymap.ErrOwnerLocalInvalid):
		code = 400
	case errors.Is(e, citymap.ErrOwnerLocalConflict):
		code = 409
	case errors.Is(e, citymap.ErrOwnerLocalNotFound):
		code = 404
	case errors.Is(e, citymap.ErrOwnerLocalTooLarge):
		code = 413
	}
	writeError(w, code, e.Error())
}

func ownerLocalStrictJSON(input io.Reader, target any) bool {
	d := json.NewDecoder(input)
	d.DisallowUnknownFields()
	return d.Decode(target) == nil && d.Decode(new(any)) == io.EOF
}

func parseOwnerLocalMultipart(w http.ResponseWriter, r *http.Request) (citymap.OwnerLocalPhotoInput, []byte, error) {
	var in citymap.OwnerLocalPhotoInput
	var body []byte
	declared := ""
	var gotMetadata, gotPhoto bool
	r.Body = http.MaxBytesReader(w, r.Body, int64(citymap.OwnerLocalPhotoInputLimit)+(32<<10))
	mr, e := r.MultipartReader()
	if e != nil {
		return in, nil, citymap.ErrOwnerLocalInvalid
	}
	for {
		p, e := mr.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			var large *http.MaxBytesError
			if errors.As(e, &large) {
				return in, nil, citymap.ErrOwnerLocalTooLarge
			}
			return in, nil, citymap.ErrOwnerLocalInvalid
		}
		name := p.FormName()
		switch name {
		case "metadata":
			if gotMetadata || p.FileName() != "" {
				return in, nil, citymap.ErrOwnerLocalInvalid
			}
			gotMetadata = true
			b, e := io.ReadAll(io.LimitReader(p, 8193))
			if e != nil || len(b) > 8192 || !ownerLocalStrictJSON(bytes.NewReader(b), &in) {
				return in, nil, citymap.ErrOwnerLocalInvalid
			}
		case "photo":
			if gotPhoto || p.FileName() == "" {
				return in, nil, citymap.ErrOwnerLocalInvalid
			}
			gotPhoto = true
			declared, _, e = mime.ParseMediaType(p.Header.Get("Content-Type"))
			if e != nil || (declared != "image/jpeg" && declared != "image/png") {
				return in, nil, citymap.ErrOwnerLocalInvalid
			}
			body, e = io.ReadAll(io.LimitReader(p, citymap.OwnerLocalPhotoInputLimit+1))
			if len(body) > citymap.OwnerLocalPhotoInputLimit {
				return in, nil, citymap.ErrOwnerLocalTooLarge
			}
			if e != nil {
				var large *http.MaxBytesError
				if errors.As(e, &large) {
					return in, nil, citymap.ErrOwnerLocalTooLarge
				}
				return in, nil, citymap.ErrOwnerLocalInvalid
			}
		default:
			return in, nil, citymap.ErrOwnerLocalInvalid
		}
		p.Close()
	}
	if !gotPhoto || !gotMetadata || len(body) == 0 || http.DetectContentType(body) != declared {
		return in, nil, citymap.ErrOwnerLocalInvalid
	}
	return in, body, nil
}

func addOwnerLocalPhoto(mux *http.ServeMux, visitors *auth.Service, maps *citymap.Map) {
	owner := func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Cache-Control", "no-store")
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || len(r.Header.Values("Authorization")) != 1 || token == "" || strings.ContainsAny(token, " \t\r\n") || visitors == nil || !visitors.Owner(token) {
			writeError(w, 403, "owner required")
			return false
		}
		if maps == nil {
			ownerLocalError(w, citymap.ErrOwnerLocalDisabled)
			return false
		}
		if r.URL.RawQuery != "" {
			ownerLocalError(w, citymap.ErrOwnerLocalInvalid)
			return false
		}
		return true
	}
	intent := func(w http.ResponseWriter, r *http.Request, expected string) bool {
		if len(r.Header.Values("X-Steria-Intent")) != 1 || r.Header.Get("X-Steria-Intent") != expected {
			writeError(w, 428, "explicit owner action required")
			return false
		}
		return true
	}
	stageSlots := make(chan struct{}, 1)
	base := ownerLocalPhotoRoute + "/{id}"
	mux.HandleFunc("GET "+base, func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		t, e := maps.OwnerLocalPhotoTarget(r.PathValue("id"))
		if e != nil {
			ownerLocalError(w, e)
			return
		}
		writeJSON(w, 200, t)
	})
	mux.HandleFunc("POST "+base+"/stage", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) || !intent(w, r, "explicit-photo-upload") {
			return
		}
		if _, e := maps.OwnerLocalPhotoTarget(r.PathValue("id")); e != nil {
			ownerLocalError(w, e)
			return
		}
		select {
		case stageSlots <- struct{}{}:
			defer func() { <-stageSlots }()
		default:
			ownerLocalError(w, citymap.ErrOwnerLocalConflict)
			return
		}
		in, body, e := parseOwnerLocalMultipart(w, r)
		if e != nil {
			ownerLocalError(w, e)
			return
		}
		stage, e := maps.StageOwnerLocalPhoto(r.PathValue("id"), in, body)
		if e != nil {
			ownerLocalError(w, e)
			return
		}
		writeJSON(w, 200, stage)
	})
	mux.HandleFunc("GET "+base+"/preview/{stage}", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		b, e := maps.OwnerLocalPhotoPreview(r.PathValue("id"), r.PathValue("stage"))
		if e != nil {
			ownerLocalError(w, e)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		if r.Method != http.MethodHead {
			w.Write(b)
		}
	})
	for _, x := range []struct{ path, intent, state string }{{"/publish", "explicit-photo-publish", "published"}, {"/discard", "explicit-photo-discard", "discarded"}} {
		mux.HandleFunc("POST "+base+x.path, func(w http.ResponseWriter, r *http.Request) {
			if !owner(w, r) || !intent(w, r, x.intent) {
				return
			}
			var in citymap.OwnerLocalPhotoDecision
			if !ownerLocalStrictJSON(http.MaxBytesReader(w, r.Body, 2048), &in) {
				ownerLocalError(w, citymap.ErrOwnerLocalInvalid)
				return
			}
			stage, e := maps.DecideOwnerLocalPhoto(r.PathValue("id"), in, x.state)
			if e != nil {
				ownerLocalError(w, e)
				return
			}
			writeJSON(w, 200, stage)
		})
		mux.HandleFunc("OPTIONS "+base+x.path, preflight("POST, OPTIONS"))
	}
	mux.HandleFunc("OPTIONS "+base, preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS "+base+"/stage", preflight("POST, OPTIONS"))
	mux.HandleFunc("OPTIONS "+base+"/preview/{stage}", preflight("GET, HEAD, OPTIONS"))
	// Published local image provenance is public, like the existing photo card;
	// private permission reference, request id and stage storage details never leave admin.
	mux.HandleFunc("GET "+houses.PhotoPath+"{id}/provenance", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if maps == nil {
			writeError(w, 404, "No such photo")
			return
		}
		p, ok := maps.Photo(r.PathValue("id"))
		if !ok || p.LocalContentID == "" || !p.DisplayOnly() {
			writeError(w, 404, "No such photo")
			return
		}
		writeJSON(w, 200, map[string]any{"source": "owner-provided local file", "subject_id": p.SubjectID, "author": p.Author, "license": p.License, "capture_date": p.CaptureDate, "checked_at": p.CheckedAt, "usage": houses.PhotoDisplayOnly, "current_appearance_verified": false, "generation_eligible": false})
	})
	mux.HandleFunc("OPTIONS "+houses.PhotoPath+"{id}/provenance", preflight("GET, HEAD, OPTIONS"))
}

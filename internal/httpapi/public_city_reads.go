package httpapi

import (
	"encoding/json"
	"net/http"
)

// The old captured private response encoded one trailing newline. Retain
// precisely its 32 MiB size/serialization failure semantics without creating
// a recorder/copy or decoding a second owner payload. This source encoding
// is used solely for the legacy safety bound, never for a guest response.
func publicCitySourceStatus(value any) int {
	b, e := json.Marshal(value)
	if e != nil {
		return http.StatusInternalServerError
	}
	if len(b) >= publicResponseMax {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusOK
}

func writePublicCityValidationError(w http.ResponseWriter, r *http.Request, status int) {
	// Existing local validation errors are never returned verbatim to guests.
	writePublicJSON(w, r, status, map[string]string{"message": http.StatusText(status)})
}

func servePublicCityRead(w http.ResponseWriter, r *http.Request, route publicReadRoute, reads cityLocalReads, media *publicMedia) {
	if route.kind == publicFeed {
		result, status, _ := reads.feed(r)
		if status != http.StatusOK {
			writePublicCityValidationError(w, r, status)
			return
		}
		writePublicCityResult(w, r, result, func() (any, bool) { return projectPublicFeed(result, media) })
		return
	}
	result, status, _ := reads.viewport(r)
	if status != http.StatusOK {
		writePublicCityValidationError(w, r, status)
		return
	}
	writePublicCityResult(w, r, result, func() (any, bool) { return projectPublicMap(result) })
}

// Check the old raw wire boundary before invoking any projection. The raw
// bytes are not retained, decoded, or forwarded. Only the independently
// typed, bounded public result reaches the guest writer.
func writePublicCityResult(w http.ResponseWriter, r *http.Request, source any, project func() (any, bool)) {
	switch publicCitySourceStatus(source) {
	case http.StatusRequestEntityTooLarge:
		// Preserve the previous bounded recorder's exact safe error shape.
		writeError(w, http.StatusServiceUnavailable, "public data unavailable")
		return
	case http.StatusInternalServerError:
		writePublicJSON(w, r, http.StatusServiceUnavailable, map[string]string{"message": "public data unavailable"})
		return
	}
	out, allowed := project()
	if !allowed {
		writePublicJSON(w, r, http.StatusServiceUnavailable, map[string]string{"message": "public data unavailable"})
		return
	}
	mapCityAttribution(w, r.URL.Query().Get("city"))
	writePublicJSON(w, r, http.StatusOK, out)
}

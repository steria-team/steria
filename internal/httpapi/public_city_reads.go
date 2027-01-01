package httpapi

import (
	"net/http"

	"github.com/steria-team/steria/internal/citymap"
)

// servePublicCityRead answers the two largest reads of a guest, the map and
// the catalogue, from typed data instead of decoding the answer of the owner.
func servePublicCityRead(w http.ResponseWriter, r *http.Request, route publicReadRoute, reads cityLocalReads) {
	var out any
	var allowed bool
	var status int
	if route.kind == publicFeed {
		var result cityFeedResult
		if result, status, _ = reads.feed(r); status == http.StatusOK {
			out, allowed = projectPublicFeed(result)
		}
	} else {
		var result citymap.FeatureCollection
		if result, status, _ = reads.viewport(r); status == http.StatusOK {
			out, allowed = projectPublicMap(result)
		}
	}
	if status != http.StatusOK {
		// The texts of the local checks are never returned to guests.
		writePublicJSON(w, r, status, map[string]string{"message": http.StatusText(status)})
		return
	}
	if !allowed {
		writePublicJSON(w, r, http.StatusServiceUnavailable, map[string]string{"message": "public data unavailable"})
		return
	}
	mapCityAttribution(w, r.URL.Query().Get("city"))
	writePublicJSON(w, r, http.StatusOK, out)
}

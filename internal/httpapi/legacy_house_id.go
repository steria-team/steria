package httpapi

import (
	"net/http"
	"net/url"
	"regexp"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

var legacyShareID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Public, read-only exact-card lookup. No fuzzy address fallback, no map
// routing (even if another city has a similar-looking ID), no paid action.
func exactLegacyHouse(index *houses.Index, illustrator Illustrator, purposes Purposes, maps *citymap.Map, visitors *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id := r.PathValue("id")
		query, queryErr := url.ParseQuery(r.URL.RawQuery)
		if queryErr != nil || !legacyShareID.MatchString(id) || index == nil || len(query) > 1 || len(query) == 1 && (len(query["city"]) != 1 || query["city"][0] != "spb") {
			writeError(w, http.StatusNotFound, "house not found")
			return
		}
		h, ok := index.ByID(id)
		if !ok || h.ID() != id || (h.CityID != "" && h.CityID != "spb") || h.FeatureID != "" {
			writeError(w, http.StatusNotFound, "house not found")
			return
		}
		attribute(w)
		described := describe(illustrator, purposes, h)
		if maps != nil {
			// Same read-only free/cached canonical projection as the old
			// address entry point; never start/replay research from this GET.
			described = maps.ProjectUnifiedLegacy(described)
		}
		if ownerSessionStatus(visitors, r) == http.StatusOK {
			described.PhotoReference = houses.PublishedPhotoReference(described.Photo)
		}
		writeJSON(w, http.StatusOK, struct {
			houses.House
			LegacyID string `json:"legacy_id"`
		}{described, id})
	}
}

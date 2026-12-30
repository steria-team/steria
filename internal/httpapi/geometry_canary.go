package httpapi

import (
	"net/http"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type GeometryCanaryIllustrator interface {
	GeometryCanaryStatus(houses.House) pictures.GeometryCanaryStatus
	LookGeometryCanary(houses.House) (pictures.Picture, error)
	StartGeometryCanary(houses.House, string, bool) (pictures.Picture, error)
	StoryGeometryCanary(houses.House) (*pictures.Story, error)
}

// Dedicated, exact owner-only experiment. Ordinary illustration route,
// public HouseData, galleries, and user drawings never expose this variant.
func geometryCanaryHandler(index houseByID, illustrator Illustrator, visitors *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if visitors == nil {
			writeError(w, 401, "Sign in as owner")
			return
		}
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		user, ok := visitors.User(token)
		if !bearer || !ok {
			writeError(w, 401, "Sign in as owner")
			return
		}
		if !visitors.Owner(token) {
			writeError(w, 403, "Owner access required")
			return
		}
		if r.PathValue("id") != pictures.GeometryCanaryHouse || r.URL.Query().Get("city") != pictures.GeometryCanaryCity || r.URL.Query().Get("feature_id") != pictures.GeometryCanaryFeature {
			writeError(w, 404, "No such canary")
			return
		}
		a, ok := illustrator.(GeometryCanaryIllustrator)
		if !ok {
			writeError(w, 404, "No such canary")
			return
		}
		h, ok := index.ByID(r.PathValue("id"))
		if !ok || h.CityID != pictures.GeometryCanaryCity || h.FeatureID != pictures.GeometryCanaryFeature || h.ID() != pictures.GeometryCanaryHouse {
			// Stable identifier-only lookup for the owner to read a cached historical
			// canary after map/photo removal; it cannot satisfy new paid eligibility.
			h = houses.House{CityID: pictures.GeometryCanaryCity, FeatureID: pictures.GeometryCanaryFeature}
		}
		if strings.HasSuffix(r.URL.Path, "/status") {
			status := a.GeometryCanaryStatus(h)
			if status.Available {
				if lookup, ok := index.(houseLookup); ok && lookup.maps != nil {
					if reason := lookup.maps.NightGeometryAvailability(); reason != "" {
						status.Available = false
						status.Reason = reason
					}
				}
			}
			writeJSON(w, 200, status)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/story") {
			story, err := a.StoryGeometryCanary(h)
			if err != nil {
				writeError(w, 500, "Could not read the story")
				return
			}
			if story == nil {
				writeError(w, 404, "There is no canary story yet")
				return
			}
			writeJSON(w, 200, story)
			return
		}
		var p pictures.Picture
		var err error
		if r.Method == http.MethodPost {
			p, err = a.StartGeometryCanary(h, user, true)
		} else {
			p, err = a.LookGeometryCanary(h)
			if err == nil && p.Status == pictures.Absent {
				if lookup, ok := index.(houseLookup); ok && lookup.maps != nil && lookup.maps.NightGeometryAvailability() != "" {
					p.Status = pictures.Unknown
				}
			}
		}
		writeIllustration(w, r, h, p, err)
	}
}

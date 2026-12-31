package httpapi

import (
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type ApproximateIllustrator interface {
	ApproximateEnabled() bool
	ApproximateCapability(houses.House) (bool, bool, string)
	LookApproximate(houses.House) (pictures.Picture, error)
	StartApproximate(houses.House, string, bool) (pictures.Picture, error)
	StoryApproximate(houses.House) (*pictures.Story, error)
}

func approximateURLs(h houses.House) (string, string) {
	q := url.Values{"v": {pictures.ApproximateEdition}}
	if h.RequiresLicensedPhoto() {
		q.Set("city", h.CityID)
		q.Set("feature_id", h.FeatureID)
	}
	base := illustrationPath + h.ID() + "/approximate"
	return base + "?" + q.Encode(), base + "/story?" + q.Encode()
}

func illustrateApproximate(illustrator Illustrator, h houses.House) houses.House {
	a, ok := illustrator.(ApproximateIllustrator)
	if !ok || !a.ApproximateEnabled() {
		return h
	}
	available, exists, reason := a.ApproximateCapability(h)
	h.IllustrationApproximateAvailable = &available
	h.IllustrationApproximateReason = reason
	if available || exists {
		h.IllustrationApproximate, h.IllustrationApproximateStory = approximateURLs(h)
		if d, ok := a.(interface {
			ApproximateDescription(houses.House) (bool, string)
		}); ok {
			h.IllustrationApproximateGeometryOnly, h.IllustrationApproximateGeometry = d.ApproximateDescription(h)
		}
	}
	return h
}

type approximateLookup interface {
	ApproximateByID(id, city, feature string) (houses.House, bool)
}

func (l houseLookup) ApproximateByID(id, city, feature string) (houses.House, bool) {
	if houses.MapHouseID(id) {
		if l.maps == nil {
			return houses.House{}, false
		}
		return l.maps.ApproximateHouse(city, feature, id)
	}
	if city != "" && city != "spb" || feature != "" || l.legacy == nil {
		return houses.House{}, false
	}
	h, ok := l.legacy.ByID(id)
	return citymap.LegacyApproximateCandidate(h), ok
}

func resolveApproximate(index houseByID, illustrator Illustrator, purposes Purposes, id, city, feature string) (houses.House, bool) {
	var h houses.House
	var ok bool
	if exact, yes := index.(approximateLookup); yes {
		h, ok = exact.ApproximateByID(id, city, feature)
	} else if !houses.MapHouseID(id) && city == "" && feature == "" {
		h, ok = index.ByID(id)
	}
	if !ok || h.ID() != id {
		return houses.House{}, false
	}
	// The SPB purpose service is read-only here; no background paid search.
	if !h.RequiresLicensedPhoto() {
		h = describe(illustrator, purposes, h)
	}
	return h, true
}

func approximateHandler(index houseByID, illustrator Illustrator, purposes Purposes, visitors *auth.Service, one *sync.Mutex) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		a, ok := illustrator.(ApproximateIllustrator)
		if !ok || !a.ApproximateEnabled() {
			writeError(w, 404, "Approximate illustration is unavailable")
			return
		}
		if r.Method == http.MethodPost {
			if visitors == nil {
				writeError(w, 401, "Sign in to draw the house")
				return
			}
			token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			user, signed := visitors.User(token)
			if !bearer || !signed {
				writeError(w, 401, "Sign in to draw the house")
				return
			}
			// Share the classic/beta visitor lock: a concurrent POST cannot evade
			// the same visitor quota by choosing another variant.
			one.Lock()
			defer one.Unlock()
			h, ok := resolveApproximate(index, illustrator, purposes, r.PathValue("id"), r.URL.Query().Get("city"), r.URL.Query().Get("feature_id"))
			if !ok {
				writeError(w, 404, "No such picture")
				return
			}
			if r.URL.Query().Get("night") == "1" {
				if !visitors.Owner(token) {
					writeError(w, 403, "owner only")
					return
				}
				n, ok := a.(interface {
					StartApproximateNight(houses.House, string, bool) (pictures.Picture, error)
				})
				if !ok {
					writeError(w, 503, "night unavailable")
					return
				}
				p, e := n.StartApproximateNight(h, user, true)
				writeIllustration(w, r, h, p, e)
				return
			}
			p, err := a.LookApproximate(h)
			if err == nil && p.Status == pictures.Drawing {
				// Following an existing queue entry is a distinct read-only
				// operation. Never call Start after Look reported Drawing:
				// completion/reset could race between those calls.
				if follower, ok := a.(interface {
					FollowApproximate(houses.House, string) error
				}); ok {
					err = follower.FollowApproximate(h, user)
				}
			}
			if err == nil && p.Status == pictures.Absent {
				if !explicitPaidAdmission(w, r) {
					return
				}
				owner := visitors.Owner(token)
				if !owner && !visitors.Allowed(user) {
					writeJSON(w, 429, map[string]any{"message": map[string]string{"Error": "No more pictures for you today"}, "limit": "visitor"})
					return
				}
				p, err = a.StartApproximate(h, user, owner)
				if err == nil && !owner && p.Status == pictures.Drawing {
					visitors.Count(user)
				}
			}
			writeIllustration(w, r, h, p, err)
			return
		}
		h, ok := resolveApproximate(index, illustrator, purposes, r.PathValue("id"), r.URL.Query().Get("city"), r.URL.Query().Get("feature_id"))
		if !ok {
			writeError(w, 404, "No such picture")
			return
		}
		if strings.HasSuffix(r.URL.Path, "/story") {
			story, err := a.StoryApproximate(h)
			if err != nil {
				writeError(w, 500, "Could not read the story")
				return
			}
			if story == nil {
				writeError(w, 404, "There is no drawing yet")
				return
			}
			writeJSON(w, 200, story)
			return
		}
		p, err := a.LookApproximate(h)
		writeIllustration(w, r, h, p, err)
	}
}

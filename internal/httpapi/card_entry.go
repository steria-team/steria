package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/steria-team/steria/internal/aiauto"
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type ownerEntryMap interface {
	AutomaticApproximateCandidate(city, id string) (houses.House, string)
	LegacyAutomaticApproximateCandidate(houses.House) (houses.House, string)
	StartAutomaticOwnerPhoto(city, id, user string, owner bool, completion func()) (citymap.Detail, int, error)
}
type ownerEntryIllustrator interface {
	StartAutomaticApproximate(houses.House, string, uint64) (pictures.Picture, error)
	AutomaticApproximateStatus(houses.House) string
}
type cardEntry struct {
	maps        *citymap.Map
	legacy      *houses.Index
	illustrator Illustrator
}

func (c cardEntry) imageCandidate(city, id string) (houses.House, string) {
	p, ok := any(c.maps).(ownerEntryMap)
	if !ok {
		return houses.House{}, "ineligible"
	}
	if city == "spb" {
		if c.legacy == nil {
			return houses.House{}, "ineligible"
		}
		h, ok := c.legacy.ByID(id)
		if !ok {
			return houses.House{}, "ineligible"
		}
		return p.LegacyAutomaticApproximateCandidate(h)
	}
	return p.AutomaticApproximateCandidate(city, id)
}
func (c cardEntry) imagePlan(city, id string) (houses.House, string, bool) {
	g := c.maps.AutoAIGuard()
	if g == nil {
		return houses.House{}, "disabled", false
	}
	s, e := g.Status()
	if e != nil {
		return houses.House{}, "unknown", false
	}
	if !s.Enabled {
		return houses.House{}, "disabled", false
	}
	if state := g.AttemptStatus(city, id, "image"); state != "not_tried" {
		return houses.House{}, state, false
	}
	a, ok := c.illustrator.(ownerEntryIllustrator)
	if !ok {
		return houses.House{}, "ineligible", false
	}
	h, status := c.imageCandidate(city, id)
	switch status {
	case "unavailable", "ineligible":
		return h, "ineligible", false
	case "ready_photo":
		return h, "ready_photo", false
	}
	if draw := a.AutomaticApproximateStatus(h); draw != "not_tried" && !(draw == "ineligible" && (status == "photo_lookup_pending" || status == "photo_searching" || status == "photo_lookup_failed" || status == "ready_photo")) {
		return h, draw, false
	}
	switch status {
	case "photo_lookup_pending":
		return h, status, true // owner-approved free only
	case "photo_not_found", "photo_lookup_not_supported":
		return h, status, g.Available(city, id, "image", aiauto.JobMilliRub)
	case "ready_photo", "photo_searching", "photo_lookup_failed":
		return h, status, false
	}
	return h, "ineligible", false
}
func (c cardEntry) decorate(d citymap.UnifiedDetail, owner bool) citymap.UnifiedDetail {
	d.AutoImageStatus = "disabled"
	if !owner || c.maps == nil {
		return d
	}
	g := c.maps.AutoAIGuard()
	if g == nil {
		return d
	}
	if status := g.AttemptStatus(d.City, d.ID, "image"); status != "not_tried" && status != "disabled" {
		d.AutoImageStatus = status
		return d
	}
	if s, e := g.Status(); e != nil || !s.Enabled {
		if e != nil {
			d.AutoImageStatus = "unknown"
		}
		return d
	}
	if d.Status == "queued" || d.Status == "running" || d.FreeStatus == "running" {
		d.AutoImageStatus = "waiting_facts"
		return d
	}
	if d.Status == "unknown" || d.Status == "failed" || d.FreeStatus == "unknown" || d.FreeStatus == "failed" || d.EntryReason == "storage_unavailable" || d.Reason == "storage_unavailable" || d.FreeStatus == "unavailable" && (d.Reason != "unidentified_building" && d.Reason != "ambiguous_building") {
		d.AutoImageStatus = "ineligible"
		return d
	}
	_, status, available := c.imagePlan(d.City, d.ID)
	d.AutoImageStatus = status
	d.EntryAvailable = d.EntryAvailable || available
	return d
}
func (c cardEntry) startImage(city, id, user string, intent uint64) {
	if user == "" || c.maps == nil || !c.maps.AutoAIGuard().IntentValid(intent) {
		return
	}
	h, status, available := c.imagePlan(city, id)
	if !available {
		return
	}
	switch status {
	case "photo_lookup_pending":
		p, ok := any(c.maps).(ownerEntryMap)
		if !ok {
			return
		}
		// Callback belongs only to newly accepted free work; no replay on
		// GET, client polling, restart, or uncertain free outcome.
		_, _, _ = p.StartAutomaticOwnerPhoto(city, id, user, true, func() { c.startImage(city, id, user, intent) })
	case "photo_not_found", "photo_lookup_not_supported":
		if a, ok := c.illustrator.(ownerEntryIllustrator); ok {
			_, _ = a.StartAutomaticApproximate(h, user, intent)
		}
	}
}
func addCardAutoBudget(mux *http.ServeMux, m *citymap.Map, visitors *auth.Service) {
	const path = "/v1/admin/card-auto-budget"
	owner := func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Cache-Control", "no-store")
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || len(r.Header.Values("Authorization")) != 1 || token == "" || visitors == nil || !visitors.Owner(token) {
			writeError(w, 403, "owner required")
			return false
		}
		return true
	}
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		g := m.AutoAIGuard()
		s, e := g.Status()
		if e != nil {
			writeError(w, 503, "automatic budget unavailable")
			return
		}
		writeJSON(w, 200, s)
	})
	mux.HandleFunc("POST "+path+"/settings", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		if r.Header.Get("X-Steria-Intent") != "explicit-setting" {
			writeError(w, 428, "explicit owner setting required")
			return
		}
		var in struct {
			Enabled     *bool `json:"enabled"`
			Confirm     bool  `json:"confirm"`
			Acknowledge bool  `json:"acknowledge_halt,omitempty"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
		d.DisallowUnknownFields()
		if r.URL.RawQuery != "" || d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || in.Enabled == nil || !in.Confirm {
			writeError(w, 400, "invalid owner setting")
			return
		}
		s, e := m.AutoAIGuard().Configure(*in.Enabled, in.Acknowledge)
		if e != nil {
			writeError(w, 409, "automatic setting unavailable")
			return
		}
		writeJSON(w, 200, s)
	})
	mux.HandleFunc("OPTIONS "+path, preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS "+path+"/settings", preflight("POST, OPTIONS"))
}

package citymap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/steria-team/steria/internal/houses"
	"math"
	"strings"
)

// ApproximateCandidate uses the existing exact building identity gate without
// requiring a photograph. Site-only aliases and ambiguous contour labels do
// not authorize a new text illustration.
func (m *Map) ApproximateCandidate(d Detail) (houses.House, bool) {
	h, ok := d.House.(houses.House)
	if !ok || !licensedCity(d.City) || h.CityID != d.City || h.FeatureID != d.ID {
		return h, false
	}
	// A sketch can be bound to the exact physical contour without
	// identifying a facade or borrowing the name of a tenant.
	if f, exists := m.Feature(d.City, d.ID); exists && f.ID == d.ID {
		h = bindApproximateGeometry(h, f)
	}
	req, reason := m.photoIdentity(d)
	if reason == "unsupported_locality" {
		// Drawings share the town-aware identity used by the facts search.
		// The separate photo-search route keeps its existing locality gate.
		req, reason = m.mytishchiIdentity(d)
	}
	h.ApproximateIdentity = reason == "" && req.Scope == "building" && req.ID == d.ID && req.City == d.City
	h.ApproximateBlockReason = reason
	return h, true
}

func (m *Map) ApproximateHouse(city, feature, id string) (houses.House, bool) {
	if !licensedCity(city) || feature == "" || id == "" {
		return houses.House{}, false
	}
	d, ok := m.Detail(city, feature)
	if !ok {
		return houses.House{}, false
	}
	h, ok := m.ApproximateCandidate(d)
	return h, ok && h.ID() == id
}

// Only canonical, already validated local physical footprints authorize
// outline-derived illustrations. Shape is intentionally very coarse: no
// guessed height, material, frontage, date or purpose.
func bindApproximateGeometry(h houses.House, f *Feature) houses.House {
	if f == nil || f.ID != h.FeatureID || !licensedCity(h.CityID) ||
		(f.Geometry.Type != "Polygon" && f.Geometry.Type != "MultiPolygon") ||
		!f.box.Valid() || unifiedPhysicalPointMatcher(f) == nil {
		return h
	}
	coords := f.Geometry.Coordinates
	if len(coords) == 0 {
		coords, _ = json.Marshal(f.rings)
	}
	if len(coords) == 0 || !json.Valid(coords) {
		return h
	}
	w := (f.box[2] - f.box[0]) * math.Cos((f.box[1]+f.box[3])*math.Pi/360)
	height := f.box[3] - f.box[1]
	if w <= 0 || height <= 0 || math.IsNaN(w) || math.IsInf(w, 0) {
		return h
	}
	shape := "compact_outline"
	if f.Geometry.Type == "MultiPolygon" {
		shape = "multiple_outline"
	} else if math.Max(w/height, height/w) >= 2 {
		shape = "elongated_outline"
	}
	proof := sha256.Sum256(append([]byte(h.CityID+"/"+h.FeatureID+"/"+f.Geometry.Type+"/"), coords...))
	h.ApproximateGeometry, h.ApproximateFingerprint = shape, hex.EncodeToString(proof[:])
	// Provenance is read from the canonical local dataset, never sent to ART.
	for _, source := range h.ResearchSources {
		if source.URL != "" && source.URL == f.Properties.SourceURL {
			copy := source
			h.ApproximateGeometrySource = &copy
			break
		}
	}
	if h.ApproximateGeometrySource == nil && f.Properties.SourceURL != "" {
		h.ApproximateGeometrySource = &houses.ResearchSource{URL: f.Properties.SourceURL, Title: f.Properties.Source}
	}

	return h
}

// Legacy catalog ID is resolved by the existing index, never an arbitrary
// client address. It proves the catalog object only, not a physical outline.
func LegacyApproximateCandidate(h houses.House) houses.House {
	if h.RequiresLicensedPhoto() || (h.CityID != "" && h.CityID != "spb") || h.FeatureID != "" ||
		strings.TrimSpace(h.Address) == "" || houses.GenericBuildingLabel(h.Address) {
		return h
	}
	h.ApproximateGeometry = "legacy_catalog"
	proof := sha256.Sum256([]byte("spb/catalog/" + h.ID()))
	h.ApproximateFingerprint = hex.EncodeToString(proof[:])
	h.ApproximateGeometrySource = &houses.ResearchSource{URL: "https://kontikimaps.ru/how-old/cities250/datasets/", Title: "How old is this house (ODbL)"}

	return h
}
func LegacyAutomaticApproximateCandidate(h houses.House) (houses.House, string) {
	h = LegacyApproximateCandidate(h)
	h.AutoApproximateEligible = false
	if h.ApproximateFingerprint == "" {
		return h, "unavailable"
	}
	if h.Photo != nil {
		return h, "ready_photo"
	}
	h.AutoApproximateEligible = true
	return h, "photo_lookup_not_supported"
}

// AutomaticApproximateCandidate is a read-only exact-building decision.
// A missing/failed/rate-limited photo source is never treated as a miss.
func (m *Map) AutomaticApproximateCandidate(city, id string) (houses.House, string) {
	d, ok := m.Detail(city, id)
	if !ok || d.City != city || d.ID != id {
		return houses.House{}, "unavailable"
	}
	if city == "spb" {
		h, yes := d.House.(houses.House)
		if !yes {
			return houses.House{}, "unavailable"
		}
		return LegacyAutomaticApproximateCandidate(h)
	}
	h, ok := m.ApproximateCandidate(d)
	if !ok || h.ApproximateFingerprint == "" {
		return h, "unavailable"
	}
	if h.Photo != nil || d.PhotoStatus == "ready" {
		return h, "ready_photo"
	}
	if d.PhotoStatus == "searching" {
		return h, "photo_searching"
	}
	req, reason := m.photoIdentity(d)
	r := m.research
	if d.PhotoStatus == "failed" {
		return h, "photo_lookup_failed"
	}
	unsupportedMytishchi := reason == "unsupported_locality" && city == "msk" && h.DistrictID == MytishchiLocality
	if reason == "unidentified_building" || reason == "ambiguous_building" || unsupportedMytishchi {
		// An old attempted/failed or stale photo is not a fresh unsupported
		// target. Do not silently reinterpret unknown previous outcomes.
		if r != nil {
			prior := r.readKey(photoKey(city, id))
			if prior.Status != "" || prior.Photo != nil || !prior.PhotoFailureAt.IsZero() ||
				prior.PhotoAttemptCount > 0 || !prior.PhotoCheckedAt.IsZero() || prior.PhotoFailureCode != "" ||
				prior.AutoPhotoAttempt || prior.YandexPhotoAttempted || prior.FreePhotoCompleted {
				return h, "photo_lookup_failed"
			}
		}

		// The local catalog has no published photo and there is no safe
		// exact subject identity or supported locality for the photo lookup.
		h.AutoApproximateEligible = true
		return h, "photo_lookup_not_supported"
	}
	if reason != "" || r == nil || !r.photoBackfill {
		return h, "photo_lookup_failed"
	}
	rec := r.readKey(photoKey(city, id))
	if rec.FreePhotoCompleted && rec.Status == "not_found" && rec.Reason == "no_matching_licensed_photo" &&
		rec.PhotoIdentity == photoIdentityFingerprint(req) && rec.Photo == nil &&
		rec.PhotoFailureCode == "" && !rec.YandexPhotoAttempted &&
		!rec.PhotoCheckedAt.IsZero() {
		h.AutoApproximateEligible = true
		return h, "photo_not_found"
	}
	if rec.Status == "" && d.PhotoStatus == "not_tried" && d.PhotoSearchAvailable != nil && *d.PhotoSearchAvailable &&
		r.commons.Availability(false).Code == "" {
		return h, "photo_lookup_pending"
	}
	return h, "photo_lookup_failed"
}

// Method form lets the server entry orchestrator apply one capability boundary.
func (m *Map) LegacyAutomaticApproximateCandidate(h houses.House) (houses.House, string) {
	return LegacyAutomaticApproximateCandidate(h)
}

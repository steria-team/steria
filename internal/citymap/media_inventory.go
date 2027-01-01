package citymap

import (
	"strings"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

// StoredMediaBinding is an internal inventory reference only. It is not a
// current display entitlement. Never use this API to publish a photo, start
// a retry, open a lazy review journal or read a raw provider trace.
type StoredMediaBinding struct {
	House       houses.House
	Provenance  string
	Association string
}

func (m *Map) InventoryFeatureIdentity(city, feature, id string) (houses.House, bool) {
	if m == nil || !licensedCity(city) || !validID.MatchString(feature) {
		return houses.House{}, false
	}
	h := houses.House{CityID: city, FeatureID: feature}
	if h.ID() != id {
		return houses.House{}, false
	}
	f, ok := m.Feature(city, feature)
	if !ok || f.ID != feature || f.Properties.DistrictID == MytishchiLocality {
		return houses.House{}, false
	}
	// Only immutable physical/catalog identity. Do not call Detail.
	h.Address = f.Properties.Address
	return h, true
}

// InventoryKnownHouse resolves only existing explicit identity indexes, not
// name matching, neighbor lookup, provider calls or a scan of city packs.
func (m *Map) InventoryKnownHouse(id string) (houses.House, bool) {
	if m == nil {
		return houses.House{}, false
	}
	candidates := []houses.House{}
	add := func(city, feature string) {
		if h, ok := m.InventoryFeatureIdentity(city, feature, id); ok {
			for _, old := range candidates {
				if old.CityID == h.CityID && old.FeatureID == h.FeatureID {
					return
				}
			}
			candidates = append(candidates, h)
		}
	}
	if f, ok := m.samuiHouses[id]; ok {
		add("samui", f)
	}
	if r := m.research; r != nil {
		r.mu.Lock()
		k := r.photoIDs[id]
		r.mu.Unlock()
		if c, f, ok := strings.Cut(k, "/"); ok {
			add(c, f)
		}
	}
	if q := m.mskPhotoReview; q != nil {
		if f, ok := q.houses[id]; ok {
			add("msk", f)
		}
	}
	if f, ok := mskDatedPhotoFeatureByHouseID(id); ok {
		add("msk", f)
	}
	if f, ok := m.curatedLandmarkHouseIDs[id]; ok {
		if p, ok := m.curatedLandmarkPins[f]; ok {
			add(p.City, f)
		}
	}
	if len(candidates) != 1 {
		return houses.House{}, false
	}
	return candidates[0], true
}

// InventoryPhotoBindings reads existing accepted references without calling
// Detail/Photo/HouseByID, which may initialize a lazy review journal. Dynamic
// stored association is deliberately not promoted to current visual proof.
func (m *Map) InventoryPhotoBindings(id string) []StoredMediaBinding {
	if m == nil {
		return nil
	}
	out := []StoredMediaBinding{}
	add := func(city, feature string, p *LicensedPhoto, provenance string) {
		h, ok := m.InventoryFeatureIdentity(city, feature, id)
		if !ok || p == nil || !validLicensedPhoto(p) || p.SubjectID != "" && p.SubjectID != feature {
			return
		}
		h.Photo = housePhotoFromLicensed(h, p)
		out = append(out, StoredMediaBinding{h, provenance, "stored_binding_current_unresolved"})
	}
	if r := m.research; r != nil {
		r.mu.Lock()
		k := r.photoIDs[id]
		c, f, ok := strings.Cut(k, "/")
		rec := r.db.Records[photoKey(c, f)]
		var p *LicensedPhoto
		// Night/experiment-only records are not inventory candidates.
		if ok && rec.Photo != nil && rec.Status != "researching" && rec.PhotoAttemptOrigin != "night_research" && rec.PhotoAttemptOrigin != "night_discovery" {
			copy := *rec.Photo
			p = &copy
		}
		r.mu.Unlock()
		if p != nil {
			add(c, f, p, "stored_photo_reference")
		}
	}
	if q := m.mskPhotoReview; q != nil {
		feature := q.houses[id]
		q.mu.Lock()
		var p *LicensedPhoto
		if i, ok := q.building[feature]; ok && q.lock != nil && !q.invalid {
			v := q.current[q.rows[i].CandidateID]
			if v.Decision == "accepted" && v.Photo != nil {
				copy := *v.Photo
				p = &copy
			}
		}
		q.mu.Unlock()
		if p != nil {
			add("msk", feature, p, "owner_review_reference")
		}
	}
	if feature, ok := mskDatedPhotoFeatureByHouseID(id); ok {
		if h, exact := m.InventoryFeatureIdentity("msk", feature, id); exact {
			d := Detail{City: "msk", ID: feature}
			if got, ok := m.attachMskDatedPhoto(d, h, time.Now().UTC()); ok {
				out = append(out, StoredMediaBinding{got.House.(houses.House), "dated_reviewed_reference", "stored_binding_current_unresolved"})
			}
		}
	}
	if f, ok := m.curatedLandmarkHouseIDs[id]; ok {
		if p, yes := m.curatedLandmarkPins[f]; yes {
			if h, ok := m.InventoryFeatureIdentity(p.City, p.FeatureID, id); ok {
				if f, exists := m.Feature(p.City, p.FeatureID); exists && m.curatedBinding(p, f) && p.validSource() {
					// Keep reviewed reference/hash even if it is now stale;
					// inventory does not imply the owner currently displays it.
					no := false
					h.Photo = &houses.Photo{ID: id, URL: houses.PhotoPath + id, Source: p.MediaURL, Page: p.SourcePage, OriginalURL: p.OriginalURL, Author: p.Author, License: p.License, LicenseURL: p.LicenseURL, CheckedAt: p.CheckedAt, SourceSHA1: p.OriginalSHA1, SourceSHA256: p.MediaSHA256, SourceBytes: p.Bytes, Usage: houses.PhotoDisplayOnly, SubjectID: p.FeatureID, IdentityBasis: "reviewed_exact_subject", CaptureDate: p.CaptureDate, CurrentAppearanceVerified: &no}
					out = append(out, StoredMediaBinding{h, "curated_reviewed_reference", "stored_binding_current_unresolved"})
				}
			}
		}
	}
	return out
}

// InventoryCuratedIDs enumerates only immutable pinned references, not raw
// directory names or journal records. Fresh exact binding checked separately.
func (m *Map) InventoryCuratedIDs() []string {
	if m == nil {
		return nil
	}
	out := make([]string, 0, len(m.curatedLandmarkHouseIDs))
	for id := range m.curatedLandmarkHouseIDs {
		out = append(out, id)
	}
	return out
}

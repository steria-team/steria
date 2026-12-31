package citymap

import "github.com/steria-team/steria/internal/houses"

// OwnerPhotoReference is called only after strict owner authorization on a
// single exact current card. It does not affect default Detail, map tiles,
// feed, search suggestions, photo proxy eligibility or drawing.
func (m *Map) OwnerPhotoReference(d Detail, h houses.House) *houses.PhotoReference {
	if d.City == "spb" {
		return houses.PublishedPhotoReference(h.Photo)
	}
	if !licensedCity(d.City) || h.CityID != d.City || h.FeatureID != d.ID {
		return nil
	}
	// Never substitute a candidate link for an already published actual
	// photo, even if that older photo's source page cannot be sanitized.
	if h.Photo != nil {
		return houses.PublishedPhotoReference(h.Photo)
	}
	if d.PhotoStatus == "ready" {
		return nil
	}

	// A previous exact source candidate can be returned even when its file
	// license was not accepted, only if the current identity still matches.
	var discovered *houses.PhotoReference
	if r := m.research; r != nil {
		req, reason := m.photoIdentity(d)
		rec := r.readKey(photoKey(d.City, d.ID))
		if reason == "" && rec.PhotoIdentity == photoIdentityFingerprint(req) && rec.PhotoReference.ValidDiscovery() {
			discovered = rec.PhotoReference
		}
	}
	if d.City != "msk" {
		return discovered
	}
	if m.mskPhotoReview == nil {
		// On the pinned production frame an unavailable review journal
		// must not resurrect a candidate the owner might have rejected.
		if pack := m.metro["msk"]; pack != nil && pack.manifest.FootprintsSHA256 == mskReviewPackSHA {
			return nil
		}
		return discovered
	}
	q := m.mskPhotoReview
	q.mu.Lock()
	defer q.mu.Unlock()
	// The sidecar binds exact building/typed address/point and unique file.
	// Owner's explicit rejection or identity uncertainty wins over any
	// duplicate newer discovery of the same source page.
	for i, row := range q.rows {
		if row.BuildingID != d.ID {
			continue
		}
		if e := q.ready(); e != nil {
			return nil
		}
		c := q.candidate(i)
		ref := houses.NewCommonsReference(c.SourceTitle, c.SourcePage, "wlm_exact_address_point", c.SourceRevisionURL)
		if ref == nil {
			return discovered
		}
		if c.Decision == "rejected" || c.Reason == "unclear_identity" {
			if discovered != nil && discovered.SourcePage == ref.SourcePage {
				return nil
			}
			return discovered
		}
		if discovered != nil {
			return discovered
		}
		if c.IdentityState == "exact_unique" && c.GeometryVerified && (c.Decision == "pending" || c.Decision == "unknown") {
			return ref
		}
		return nil
	}
	return discovered
}

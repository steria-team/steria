package citymap

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

// The viewport signal is independent of the selected reliability view. It
// denotes source-supported physical-building facts, not a name, address,
// geometry, photo, site/tenant tag, or an attempt merely having run.
func meaningfulFacts(f map[string]houses.BuildingFact) bool {
	for _, field := range unifiedFields {
		v := f[field]
		if v.Conflict {
			for _, s := range v.Sources {
				if houses.FactStrength(s.Confidence) >= 2 && meaningfulValue(s.Value) {
					return true
				}
			}
		}
		if houses.FactStrength(v.Confidence) >= 2 && meaningfulValue(v.Value) {
			return true
		}
	}
	return false
}
func meaningfulValue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "unknown", "неизвестно", "не установлен", "n/a", "0", "yes", "no", "building", "здание", "other", "другое":
		return false
	}
	return true
}

// Names/addresses alone cannot contribute to the meaningful map flag.
// Avoid building a full canonical graph when no relevant evidence exists.
func hasMeaningfulClaimCandidates(claims map[string][]Fact) bool {
	for _, field := range unifiedFields {
		if len(claims[field]) > 0 {
			return true
		}
	}
	return false
}
func meaningfulClaims(claims map[string][]Fact) bool {
	if !hasMeaningfulClaimCandidates(claims) {
		return false
	}
	return meaningfulFacts(houses.BuildBuildingFacts(claims))
}
func meaningfulReportedClaims(reported map[string]Fact) bool {
	for _, field := range unifiedFields {
		if f, ok := reported[field]; ok && f.Value != "" {
			return meaningfulClaims(houses.MergeBuildingClaims(nil, reported))
		}
	}
	return false
}
func viewportLookupID(city string, f *Feature) string {
	if city == "spb" && f.house != nil {
		return f.house.ID()
	}
	return f.ID
}
func (m *Map) viewportAnchor(city string, f *Feature) *OSMIdentity {
	if city == "bangkok" && f.Properties.SiteIdentity != nil && f.Properties.SiteIdentity.Decision == "accepted" {
		return f.Properties.SiteIdentity
	}
	if city == "samui" && m.osm != nil {
		if a, ok := m.osm.results[f.ID]; ok && a.Decision == "accepted" && publicOSMName(a.Name) {
			return &a
		}
	}
	return nil
}

// Derive the same identity digest from geometry already read for this
// viewport. Never call Feature/Detail/lookup once per contour or scan a pack.
func (m *Map) viewportIdentity(city string, f *Feature) (string, string) {
	if city == "spb" {
		h := f.house
		if h == nil || h.Lat == nil || h.Lon == nil {
			return "", ""
		}
		n := h.Name
		if houses.GenericBuildingLabel(n) {
			n = ""
		}
		return h.ID(), hashUnified(fmt.Sprintf("%s/%s\x00%s\x00%s\x00%f\x00%f", city, h.ID(), n, h.Address, *h.Lat, *h.Lon))
	}
	if len(f.center) != 2 || len(f.Geometry.Coordinates) == 0 {
		return f.ID, ""
	}
	name, addr := strings.TrimSpace(f.Properties.Name), strings.TrimSpace(f.Properties.Address)
	if MetroCity(city) {
		if name == "" {
			name = strings.TrimSpace(f.Properties.Reported["name"].Value)
		}
		if addr == "" {
			addr = strings.TrimSpace(f.Properties.Reported["address"].Value)
		}
	}
	if city == NYCCityID {
		a := f.Properties.Reported["address"]
		if a.Source.URL != nycAddressURL || a.Precision != "registered_address" || NYCNumericAddressKey(addr) == "" {
			return f.ID, ""
		}
		if f.Properties.Reported["name"].Source.URL != nycLandmarksURL {
			name = ""
		}
	}
	anchor := m.viewportAnchor(city, f)
	if anchor != nil && anchor.Scope == "site" && searchKey(name) == searchKey(anchor.Name) {
		name = ""
	}
	if genericManagedName(name) {
		name = ""
	}
	if !strings.ContainsAny(addr, "0123456789") {
		addr = ""
	}
	if anchor != nil && anchor.Scope == "building" {
		if name == "" && !genericManagedName(anchor.Name) {
			name = anchor.Name
		}
		if addr == "" && strings.ContainsAny(anchor.Address, "0123456789") {
			addr = anchor.Address
		}
	}
	if city == NYCCityID {
		addr = NYCNumericAddressKey(addr)
	}
	if !strings.ContainsAny(addr, "0123456789") {
		return f.ID, ""
	}
	raw := fmt.Sprintf("%s/%s\x00%s\x00%s\x00%f\x00%f", city, f.ID, name, addr, f.center[1], f.center[0])
	raw += "\x00" + f.Properties.SourceURL + "\x00" + f.Geometry.Type + "\x00" + hashUnified(string(f.Geometry.Coordinates))
	return f.ID, hashUnified(raw)
}
func (m *Map) viewportReviewed(city string, f *Feature) bool {
	if city == "spb" && f.house != nil && m.viewportFreeKnown[city+"/"+f.house.ID()] {
		return true
	}
	if city == "msk" && mskReviewedOK && mskReviewedAllowed[f.ID] && m.metro[city] != nil {
		d := metroDetail(city, f, m.metro[city].manifest.Snapshot)
		for _, r := range mskReviewed.Records {
			if r.FeatureID == f.ID && r.matches(d, f) && meaningfulClaims(mskReviewed.observations(r)) {
				return true
			}
		}
	}
	if freeBuildingOverlayOK && (city == "msk" || city == "bangkok") && m.metro[city] != nil {
		d := m.metro[city]
		if r, ok := freeBuildingOverlay.byLookup[city+"/"+f.ID]; ok && d.manifest.Snapshot == r.MapSnapshot && d.manifest.FootprintsSHA256 == r.FootprintsSHA256 && r.matchFeature(f, f.Geometry) {
			claims := map[string][]Fact{}
			for _, v := range r.Claims {
				if f.Properties.Reported[v.Field].Value == "" {
					claims[v.Field] = append(claims[v.Field], v.fact(freeBuildingOverlay.CheckedAt))
				}
			}
			if meaningfulClaims(claims) {
				return true
			}
		}
	}
	if claims := voloshinoyYears.claims(city, m.metro[city], f); meaningfulClaims(claims) {
		return true
	}
	if r, ok := cityYears.record(city, m.metro[city], f); ok && r.Kind == "new" {
		return true
	}
	if city == "msk" {
		if pin, ok := mytishchiOfficialPins[f.ID]; ok && pin.field == "years" &&
			meaningfulClaims(mytishchiOfficialFeatureClaims(city, m.metro[city], f)) {
			return true
		}
		if pin, ok := mytishchiSupplementalPins[f.ID]; ok && pin.year != "" &&
			meaningfulClaims(mytishchiSupplementalFeatureClaims(city, m.metro[city], f)) {
			return true
		}
	}
	if claims := bangkokRegistry.claims(city, m.metro[city], f); meaningfulClaims(claims) {
		return true
	}
	if facts := m.openFacts(city, f); len(facts) > 0 && meaningfulClaims(houses.MergeBuildingClaims(nil, facts)) {
		return true
	}
	if city == "samui" && f.ID == samuiReviewedPagodaID && m.osm != nil && m.osm.snapshot == curatedOSMSnapshot && m.osm.footprintsSHA256 == reviewedOperatorFootprintsSHA256 {
		idx := m.indexes[city]
		if idx != nil && idx.reviewedSamuiSource != nil && idx.reviewedSamuiSource.ID == "way/179791388" && idx.reviewedSamuiSource.Version == 5 && f.Properties.Name == samuiReviewedPagodaName && f.Properties.Address == "" && f.Properties.SourceURL == samuiReviewedPagodaSourceURL && f.Geometry.Type == "Polygon" && f.Properties.SiteIdentity == nil && f.Properties.SiteScope == "" && len(f.Properties.SiteReported) == 0 && m.viewportAnchor(city, f) == nil && idx.features[f.ID] != nil && m.uniqueFeature(idx.features[f.ID]) {
			raw, e := json.Marshal(f.Geometry)
			if e == nil && hashUnified(string(raw)) == samuiReviewedPagodaGeometrySHA256 {
				return meaningfulClaims(samuiReviewedPagodaObservations())
			}
		}
	}
	return false
}
func (m *Map) markViewportInfo(city string, r *FeatureCollection) {
	// Only selected <=500 features, one short in-memory journal lock per
	// journal; no extra disk lookups or network. Immutable maps copied by value.
	jobs := map[string]unifiedJob{}
	free := map[string]unifiedFreeJob{}
	legacy := map[string]record{}
	if u := m.unified; u != nil {
		u.mu.Lock()
		if len(u.db.Jobs) > 0 || len(u.db.Free) > 0 {
			for i := range r.Features {
				f := &r.Features[i]
				k := city + "/" + viewportLookupID(city, f)
				if j, ok := u.db.Jobs[k]; ok && hasMeaningfulClaimCandidates(j.Claims) {
					jobs[k] = j
				}
				if j, ok := u.db.Free[k]; ok && hasMeaningfulClaimCandidates(j.Claims) {
					free[k] = j
				}
			}
		}
		u.mu.Unlock()
	}
	if old := m.research; old != nil && city == "samui" {
		old.mu.Lock()
		for i := range r.Features {
			k := key(city, r.Features[i].ID)
			if rec, ok := old.db.Records[k]; ok {
				legacy[k] = rec
			}
		}
		old.mu.Unlock()
	}
	for i := range r.Features {
		f := &r.Features[i]
		has := meaningfulReportedClaims(f.Properties.Reported)
		if !has && f.house != nil {
			h := *f.house
			if h.Purpose == nil {
				h.Purpose = h.KnownPurpose()
			}
			has = meaningfulFacts(houses.LegacyBuildingFacts(h))
		}
		if !has {
			has = m.viewportReviewed(city, f)
		}
		if !has && city == "samui" {
			if rec, ok := legacy[key(city, f.ID)]; ok {
				anchor := m.viewportAnchor(city, f)
				siteBound := anchor != nil && anchor.Scope == "site" && searchKey(f.Properties.Name) == searchKey(anchor.Name)
				valid := rec.AnchorID != "" && anchor != nil && anchor.Scope == "building" && anchor.SourceID == rec.AnchorID && anchor.SourceVersion == rec.AnchorVersion
				if rec.AnchorID == "" && !siteBound {
					if idx := m.indexes[city]; idx != nil && idx.features[f.ID] != nil && m.uniqueFeature(idx.features[f.ID]) {
						valid = true
					}
				}
				if valid {
					has = meaningfulClaims(houses.MergeBuildingClaims(rec.FactClaims, rec.Info))
				}
			}
		}
		if !has && (len(free) > 0 || len(jobs) > 0) {
			id := viewportLookupID(city, f)
			k := city + "/" + id
			fj, freeOK := free[k]
			pj, paidOK := jobs[k]
			// Geometry fingerprint is needed only for a candidate exact ID.
			// Never weaken the identity comparison or promote a stale claim.
			if freeOK || paidOK {
				checkedID, identity := m.viewportIdentity(city, f)
				if checkedID == id && identity != "" {
					if freeOK && fj.Identity == identity {
						has = meaningfulClaims(fj.Claims)
					}
					if !has && paidOK && pj.Identity == identity {
						has = meaningfulClaims(pj.Claims)
					}
				}
			}
		}
		f.Properties.HasMeaningfulInfo = &has
		if MetroCity(city) {
			f.Properties.Reported = nil
			f.Properties.SiteReported = nil
			f.Properties.SiteIdentity = nil
			f.Properties.Aliases = nil
		}
	}
}

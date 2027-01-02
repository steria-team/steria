package citymap

import (
	"os"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

// Canonical detail is a pure read projection over immutable inputs and the
// same durable journal used by explicit authenticated research/purpose jobs.
// Never copy site_info; never update on GET or load every map record eagerly.
func (m *Map) canonicalDetail(d Detail) Detail {
	if os.Getenv("MAP_CANONICAL_FACTS_ENABLED") == "false" {
		return d
	}
	h, ok := d.House.(houses.House)
	if !ok {
		return d
	}
	if !licensedCity(d.City) {
		// HTTP describe can additionally attach SPB's shared legacy purpose cache.
		h.BuildingFacts = houses.LegacyBuildingFacts(h)
		h = m.ProjectUnifiedLegacy(h)
		d.BuildingFacts = h.BuildingFacts
		d.House = h
		return d
	}
	claims := map[string][]Fact{}
	base := map[string]Fact{}
	for key, f := range h.ResearchInfo {
		if houses.BuildingField(key) {
			base[key] = f
		}
	}
	rawName, rawAddress := d.Name, d.Address
	// The original map geometry label is not a verified building identity.
	// On metro data the immutable pack already carries source metadata.
	var mapSource Source
	if len(d.Sources) > 0 {
		mapSource = d.Sources[0]
	}
	if mapSource.Title == "OpenStreetMap" || strings.Contains(mapSource.URL, "openstreetmap.org/") {
		mapSource.Title = "OpenStreetMap"
		if d.City == "samui" && m.osm != nil {
			mapSource.Snapshot = m.osm.snapshot
		}
		mapSource.License = "ODbL-1.0"
		mapSource.LicenseURL = "https://opendatacommons.org/licenses/odbl/1-0/"
	}
	// A raw OSM name identical to a site anchor identifies the contained
	// establishment, not necessarily the whole physical building.
	siteName := d.SiteInfo["name"].Value
	if siteName == "" && d.City == "samui" {
		if a, ok := m.OSMIdentity(d.City, d.ID); ok && a.Scope == "site" {
			siteName = a.Name
		}
	}
	siteBound := rawName != "" && siteName != "" && searchKey(rawName) == searchKey(siteName)
	if siteBound {
		rawName = ""
		if f, ok := base["name"]; ok && strings.Contains(f.Source.URL, "openstreetmap.org/") {
			delete(base, "name")
		}
	}
	for field, value := range map[string]string{"name": rawName, "address": rawAddress} {
		if value == "" {
			continue
		}
		// NYC labels already carry per-field source-reported OTI/LPC
		// evidence. Do not append a fictitious map-label claim from geometry.
		if f, ok := base[field]; d.City == NYCCityID && ok && f.Value == value {
			continue
		}
		if f, ok := base[field]; ok && strings.Contains(f.Source.URL, "openstreetmap.org/") && searchKey(f.Value) == searchKey(value) {
			// Source-dataset flags in the old pack were shared with historical
			// facts, but raw map labels are a distinct lower-precision category.
			f.Confidence = "map_derived"
			f.Evidence = "map_label"
			if f.Source.Snapshot == "" {
				f.Source.Snapshot = mapSource.Snapshot
			}
			// This is a real map snapshot date, not an independent verification.
			f.CheckedAt = f.Source.Snapshot
			base[field] = f
		} else {
			claims = houses.MergeBuildingClaims(claims, map[string]Fact{field: {Value: value, Source: mapSource, Confidence: "map_derived", Evidence: "map_label", CheckedAt: mapSource.Snapshot}})
		}
	}
	// A managed building-anchor mismatch invalidates that record's claims.
	// Do not re-promote its legacy payload in the canonical view.
	if d.City == "samui" && m.research != nil {
		rec := m.research.read(d.City, d.ID)
		valid := rec.AnchorID == "" && !siteBound && d.Reason != "ambiguous_building" && d.Reason != "unidentified_building" || rec.AnchorID != "" && m.validBuildingAnchor(d.City, d.ID, rec.AnchorID, rec.AnchorVersion)
		if valid {
			// Only building record keys are considered; same city/feature may also
			// have a separate site/ key. Never read the latter here.
			claims = houses.MergeBuildingClaims(claims, rec.Info)
			for field, values := range rec.FactClaims {
				if houses.BuildingField(field) {
					if claims == nil {
						claims = map[string][]Fact{}
					}
					claims[field] = append(claims[field], values...)
				}
			}
		} else {
			for field, f := range base {
				if old, exists := rec.Info[field]; exists && f.Value == old.Value && f.Source.URL == old.Source.URL {
					delete(base, field)
				}
			}
		}
	}
	if d.City == "msk" && m.research != nil {
		rec := m.research.read(d.City, d.ID)
		if rec.PhotoIdentity != "" {
			req, reason := m.moscowIdentity(d)
			if reason == "" && rec.PhotoIdentity == photoIdentityFingerprint(req) {
				claims = houses.MergeBuildingClaims(claims, rec.Info)
				for field, values := range rec.FactClaims {
					if houses.BuildingField(field) {
						if claims == nil {
							claims = map[string][]Fact{}
						}
						claims[field] = append(claims[field], values...)
					}
				}
			}
		}
	}
	claims = houses.MergeBuildingClaims(claims, base)
	// The independent purpose record may present stronger evidence or a real
	// disagreement even when the old card had already filled that field.
	if m.research != nil {
		rec := m.research.readKey(purposeKey(d.City, d.ID))
		if (len(rec.Info) > 0 || len(rec.FactClaims) > 0) && rec.PhotoIdentity != "" {
			req, reason := m.photoIdentity(d)
			req.PurposeOnly = true
			req.PhotoOnly = false
			req.ExplicitPhoto = false
			if reason == "" && rec.PhotoIdentity == photoIdentityFingerprint(req) {
				only := map[string]Fact{}
				for _, field := range []string{"purpose", "original_purpose"} {
					if f, ok := rec.Info[field]; ok && f.IsVerified() {
						only[field] = f
					}
				}
				for _, field := range []string{"purpose", "original_purpose"} {
					for _, f := range rec.FactClaims[field] {
						if f.IsVerified() {
							if claims == nil {
								claims = map[string][]Fact{}
							}
							claims[field] = append(claims[field], f)
						}
					}
				}
				claims = houses.MergeBuildingClaims(claims, only)
			}
		}
	}
	// Exact, offline manually reviewed building observations are additional
	// canonical claims. They are never written into the pack, legacy card,
	// paid research journal, site records, or experiment accounting.
	for field, values := range m.reviewedMoscowClaims(d) {
		if claims == nil {
			claims = map[string][]Fact{}
		}
		claims[field] = append(claims[field], values...)
	}
	// One independently reviewed exact Samui physical building, not the
	// separate display-only site observations.
	for field, values := range m.reviewedSamuiClaims(d) {
		if claims == nil {
			claims = map[string][]Fact{}
		}
		claims[field] = append(claims[field], values...)
	}
	h.BuildingFacts = houses.BuildBuildingFacts(claims)
	if m.unified != nil || m.unifiedFreeClaims != nil {
		d.House = h
		req, reason := m.photoIdentity(d)
		identity := ""
		if reason == "" {
			identity = m.unifiedIdentity(d.City, d.ID, req)
		}
		h.BuildingFacts = m.unifiedProject(d.City, d.ID, identity, h.BuildingFacts)
		if m.unifiedFreeClaims != nil {
			m.confirmByRegister(d.City, d.ID, h.BuildingFacts)
		}
	}
	// Reviewed street-local observations preserve existing cached facts.
	if extra := m.voloshinoyYearClaims(d.City, d.ID); len(extra) > 0 {
		h.BuildingFacts = mergeVoloshinoyYearClaims(h.BuildingFacts, extra)
	}
	if r, ok := m.cityYearRecord(d.City, d.ID); ok {
		h.BuildingFacts = mergeCityYearRecord(h.BuildingFacts, r)
	}
	if extra := m.mytishchiSupplementalClaims(d.City, d.ID); len(extra) > 0 {
		h.BuildingFacts = mergeMytishchiSupplementalClaims(h.BuildingFacts, extra)
	}
	if extra := m.mytishchiOfficialClaims(d.City, d.ID); len(extra) > 0 {
		h.BuildingFacts = mergeMytishchiOfficialClaims(h.BuildingFacts, extra)
	}
	// Thai registry facts are contextual/qualified read-only claims.
	// Apply after existing immutable and saved claims: no overwrite.
	if extra := m.bangkokRegisterClaims(d.City, d.ID); len(extra) > 0 {
		h.BuildingFacts = mergeMissing(h.BuildingFacts, extra)
	}
	d.BuildingFacts = h.BuildingFacts
	d.House = h
	return d
}

package citymap

import (
	"maps"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

const samuiPlacesSourceURL = "https://docs.overturemaps.org/blog/2026/12/16/release-notes/"
const samuiPlacesLicenseURL = "https://cdla.dev/permissive-2-0/"

type samuiSiteAddress struct {
	way, geometry, footprintName                               string
	version                                                    int
	anchorID, anchorName                                       string
	anchorVersion                                              int
	place, address, gers, match                                string
	anchorReason, operatorURL, operatorTitle, operatorSourceID string
}

// Prefer the unchanged previous wave if two static maps ever overlap.
// New sources cannot replace an existing Overture observation.
func reviewedSamuiSiteAddress(id string) (samuiSiteAddress, bool) {
	if entry, ok := samuiSiteAddresses[id]; ok {
		return entry, true
	}
	entry, ok := samuiOperatorSiteAddresses[id]
	return entry, ok
}

// attachSamuiSiteAddress is a read-only card projection, after building facts
// and capabilities have already been calculated. No address can become a
// building identity, alias, generation input, search target or building fact.
// A POI or a resort's postal address is not evidence about its individual roof.
func (m *Map) attachSamuiSiteAddress(d Detail) Detail {
	if d.City != "samui" || d.Address != "" || m.osm == nil ||
		m.osm.snapshot != curatedOSMSnapshot || m.osm.footprintsSHA256 != reviewedOperatorFootprintsSHA256 {
		return d
	}
	entry, ok := reviewedSamuiSiteAddress(d.ID)
	idx := m.indexes["samui"]
	if !ok || idx == nil {
		return d
	}
	h, ok := d.House.(houses.House)
	if !ok || (d.SiteScope != "" && d.SiteScope != "site" && d.SiteScope != "organization") || (h.SiteScope != "" && h.SiteScope != "site" && h.SiteScope != "organization") || h.CityID != d.City || h.FeatureID != d.ID || h.SiteInfo["address"].Value != "" || d.SiteInfo["address"].Value != "" {
		return d
	}
	f := idx.features[d.ID]
	binding := idx.samuiSiteAddressBindings[d.ID]
	if f == nil || binding == nil || binding.ID != entry.way || binding.Version != entry.version ||
		f.ID != d.ID || f.Properties.Source != "OpenStreetMap" || f.Properties.SourceURL != "https://www.openstreetmap.org/"+entry.way ||
		f.Properties.Name != entry.footprintName || d.Name != entry.footprintName || f.Properties.Address != "" ||
		f.Geometry.Type != "Polygon" || len(f.center) != 2 || d.Lon != f.center[0] || d.Lat != f.center[1] ||
		samuiReviewedGeometryHash(idx, f) != entry.geometry {
		return d
	}
	anchor, present := m.OSMDetail(d.City, d.ID)
	if !present {
		return d
	}
	if entry.anchorID != "" {
		if anchor.Decision != "accepted" || anchor.Scope != "site" || anchor.SourceID != entry.anchorID ||
			anchor.SourceVersion != entry.anchorVersion || anchor.Name != entry.anchorName || anchor.Address != "" ||
			entry.anchorReason != "" && anchor.Reason != entry.anchorReason {
			return d
		}
	} else if anchor.Decision != "rejected" || anchor.Reason != "no_unique_public_poi" || strings.TrimSpace(entry.footprintName) == "" {
		// The separately screened named contour can have no POI, but never an
		// ambiguous or conflicting one. Its name still names only a public place.
		return d
	}
	// Never combine this observation with an unrelated saved site identity.
	for _, info := range []map[string]Fact{d.SiteInfo, h.SiteInfo} {
		if name := info["name"].Value; name != "" && searchKey(name) != searchKey(entry.place) && searchKey(name) != searchKey(entry.anchorName) && searchKey(name) != searchKey(entry.footprintName) {
			return d
		}
	}
	if d.SiteSourceID != "" && d.SiteSourceID != entry.anchorID {
		return d
	}
	no := false
	fact := Fact{Value: entry.place + " · " + entry.address, Confidence: "source_reported", Verified: &no,
		CheckedAt: "2027-01-01", Evidence: "source_dataset", Precision: "associated_site_address",
		Source: Source{URL: samuiPlacesSourceURL, Title: "Overture Maps Places", SourceID: entry.gers, Match: entry.match,
			License: "CDLA-Permissive-2.0", LicenseURL: samuiPlacesLicenseURL, Snapshot: "2026-12-16"},
	}
	if entry.operatorURL != "" {
		// Only the three separately pinned operator rows reach this branch.
		// Their address is an ordinary published fact, not a TAT/Overture
		// licensed dataset claim; no invented license or GERS source ID.
		fact.CheckedAt = "2027-01-02"
		fact.Evidence = "reviewed_operator_site_address"
		fact.Source = Source{URL: entry.operatorURL, Title: entry.operatorTitle, SourceID: entry.operatorSourceID,
			Match: entry.match, Snapshot: "2027-01-02"}
	}
	d.SiteInfo = maps.Clone(d.SiteInfo)
	if d.SiteInfo == nil {
		d.SiteInfo = map[string]Fact{}
	}
	d.SiteInfo["address"] = fact
	h.SiteInfo = maps.Clone(h.SiteInfo)
	if h.SiteInfo == nil {
		h.SiteInfo = map[string]Fact{}
	}
	h.SiteInfo["address"] = fact
	if d.SiteScope == "" {
		d.SiteScope = "site"
	}
	if h.SiteScope == "" {
		h.SiteScope = "site"
	}
	d.House = h
	return d
}

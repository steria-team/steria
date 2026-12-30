package citymap

// CuratedSiteEvidence contains independently reviewed public site facts only.
// It is not a building identity, historical fact, alias for lookup, research
// input, or evidence for a particular roof/polygon. Values are checked against
// an exact versioned OSM source anchor before exposure.
type CuratedSiteEvidence struct {
	Scope        string  `json:"scope"`
	Relationship string  `json:"relationship"`
	Name         string  `json:"name"`
	Address      string  `json:"address,omitempty"`
	Category     string  `json:"category,omitempty"`
	SourceID     string  `json:"source_id,omitempty"`
	SourceURL    string  `json:"source_url"`
	CatalogURL   string  `json:"catalog_url,omitempty"`
	Publisher    string  `json:"publisher"`
	License      string  `json:"license"`
	CheckedAt    string  `json:"checked_at"`
	SourceLat    float64 `json:"source_lat,omitempty"`
	SourceLon    float64 `json:"source_lon,omitempty"`
	DistanceM    float64 `json:"distance_to_osm_m,omitempty"`
}

type curatedSiteEntry struct {
	featureID, osmID, osmName, osmAddress, osmPurpose string
	osmVersion                                        int
	evidence                                          CuratedSiteEvidence
}

const curatedOSMSnapshot = "2026-12-29T21:22:51Z"

// The narrow reviewed crosswalk is kept separate from the OSM data and never
// automatically updates when a new dataset is imported. Site names, addresses
// and classifications are factual values, not copied descriptions or images.
// The ONEP catalog does not specify a version of its attribution license.
func onepEvidence(id, name string, lat, lon, distance float64) CuratedSiteEvidence {
	return CuratedSiteEvidence{
		Scope: "site", Relationship: "reviewed_site_match", Name: name,
		Category: "religious_site",
		SourceID: id, SourceURL: "https://culturalenvi.onep.go.th/site/detail/" + id,
		CatalogURL: "https://data.go.th/en/dataset/https-culturalenvi-onep-go-th",
		Publisher:  "Office of Natural Resources and Environmental Policy and Planning (ONEP), Thailand",
		License:    "Creative Commons Attributions (version unspecified in catalog)",
		CheckedAt:  "2026-12-30", SourceLat: lat, SourceLon: lon, DistanceM: distance,
	}
}

var curatedSamuiSites = []curatedSiteEntry{
	{
		featureID: "samui-osm-way-189845960", osmID: "way/189845960", osmVersion: 4,
		osmName: "Samui Beach Resort", osmAddress: "124/11, Moo 3", osmPurpose: "building:hotel",
		evidence: CuratedSiteEvidence{
			Scope: "site", Relationship: "official_name_at_same_address",
			Name: "4U Resort Koh Samui", Address: "124/11 Moo 3, Ko Samui District, Surat Thani 84310",
			Category: "resort", SourceURL: "https://www.4uresortsamui.com/contact/",
			Publisher: "4U Resort Koh Samui", License: "public factual identifiers only; no content or image license asserted",
			CheckedAt: "2026-12-30",
		},
	},
	{
		featureID: "samui-osm-way-528654088", osmID: "node/1674507640", osmVersion: 6,
		osmName: "วัดสำเร็จ", osmPurpose: "amenity:place_of_worship",
		evidence: onepEvidence("6226", "วัดสำเร็จ", 9.4389, 100.0114, 8.4),
	},
	{
		featureID: "samui-osm-way-179920063", osmID: "node/1903687368", osmVersion: 9,
		osmName: "วัดศิลางู", osmPurpose: "amenity:place_of_worship",
		evidence: onepEvidence("6225", "วัดราชธรรมมาราม (วัดศิลางู)", 9.4511, 100.0309, 20.0),
	},
	{
		featureID: "samui-osm-way-169779988", osmID: "node/1674784003", osmVersion: 6,
		osmName: "วัดคีรีวงการาม", osmPurpose: "amenity:place_of_worship",
		evidence: onepEvidence("6230", "วัดคีรีวงการาม", 9.4559, 99.9358, 46.4),
	},
}

func reviewedSiteEvidence(city, id string, r OSMIdentity) *CuratedSiteEvidence {
	if city != "samui" || r.Decision != "accepted" || r.Scope != "site" ||
		r.Provenance != "osm" || r.Snapshot != curatedOSMSnapshot {
		return nil
	}
	for _, entry := range curatedSamuiSites {
		if entry.featureID == id && entry.osmID == r.SourceID && entry.osmVersion == r.SourceVersion &&
			entry.osmName == r.Name && entry.osmAddress == r.Address && entry.osmPurpose == r.Purpose {
			evidence := entry.evidence
			return &evidence
		}
	}
	return nil
}

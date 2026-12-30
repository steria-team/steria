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
	// Mapping-label status is a display-only temporal/semantic distinction.
	MappedNameStatus        string `json:"mapped_name_status,omitempty"`
	HistoricalName          string `json:"historical_name,omitempty"`
	HistoricalNameSourceURL string `json:"historical_name_source_url,omitempty"`
	AddressSourceURL        string `json:"address_source_url,omitempty"`
	LocationEvidenceURL     string `json:"location_evidence_url,omitempty"`
	LocationEvidenceKind    string `json:"location_evidence_kind,omitempty"`
	CorroboratingSourceURL  string `json:"corroborating_source_url,omitempty"`
	CorroboratingPublisher  string `json:"corroborating_publisher,omitempty"`
}

type curatedSiteEntry struct {
	featureID, osmID, osmName, osmAddress, osmPurpose string
	osmVersion                                        int
	footprintsSHA256                                  string // optional exact frozen geometry dataset digest
	evidence                                          CuratedSiteEvidence
}

const curatedOSMSnapshot = "2026-12-29T21:22:51Z"

const reviewedOperatorFootprintsSHA256 = "4452a5371bfffea15ec6fa7dc4c4dcdf2cf1497e3d41d43bafb1b702b10e27f2"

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
		featureID: "samui-osm-way-291067428", osmID: "way/291067428", osmVersion: 3,
		osmName: "Nora Chaweng", osmPurpose: "building:hotel",
		evidence: CuratedSiteEvidence{
			Scope: "site", Relationship: "operator_confirmed_former_site_name",
			Name: "Best Western Chaweng Samui", Address: "162/49-50 Moo 2 Chaweng Road, Bo Phut, Koh Samui, Suratthani 84320, Thailand",
			Category: "resort", SourceURL: "https://bwchawengsamui.com/location",
			AddressSourceURL: "https://bwchawengsamui.com/contact",
			Publisher:        "Best Western Chaweng Samui", License: "public factual identifiers only; no content or image license asserted",
			CheckedAt: "2026-12-30", MappedNameStatus: "former_site_name",
			HistoricalName: "Nora Chaweng Hotel", HistoricalNameSourceURL: "https://bwchawengsamui.com/location",
			// The embedded map viewport is not an object pin. Do not store
			// it as a source coordinate or claim continuity of a building.
		},
	},
	{
		featureID: "samui-osm-way-201742910", osmID: "node/1896107238", osmVersion: 3,
		osmName: "Chinese Temple", osmPurpose: "amenity:place_of_worship",
		evidence: CuratedSiteEvidence{
			Scope: "site", Relationship: "reviewed_public_shrine_site",
			Name: "ศาลเจ้าจาวเอ่งแซะแม่น้ำ", Category: "religious_site",
			SourceURL: "https://mgronline.com/south/detail/9670000012546",
			Publisher: "MGR Online (local interview with shrine committee)",
			License:   "public factual identifiers only; no content or image license asserted",
			CheckedAt: "2026-12-30", MappedNameStatus: "generic_site_descriptor",
			LocationEvidenceURL:  "https://wanderlog.com/place/details/562395",
			LocationEvidenceKind: "published_plus_code_pointer",
			// The reviewed public directory's plus-code cell center falls
			// inside the footprint. The directory links to Google, so keep
			// only the discovery citation; no copied point, surveyed location
			// or third-party map data is persisted.
		},
	},
	{
		featureID: "samui-osm-way-189845960", osmID: "way/189845960", osmVersion: 4,
		osmName: "Samui Beach Resort", osmAddress: "124/11, Moo 3", osmPurpose: "building:hotel",
		evidence: CuratedSiteEvidence{
			Scope: "site", Relationship: "official_name_at_same_address",
			Name: "4U Resort Koh Samui", Address: "124/11 Moo 3, Ko Samui District, Surat Thani 84310",
			Category: "resort", SourceURL: "https://www.4uresortsamui.com/contact/",
			Publisher: "4U Resort Koh Samui", License: "public factual identifiers only; no content or image license asserted",
			CheckedAt: "2026-12-30", MappedNameStatus: "historical_site_label",
			HistoricalName:          "Samui Beach Resort",
			HistoricalNameSourceURL: "https://www.oyster.com/thailand/hotels/samui-beach-resort/",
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
	{
		featureID: "samui-osm-way-528060872", osmID: "node/1561597753", osmVersion: 4,
		osmName: "Crystal Bay Beach Resort", osmPurpose: "tourism:hotel",
		footprintsSHA256: reviewedOperatorFootprintsSHA256,
		evidence: CuratedSiteEvidence{
			Scope: "site", Relationship: "reviewed_operator_site",
			Name: "Crystal Bay Beach Resort", Category: "hotel",
			SourceURL:              "https://crystalbaysamui.com/beachresort/",
			Publisher:              "Crystal Bay Samui",
			CorroboratingSourceURL: "https://au.sembo.com/d/hotel-TH-H196541_crystal_bay_beach_resort_koh_samui",
			CorroboratingPublisher: "Sembo",
			License:                "public factual identifiers only; no content or image license asserted",
			CheckedAt:              "2026-12-30",
			// Both independently published location pins fall outside the
			// selected footprint. They identify the hotel site, not a roof.
			// No source coordinates or unconfirmed street address are stored.
		},
	},
	{
		featureID: "samui-osm-way-532746570", osmID: "node/9789821918", osmVersion: 1,
		osmName: "Phensiri เพ็ญศิริ อาหารไทยพื้นบ้าน เกาะสมุย", osmPurpose: "amenity:restaurant",
		footprintsSHA256: reviewedOperatorFootprintsSHA256,
		evidence: CuratedSiteEvidence{
			Scope: "site", Relationship: "reviewed_operator_site",
			Name: "Phensiri (เพ็ญศิริ)", Category: "restaurant",
			Address:                "80/30 Moo 3, Suan Uthit Road, Chaweng Beach, Bo Phut, Ko Samui 84320",
			SourceURL:              "https://www.phensiri.com/",
			AddressSourceURL:       "https://www.phensiri.com/location/",
			Publisher:              "Phensiri",
			CorroboratingSourceURL: "https://api-tourismproduct.tourismthailand.org/uploads/2025/10/ebook/All_Eng_Green_Tourism_compress/file/10c2f106-3262-4f29-9477-2be9a055ae0e.pdf#page=253",
			CorroboratingPublisher: "Tourism Authority of Thailand (TAT)",
			License:                "public factual identifiers only; no content or image license asserted",
			CheckedAt:              "2026-12-30",
			// The public site address and external location pin do not
			// establish the identity or age of the individual contour.
		},
	},
}

func reviewedSiteEvidence(city, id string, r OSMIdentity, footprintsSHA256 string) *CuratedSiteEvidence {
	if city != "samui" || r.Decision != "accepted" || r.Scope != "site" ||
		r.Provenance != "osm" || r.Snapshot != curatedOSMSnapshot {
		return nil
	}
	for _, entry := range curatedSamuiSites {
		if entry.featureID == id && entry.osmID == r.SourceID && entry.osmVersion == r.SourceVersion &&
			entry.osmName == r.Name && entry.osmAddress == r.Address && entry.osmPurpose == r.Purpose &&
			(entry.footprintsSHA256 == "" || entry.footprintsSHA256 == footprintsSHA256) {
			evidence := entry.evidence
			return &evidence
		}
	}
	return nil
}

// The two new operator observations additionally verify the exact loaded
// individual polygon (also when the geometry is spooled). This catches
// mismatched loaded data rather than relying on the sidecar file hash only.
// Earlier six source reviews retain their existing behavior.
func (m *Map) reviewedSiteEvidence(city, id string, r OSMIdentity) *CuratedSiteEvidence {
	e := reviewedSiteEvidence(city, id, r, m.osm.footprintsSHA256)
	if e == nil || e.Relationship != "reviewed_operator_site" {
		return e
	}
	var want string
	switch id {
	case "samui-osm-way-528060872":
		want = "828a5346dfdc91dbd9af98aed20d5fe2048d802bfb0474478e5f02c3f18315d8"
	case "samui-osm-way-532746570":
		want = "b43b2f395ad1fea43397721d8650be02b47417ba63f6962b5ac2dd77490ee509"
	default:
		return nil
	}
	idx := m.indexes[city]
	if idx == nil {
		return nil
	}
	f := idx.features[id]
	if f == nil || samuiReviewedGeometryHash(idx, f) != want {
		return nil
	}
	return e
}

// These explicitly reviewed anchors cannot safely authorize a new paid
// lookup using their outdated or non-distinctive source label. Never replace
// that label with curated site evidence as building/retrieval identity.
func (m *Map) reviewedSiteLabelUnresolved(city, id string) bool {
	if m == nil || city != "samui" {
		return false
	}
	d, ok := m.OSMDetail(city, id)
	return ok && d.SiteEvidence != nil && d.SiteEvidence.MappedNameStatus != ""
}

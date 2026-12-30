package citymap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/steria-team/steria/internal/houses"
)

const (
	samuiReviewedVersion              = "samui-reviewed-building-v1-2026-12-30"
	samuiReviewedPagodaID             = "samui-osm-way-179791388"
	samuiReviewedPagodaName           = "วัดพระเจดีย์แหลมสอ"
	samuiReviewedPagodaGeometrySHA256 = "6b438dde85aff38dbe9f48fa641fd8b8c037cfff4621223bfeb204742bce56fc"
	samuiReviewedPagodaSourceURL      = "https://www.openstreetmap.org/way/179791388"
)

// Only the exact raw way metadata needed to validate this physical review
// is retained privately. The legacy Feature and Properties JSON is unchanged.
// RawMessage means unrelated/malformed extra source metadata cannot break the
// previously permissive decoder; this exact entry simply fails closed.
type samuiReviewedInputFeature struct {
	Feature
	Properties struct {
		Properties
		SourceID      json.RawMessage `json:"source_id"`
		SourceVersion json.RawMessage `json:"source_version"`
	} `json:"properties"`
}
type samuiReviewedSourceBinding struct {
	ID      string
	Version int
}

func (r samuiReviewedInputFeature) reviewedSource() *samuiReviewedSourceBinding {
	var b samuiReviewedSourceBinding
	if json.Unmarshal(r.Properties.SourceID, &b.ID) != nil || json.Unmarshal(r.Properties.SourceVersion, &b.Version) != nil {
		return nil
	}
	return &b
}

// Exact outline identity, even when geometry is held in the existing disk
// spool. No lookup by distance, name alone, nearby POI or new search alias.
func samuiReviewedGeometryHash(idx *cityIndex, f *Feature) string {
	g := f.Geometry
	if f.bytes > 0 {
		if idx == nil || idx.geometry == nil {
			return ""
		}
		g.Coordinates = make(json.RawMessage, f.bytes)
		if _, err := idx.geometry.ReadAt(g.Coordinates, f.offset); err != nil {
			return ""
		}
	}
	raw, err := json.Marshal(g)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (m *Map) reviewedSamuiClaims(d Detail) map[string][]Fact {
	if d.City != "samui" || d.ID != samuiReviewedPagodaID ||
		d.Name != samuiReviewedPagodaName || d.Address != "" ||
		m.osm == nil || m.osm.snapshot != curatedOSMSnapshot ||
		m.osm.footprintsSHA256 != reviewedOperatorFootprintsSHA256 {
		return nil
	}
	idx := m.indexes[d.City]
	if idx == nil || idx.reviewedSamuiSource == nil || idx.reviewedSamuiSource.ID != "way/179791388" || idx.reviewedSamuiSource.Version != 5 {
		return nil
	}
	f := idx.features[d.ID]
	if f == nil || f.ID != d.ID || f.Properties.Name != d.Name || f.Properties.Address != d.Address ||
		f.Properties.Source != "OpenStreetMap" || f.Properties.SourceURL != samuiReviewedPagodaSourceURL ||
		f.Geometry.Type != "Polygon" || len(f.center) != 2 ||
		d.Lon != f.center[0] || d.Lat != f.center[1] ||
		samuiReviewedGeometryHash(idx, f) != samuiReviewedPagodaGeometrySHA256 ||
		!m.uniqueFeature(f) || len(d.Sources) == 0 || d.Sources[0].URL != samuiReviewedPagodaSourceURL ||
		d.SiteSourceID != "" || d.SiteScope != "" || len(d.SiteInfo) != 0 ||
		d.ResearchScope == "site" || f.Properties.SiteIdentity != nil || f.Properties.SiteScope != "" || len(f.Properties.SiteReported) != 0 {
		return nil
	}
	// The reviewed object is a physical, individually named pagoda. Do not
	// override a subsequently accepted site/POI anchor for this contour.
	if _, accepted := m.OSMIdentity(d.City, d.ID); accepted {
		return nil
	}
	h, ok := d.House.(houses.House)
	if !ok || h.CityID != d.City || h.FeatureID != d.ID || h.Name != d.Name || h.Address != d.Address {
		return nil
	}
	return samuiReviewedPagodaObservations()
}

// Short factual identifiers, no source text/photos or unsupported dates.
// Independent official environmental and tourism publications confirm the
// purpose; the style remains a single source report. The local GPS pointer
// and Ministry account were identity disambiguators, not copied coordinates,
// geometry, construction dates or independently corroborated style.
func samuiReviewedPagodaObservations() map[string][]Fact {
	const onep = "https://culturalenvi.onep.go.th/site/detail/6229"
	const tourism = "https://www.thailandtourismdirectory.go.th/en/attraction/2125"
	fact := func(value, source, title, sourceID, published, confidence, precision string, verified bool) Fact {
		return Fact{
			Value: value, Source: Source{
				URL: source, Title: title, SourceID: samuiReviewedVersion + "/" + sourceID,
				Match: "mapped physical building", Snapshot: published,
			},
			CheckedAt: "2026-12-30", Confidence: confidence,
			Verified: &verified, Evidence: "reviewed_public_facts", Precision: precision,
		}
	}
	return map[string][]Fact{
		"purpose": {
			fact("Буддийская пагода-реликварий", onep, "Office of Natural Resources and Environmental Policy and Planning (ONEP)", "onep-6229", "2022-11-03", "verified", "building_use", true),
			fact("Буддийская пагода-реликварий", tourism, "Thailand Tourism Directory", "tourism-2125", "", "verified", "building_use", true),
		},
		"style": {
			fact("Архитектура Шривиджая", tourism, "Thailand Tourism Directory", "tourism-2125", "", "source_reported", "source_style_label", false),
		},
	}
}

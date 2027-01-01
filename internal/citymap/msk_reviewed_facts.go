package citymap

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

// This immutable, manually reviewed data is intentionally separate from the
// pack, provider journal and nightly experiment. Only these exact physical
// building contours can receive it.
const mskReviewedVersion = "msk-reviewed-facts-v1-2027-01-01"

//go:embed msk_reviewed_facts_v1.json
var mskReviewedBytes []byte

type mskReviewedSource struct {
	Title     string  `json:"title"`
	URL       string  `json:"url"`
	Publisher string  `json:"publisher"`
	Published string  `json:"published"`
	License   *string `json:"license"`
}
type mskReviewedClaim struct {
	Field     string   `json:"field"`
	Value     string   `json:"value"`
	Precision string   `json:"precision"`
	Sources   []string `json:"sources"`
}
type mskReviewedRecord struct {
	City           string             `json:"city"`
	CheckedAt      string             `json:"checked_at"`
	FeatureID      string             `json:"feature_id"`
	Scope          string             `json:"scope"`
	OSMSourceURL   string             `json:"osm_source_url"`
	OSMName        string             `json:"osm_name"`
	OSMAddress     string             `json:"osm_address"`
	GeometrySHA256 string             `json:"geometry_sha256"`
	Claims         []mskReviewedClaim `json:"claims"`
}
type mskReviewedData struct {
	Version   string                       `json:"version"`
	CheckedAt string                       `json:"checked_at"`
	Sources   map[string]mskReviewedSource `json:"sources"`
	Records   []mskReviewedRecord          `json:"records"`
}

// Exact finite key set: a future unreviewed edit cannot silently broaden the
// rollout or attach a record to a different source contour.
var mskReviewedAllowed = map[string]bool{
	"msk-osm-way-49494822":     true,
	"msk-osm-relation-5371132": true,
	"msk-osm-way-52475408":     true,
	"msk-osm-relation-5969167": true,
}

var mskReviewed, mskReviewedOK = loadMskReviewedFacts(mskReviewedBytes)

func loadMskReviewedFacts(raw []byte) (mskReviewedData, bool) {
	var data mskReviewedData
	if json.Unmarshal(raw, &data) != nil || data.Version != mskReviewedVersion || data.CheckedAt != "2027-01-01" || len(data.Records) != len(mskReviewedAllowed) {
		return mskReviewedData{}, false
	}
	seen := map[string]bool{}
	for _, s := range data.Sources {
		u, err := url.Parse(s.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() != "" || s.Publisher == "" || s.Title == "" || s.License != nil {
			return mskReviewedData{}, false
		}
	}
	for _, r := range data.Records {
		h, err := hex.DecodeString(r.GeometrySHA256)
		// Keep the earlier review dates; a new record must not relabel old
		// evidence as if the sources were all checked again today.
		wantDate := "2026-12-30"
		if r.FeatureID == "msk-osm-relation-5969167" {
			wantDate = "2027-01-01"
		}
		if r.CheckedAt != wantDate || r.City != "msk" || r.Scope != "building" || !mskReviewedAllowed[r.FeatureID] || seen[r.FeatureID] || err != nil || len(h) != sha256.Size || r.OSMName == "" || r.OSMAddress == "" || r.OSMSourceURL == "" || len(r.Claims) == 0 {
			return mskReviewedData{}, false
		}
		seen[r.FeatureID] = true
		fields := map[string]bool{}
		for _, c := range r.Claims {
			if !houses.BuildingField(c.Field) || fields[c.Field] || strings.TrimSpace(c.Value) == "" || c.Precision == "" || len(c.Sources) == 0 || len(c.Sources) > 3 {
				return mskReviewedData{}, false
			}
			fields[c.Field] = true
			ids := map[string]bool{}
			for _, id := range c.Sources {
				if _, ok := data.Sources[id]; !ok || ids[id] {
					return mskReviewedData{}, false
				}
				ids[id] = true
			}
		}
	}
	return data, true
}

func mskReviewedGeometrySHA(g Geometry) string {
	raw, err := json.Marshal(g)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (r mskReviewedRecord) matches(d Detail, f *Feature) bool {
	if f == nil || d.City != r.City || d.ID != r.FeatureID || f.ID != r.FeatureID ||
		d.Name != r.OSMName || d.Address != r.OSMAddress ||
		f.Properties.Name != r.OSMName || f.Properties.Address != r.OSMAddress ||
		f.Properties.Source != "OpenStreetMap" || f.Properties.SourceURL != r.OSMSourceURL ||
		f.Geometry.Type != "Polygon" || mskReviewedGeometrySHA(f.Geometry) != r.GeometrySHA256 ||
		d.SiteScope != "" || d.SiteSourceID != "" || len(d.SiteInfo) != 0 || d.ResearchScope == "site" ||
		f.Properties.SiteIdentity != nil || f.Properties.SiteScope != "" || len(f.Properties.SiteReported) != 0 {
		return false
	}
	// The Detail must be a projection of this immutable contour, not a
	// detached lookup result or a nearby feature with the same address.
	h, ok := d.House.(houses.House)
	return ok && h.CityID == r.City && h.FeatureID == r.FeatureID &&
		len(f.center) == 2 && d.Lon == f.center[0] && d.Lat == f.center[1] &&
		len(d.Sources) != 0 && d.Sources[0].URL == r.OSMSourceURL
}

// Returns fresh observation slices without mutating the embedded data, the
// provider result, or any shared cache. Two different reviewed publishers are
// required for verified confidence. Multiple pages by a single publisher
// remain source_reported, never synthetic corroboration.
func (data mskReviewedData) observations(r mskReviewedRecord) map[string][]Fact {
	result := map[string][]Fact{}
	for _, c := range r.Claims {
		publishers := map[string]bool{}
		for _, id := range c.Sources {
			publishers[data.Sources[id].Publisher] = true
		}
		verified := len(publishers) >= 2
		confidence := "source_reported"
		if verified {
			confidence = "verified"
		}
		for _, id := range c.Sources {
			s := data.Sources[id]
			result[c.Field] = append(result[c.Field], Fact{
				Value: c.Value, Source: Source{
					URL: s.URL, Title: s.Title, SourceID: data.Version + "/" + id,
					Match: "mapped physical building", Snapshot: s.Published,
				},
				CheckedAt: r.CheckedAt, Confidence: confidence, Verified: &verified,
				Evidence: "reviewed_public_facts", Precision: c.Precision,
			})
		}
	}
	return result
}

func (m *Map) reviewedMoscowClaims(d Detail) map[string][]Fact {
	if !mskReviewedOK || d.City != "msk" || !mskReviewedAllowed[d.ID] {
		return nil
	}
	disk := m.metro[d.City]
	if disk == nil || disk.manifest.City != d.City {
		return nil
	}
	for _, r := range mskReviewed.Records {
		if r.FeatureID != d.ID {
			continue
		}
		f, ok := disk.byID(d.ID)
		if !ok || !r.matches(d, f) {
			return nil
		}
		return mskReviewed.observations(r)
	}
	return nil
}

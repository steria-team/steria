package citymap

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

// Only independently reviewed, snapshot-bound rows from the published
// Fine Arts Department dataset and individual Department of Lands pages.
// Registration is a contextual fact, never evidence of construction date.
// A probable association may only provide the contextual heritage field.
// No network, alias edits, generation eligibility or persistent writes.
const bangkokFADURL = "https://data.go.th/en/dataset/gis-finearts"
const bangkokRegistryDate = "2027-01-01"
const bangkokFADSnapshot = "2026-08-10"

//go:embed bangkok_registers_v1.json
var bangkokRegistryBytes []byte

type bangkokRegistryClaim struct {
	Field     string `json:"field"`
	Value     string `json:"value"`
	Precision string `json:"precision"`
}

type bangkokRegistryRecord struct {
	FeatureID      string                 `json:"feature_id"`
	GeometrySHA256 string                 `json:"geometry_sha256"`
	MapName        string                 `json:"map_name"`
	MapAddress     string                 `json:"map_address"`
	SourceID       string                 `json:"source_id"`
	SourceURL      string                 `json:"source_url"`
	SourceKind     string                 `json:"source_kind"`
	Match          string                 `json:"match"`
	OSMVersion     int                    `json:"osm_version"`
	OSMName        string                 `json:"osm_name"`
	DataName       string                 `json:"data_name"`
	Claims         []bangkokRegistryClaim `json:"claims"`
}

type bangkokRegistryData struct {
	Version          int                     `json:"version"`
	CheckedAt        string                  `json:"checked_at"`
	FADSnapshot      string                  `json:"fad_snapshot"`
	FADSHA256        string                  `json:"fad_sha256"`
	MapSnapshot      string                  `json:"map_snapshot"`
	FootprintsSHA256 string                  `json:"footprints_sha256"`
	Records          []bangkokRegistryRecord `json:"records"`
	byID             map[string]bangkokRegistryRecord
}

var bangkokRegistryID = regexp.MustCompile(`^bangkok-osm-(way|relation)-[1-9][0-9]*$`)
var bangkokFADID = regexp.MustCompile(`^fad-[1-9][0-9]*$`)
var bangkokDOLID = regexp.MustCompile(`^[1-9][0-9]{17}$`)
var bangkokRegistry = loadBangkokRegistry(bangkokRegistryBytes)

func (r bangkokRegistryRecord) fact(c bangkokRegistryClaim) Fact {
	no := false
	src := Source{URL: r.SourceURL, SourceID: r.SourceID, Match: "thai_register_" + r.Match}
	if r.SourceKind == "fad" {
		src.Title = "Fine Arts Department / BKKx" + " · " + r.SourceID
		// Official catalogue specifies attribution without a version;
		// do not invent a licence URL. OSM relocation is ODbL, as noted.
		src.License = "CC BY; геопривязка © OpenStreetMap contributors, ODbL 1.0"
		src.Snapshot = bangkokFADSnapshot
	} else {
		src.Title = "Department of Lands, Thailand"
	}
	return Fact{Value: c.Value, Source: src, CheckedAt: bangkokRegistryDate, Confidence: "source_reported", Verified: &no,
		Evidence: "thai_reviewed_register", Precision: c.Precision}
}

func loadBangkokRegistry(raw []byte) bangkokRegistryData {
	var d bangkokRegistryData
	if json.Unmarshal(raw, &d) != nil || d.Version != 1 || d.CheckedAt != bangkokRegistryDate || d.FADSnapshot != bangkokFADSnapshot ||
		d.FADSHA256 != "25fff1e3138a1f14b0dd763ccefc19cf0620e1763573f61db79d73fc712c66c1" ||
		d.MapSnapshot == "" || !freeSHA.MatchString(d.FootprintsSHA256) || len(d.Records) == 0 || len(d.Records) > 1000 {
		return bangkokRegistryData{}
	}
	d.byID = make(map[string]bangkokRegistryRecord, len(d.Records))
	seenSource := map[string]bool{}
	for _, r := range d.Records {
		if !bangkokRegistryID.MatchString(r.FeatureID) || !freeSHA.MatchString(r.GeometrySHA256) || r.OSMVersion < 1 ||
			r.DataName == "" || len(r.Claims) == 0 || len(r.Claims) > 5 || seenSource[r.SourceKind+"/"+r.SourceID] {
			return bangkokRegistryData{}
		}
		if _, exists := d.byID[r.FeatureID]; exists {
			return bangkokRegistryData{}
		}
		seenSource[r.SourceKind+"/"+r.SourceID] = true
		var contextual string
		switch r.SourceKind {
		case "fad":
			if !bangkokFADID.MatchString(r.SourceID) || r.SourceURL != bangkokFADURL {
				return bangkokRegistryData{}
			}
			switch r.Match {
			case "osm_id", "point_name":
				if r.OSMName == "" {
					return bangkokRegistryData{}
				}
			case "probable_id", "probable_point":
				if len(r.Claims) != 1 {
					return bangkokRegistryData{}
				}
			default:
				return bangkokRegistryData{}
			}
			contextual = "heritage_status"
		case "dol":
			if !bangkokDOLID.MatchString(r.SourceID) || r.SourceURL != "https://www.dol.go.th/building/"+r.SourceID+"/" ||
				r.Match != "condo_name" || r.OSMName == "" || len(r.Claims) != 1 {
				return bangkokRegistryData{}
			}
			contextual = "condominium_registered"
		default:
			return bangkokRegistryData{}
		}
		fields := map[string]bool{}
		for _, c := range r.Claims {
			if fields[c.Field] {
				return bangkokRegistryData{}
			}
			fields[c.Field] = true
			switch c.Field {
			case contextual:
				if r.SourceKind == "fad" && c.Precision != "heritage_register_notice" || r.SourceKind == "dol" && c.Precision != "condominium_registration_notice" {
					return bangkokRegistryData{}
				}
			case "years":
				if r.SourceKind != "fad" || c.Precision != "source_qualified_period" {
					return bangkokRegistryData{}
				}
			case "style", "architect", "original_purpose":
				if r.SourceKind != "fad" || c.Precision != "source_text" {
					return bangkokRegistryData{}
				}
			default:
				return bangkokRegistryData{}
			}
			fact := r.fact(c)
			kept := houses.MergeBuildingClaims(nil, map[string]Fact{c.Field: fact})[c.Field]
			if len(kept) != 1 || kept[0].Value != fact.Value || kept[0].Source != fact.Source || kept[0].Evidence != fact.Evidence || kept[0].Precision != fact.Precision || kept[0].CheckedAt != fact.CheckedAt || kept[0].Confidence != fact.Confidence || kept[0].Verified == nil || *kept[0].Verified {
				return bangkokRegistryData{}
			}
		}
		if !fields[contextual] {
			return bangkokRegistryData{}
		}
		d.byID[r.FeatureID] = r
	}
	return d
}

func (d bangkokRegistryData) claims(city string, pack *diskCity, f *Feature) map[string][]Fact {
	if city != "bangkok" || pack == nil || pack.manifest.City != "bangkok" ||
		pack.manifest.Snapshot != d.MapSnapshot || pack.manifest.FootprintsSHA256 != d.FootprintsSHA256 || f == nil {
		return nil
	}
	r, ok := d.byID[f.ID]
	if !ok || f.Properties.Source != "OpenStreetMap" || f.Properties.SourceURL != "https://www.openstreetmap.org/"+strings.Replace(strings.TrimPrefix(f.ID, "bangkok-osm-"), "-", "/", 1) || f.Properties.Name != r.MapName || f.Properties.Address != r.MapAddress ||
		f.Properties.SiteIdentity != nil || f.Properties.SiteScope != "" || len(f.Properties.SiteReported) > 0 ||
		freeGeometryDigest(f.Geometry) != r.GeometrySHA256 {
		return nil
	}
	// The entry, geometry, and manifest have all been pinned; only known
	// fields from this record may appear. Existing observations stay intact.
	out := map[string][]Fact{}
	for _, c := range r.Claims {
		out[c.Field] = []Fact{r.fact(c)}
	}
	return out
}

func (m *Map) bangkokRegisterClaims(city, id string) map[string][]Fact {
	if m == nil || city != "bangkok" {
		return nil
	}
	if _, ok := bangkokRegistry.byID[id]; !ok {
		return nil
	}
	pack := m.metro[city]
	if pack == nil {
		return nil
	}
	f, _ := pack.byID(id)
	return bangkokRegistry.claims(city, pack, f)
}

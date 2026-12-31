package citymap

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

const freeBuildingVersion = "free-building-overlay-v1-2026-12-31-batch3"

//go:embed free_building_overlay_v1.json
var freeBuildingBytes []byte

type freeLegacyBinding struct {
	ID      string  `json:"id"`
	Address string  `json:"address"`
	Name    string  `json:"name"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

type freeWikidataPoint struct {
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Precision float64 `json:"precision"`
	Statement string  `json:"statement_id"`
}

type freeBuildingClaim struct {
	Field     string `json:"field"`
	Value     string `json:"value"`
	Precision string `json:"precision"`
	RawValue  string `json:"raw_value"`
	Source    Source `json:"source"`
}

type freeBuildingRecord struct {
	City               string              `json:"city"`
	FeatureID          string              `json:"feature_id"`
	LookupID           string              `json:"lookup_id"`
	Scope              string              `json:"scope"`
	SourceID           string              `json:"source_id"`
	SourceURL          string              `json:"source_url"`
	SourceVersion      int                 `json:"source_version"`
	OSMName            string              `json:"osm_name"`
	OSMAddress         string              `json:"osm_address"`
	MapSnapshot        string              `json:"map_snapshot"`
	MapTransportSHA256 string              `json:"map_transport_sha256"`
	FootprintsSHA256   string              `json:"footprints_sha256"`
	GeometrySHA256     string              `json:"geometry_sha256"`
	QID                string              `json:"qid"`
	WikidataPoint      *freeWikidataPoint  `json:"wikidata_point"`
	Legacy             *freeLegacyBinding  `json:"legacy"`
	IdentityReview     string              `json:"identity_review"`
	Claims             []freeBuildingClaim `json:"claims"`
}

type freeBuildingData struct {
	Version             string               `json:"version"`
	CheckedAt           string               `json:"checked_at"`
	InputSHA256         string               `json:"input_sha256"`
	LegacyCSVGzipSHA256 string               `json:"legacy_csv_gzip_sha256"`
	Records             []freeBuildingRecord `json:"records"`
	byLookup            map[string]freeBuildingRecord
	byFeature           map[string]freeBuildingRecord
}

var freeQID = regexp.MustCompile(`^Q[1-9][0-9]*$`)
var freeOSMSourceID = regexp.MustCompile(`^(way|relation)/[1-9][0-9]*$`)
var freeLegacyID = regexp.MustCompile(`^[a-f0-9]{16}$`)
var freeSHA = regexp.MustCompile(`^[a-f0-9]{64}$`)
var freeBuildingOverlay, freeBuildingOverlayOK = loadFreeBuildingOverlay(freeBuildingBytes)

func loadFreeBuildingOverlay(raw []byte) (freeBuildingData, bool) {
	var data freeBuildingData
	bad := func() (freeBuildingData, bool) { return freeBuildingData{}, false }
	if json.Unmarshal(raw, &data) != nil || data.Version != freeBuildingVersion || data.CheckedAt != "2026-12-31" ||
		!freeSHA.MatchString(data.InputSHA256) || !freeSHA.MatchString(data.LegacyCSVGzipSHA256) ||
		len(data.Records) == 0 || len(data.Records) > 10000 {
		return bad()
	}
	data.byLookup = make(map[string]freeBuildingRecord, len(data.Records))
	data.byFeature = make(map[string]freeBuildingRecord, len(data.Records))
	for _, r := range data.Records {
		if r.City != "spb" && r.City != "msk" && r.City != "bangkok" && r.City != "samui" ||
			r.Scope != "building" || !freeOSMSourceID.MatchString(r.SourceID) || r.SourceVersion <= 0 ||
			r.FeatureID != r.City+"-osm-"+strings.Replace(r.SourceID, "/", "-", 1) ||
			r.SourceURL != "https://www.openstreetmap.org/"+r.SourceID || r.IdentityReview == "" || r.MapSnapshot == "" ||
			!freeSHA.MatchString(r.MapTransportSHA256) || !freeSHA.MatchString(r.FootprintsSHA256) ||
			!freeSHA.MatchString(r.GeometrySHA256) || len(r.Claims) == 0 || len(r.Claims) > 4 {
			return bad()
		}
		if r.City == "spb" {
			if r.Legacy == nil || r.Legacy.ID != r.LookupID || !freeLegacyID.MatchString(r.LookupID) ||
				r.Legacy.Address == "" || r.Legacy.Name == "" || r.OSMAddress == "" || r.OSMName == "" ||
				r.Legacy.Lat < -90 || r.Legacy.Lat > 90 || r.Legacy.Lon < -180 || r.Legacy.Lon > 180 {
				return bad()
			}
		} else if r.Legacy != nil || r.LookupID != r.FeatureID {
			return bad()
		}
		if r.QID != "" {
			p := r.WikidataPoint
			if !freeQID.MatchString(r.QID) || p == nil || p.Statement == "" || p.Precision <= 0 || p.Precision > .00005 ||
				p.Lat < -90 || p.Lat > 90 || p.Lon < -180 || p.Lon > 180 {
				return bad()
			}
		} else if r.WikidataPoint != nil || r.OSMAddress == "" {
			return bad()
		}
		lookupKey, featureKey := r.City+"/"+r.LookupID, r.City+"/"+r.FeatureID
		if _, duplicate := data.byLookup[lookupKey]; duplicate {
			return bad()
		}
		if _, duplicate := data.byFeature[featureKey]; duplicate {
			return bad()
		}
		observations := map[string]bool{}
		licensedAnchor := false
		reviewedPublicAnchor := true
		for _, c := range r.Claims {
			key := c.Field + "\x00" + c.Source.URL + "\x00" + c.Source.SourceID
			if observations[key] || c.Value == "" || c.RawValue == "" || c.Precision == "" ||
				c.Source.Match != "mapped physical building" || c.Source.Snapshot != data.CheckedAt || c.Source.SourceID == "" {
				return bad()
			}
			observations[key] = true
			if !reviewedMoscowPublicAllowed(r, c) {
				reviewedPublicAnchor = false
			}
			switch c.Source.License {
			case "CC0-1.0":
				licensedAnchor = true
				var property string
				switch c.Field {
				case "style":
					property = "P149"
				case "architect":
					property = "P84"
				case "purpose":
					property = "P366"
				default:
					// Wikidata inception is not evidence for a physical building year.
					return bad()
				}
				if r.QID == "" || !freeQID.MatchString(c.RawValue) || c.Source.Title != "Wikidata" ||
					c.Source.URL != "https://www.wikidata.org/wiki/"+r.QID ||
					c.Source.LicenseURL != "https://creativecommons.org/publicdomain/zero/1.0/" ||
					!strings.HasPrefix(c.Source.SourceID, r.QID+"/rev-") ||
					!strings.Contains(c.Source.SourceID, "/"+property+"/") {
					return bad()
				}
			case "ODbL-1.0":
				licensedAnchor = true
				if c.Field != "years" || r.QID != "" || c.Source.Title != "OpenStreetMap" || c.Source.URL != r.SourceURL ||
					c.Source.LicenseURL != "https://opendatacommons.org/licenses/odbl/1-0/" ||
					!strings.HasPrefix(c.Source.SourceID, r.SourceID+"/rev-") || !strings.HasSuffix(c.Source.SourceID, "/start_date") ||
					c.Precision != "source_building_start_year" && c.Precision != "source_building_start_period" {
					return bad()
				}
			case "":
				// These individually reviewed atomic public facts carry
				// no asserted dataset licence and cannot expand by adding
				// arbitrary URLs or copying source text into the manifest.
				if !reviewedFreeContextAllowed(r, c) && !reviewedMoscowPublicAllowed(r, c) {
					return bad()
				}
			default:
				return bad()
			}
			// Reuse canonical sanitizer; do not accept silently truncated evidence.
			claims := houses.MergeBuildingClaims(nil, map[string]Fact{c.Field: c.fact(data.CheckedAt)})
			if len(claims[c.Field]) != 1 || claims[c.Field][0].Source != c.Source {
				return bad()
			}
		}
		if !licensedAnchor && !reviewedPublicAnchor {
			return bad()
		}
		data.byLookup[lookupKey] = r
		data.byFeature[featureKey] = r
	}
	return data, true
}

func (c freeBuildingClaim) fact(checked string) Fact {
	verified := false
	evidence := "open_dataset_exact_building"
	if c.Source.License == "" {
		evidence = "reviewed_public_facts"
	}
	return Fact{Value: c.Value, Source: c.Source, CheckedAt: checked, Confidence: "source_reported",
		Verified: &verified, Evidence: evidence, Precision: c.Precision}
}

// Exact public factual citations, not a licence for these sites. Distinct
// source labels/periods are kept as separate observations; BuildBuildingFacts
// reports disagreements without silently making the Wikidata label primary.
func reviewedFreeContextAllowed(r freeBuildingRecord, c freeBuildingClaim) bool {
	if c.Source.License != "" || c.Source.LicenseURL != "" || c.RawValue != c.Value {
		return false
	}
	switch c.Source.SourceID {
	case "faberge-palace-history/rebuild-1844":
		return r.FeatureID == "spb-osm-relation-1484228" && c.Field == "style" &&
			c.Value == "Неоренессанс (перестройка 1844 года)" && c.Precision == "source_reconstruction_style" &&
			c.Source.Title == "Музей Фаберже" && c.Source.URL == "https://fabergemuseum.ru/o-muzee/shuvalovskiy-dvorets/istoriya-dvortca"
	case "faberge-palace-history/current-museum":
		return r.FeatureID == "spb-osm-relation-1484228" && c.Field == "purpose" &&
			c.Value == "Музей Фаберже" && c.Precision == "source_current_building_use" &&
			c.Source.Title == "Музей Фаберже" && c.Source.URL == "https://fabergemuseum.ru/o-muzee/shuvalovskiy-dvorets/istoriya-dvortca"
	case "nagatinskiy-zaton-2024-12-05-15-01/page-2-row-6":
		return r.FeatureID == "msk-osm-way-30858316" && c.Field == "years" &&
			c.Value == "1966" && c.Precision == "source_building_year" &&
			c.Source.Title == "Совет депутатов Нагатинского Затона" && c.Source.URL == "https://www.amom-mmv.ru/assets/files/resolutions/%D0%AE%D0%90%D0%9E/%D0%9D%D0%B0%D0%B3%D0%B0%D1%82%D0%B8%D0%BD%D1%81%D0%BA%D0%B8%D0%B9%20%D0%97%D0%B0%D1%82%D0%BE%D0%BD/municzipalnyij-okrug-nagatinskij-zaton-reshenie-soveta-deputatov-ot-05.12.2024-%E2%84%96-15-01.pdf#page=2"
	case "minkultury-1145-2024-06-14/row-25":
		return r.FeatureID == "msk-osm-way-128945764" && c.Field == "years" &&
			c.Value == "1680-е – начало XVIII в." && c.Precision == "source_register_creation_change_period" &&
			c.Source.Title == "Минкультуры России: приказ №1145" && c.Source.URL == "https://pravo.ppt.ru/prikaz/minkultury/n-1145-298894"
	case "assumption-cathedral/architecture-facade":
		return r.FeatureID == "bangkok-osm-way-32005418" && c.Field == "style" &&
			c.Value == "Смешанный стиль; романский фасад" && c.Precision == "source_exterior_mixed_style" &&
			c.Source.Title == "Assumption Cathedral" && c.Source.URL == "https://www.assumption-cathedral.com/2012/05/30/%E0%B8%AA%E0%B8%96%E0%B8%B2%E0%B8%9B%E0%B8%B1%E0%B8%95%E0%B8%A2%E0%B8%81%E0%B8%A3%E0%B8%A3%E0%B8%A1/"
	case "assumption-cathedral/history-current-1909-1918":
		return r.FeatureID == "bangkok-osm-way-32005418" && c.Field == "years" &&
			c.Value == "1909–1918" && c.Precision == "source_construction_period_current_building" &&
			c.Source.Title == "Assumption Cathedral" && c.Source.URL == "https://www.assumption-cathedral.com/2012/05/23/%E0%B8%9B%E0%B8%A3%E0%B8%B0%E0%B8%A7%E0%B8%B1%E0%B8%95%E0%B8%B4%E0%B8%AD%E0%B8%B2%E0%B8%AA%E0%B8%99%E0%B8%A7%E0%B8%B4%E0%B8%AB%E0%B8%B2%E0%B8%A3%E0%B8%AD%E0%B8%B1%E0%B8%AA%E0%B8%AA%E0%B8%B1%E0%B8%A1/"
	case "assumption-cathedral/architecture-purpose":
		return r.FeatureID == "bangkok-osm-way-32005418" && c.Field == "purpose" &&
			c.Value == "Католический кафедральный собор" && c.Precision == "source_current_building_use" &&
			c.Source.Title == "Assumption Cathedral" && c.Source.URL == "https://www.assumption-cathedral.com/2012/05/30/%E0%B8%AA%E0%B8%96%E0%B8%B2%E0%B8%9B%E0%B8%B1%E0%B8%95%E0%B8%A2%E0%B8%81%E0%B8%A3%E0%B8%A3%E0%B8%A1/"
	}
	return false
}

// A narrowly reviewed public factual record can use the exact, versioned
// ODbL geometry/address as identity anchor even without an open-licensed
// historical fact. Only these individually approved atomic observations are
// allowed; no generalized public-site ingestion and no asserted page licence.
func reviewedMoscowPublicAllowed(r freeBuildingRecord, c freeBuildingClaim) bool {
	if r.City != "msk" || r.Scope != "building" || !strings.HasPrefix(r.SourceID, "way/") || r.Legacy != nil || r.QID != "" || c.Source.License != "" || c.Source.LicenseURL != "" || c.RawValue != c.Value {
		return false
	}
	switch c.Source.SourceID {
	case "reviewed-msk/zarechye-office/55ea548f104571702921c76dbbe951acbcce2d91240005133015b01e2f055435/purpose":
		return r.FeatureID == "msk-osm-way-218601510" && r.OSMAddress == "Старый Толмачёвский переулок, 5" && c.Field == "purpose" &&
			c.Value == "Офисное здание" && c.Precision == "source_current_building_use" && c.Source.Title == "Fortex: БЦ Заречье" &&
			c.Source.URL == "https://fortexgroup.ru/bc/zareche/"
	case "reviewed-msk/degtyarny-expertise/8c8309d5cdf897e0d14028bfbe66b378e4628937c647c27d9c228ccee381ca5a/architect":
		return r.FeatureID == "msk-osm-way-31251336" && r.OSMAddress == "Дегтярный переулок, 6 с1" && c.Field == "architect" &&
			c.Value == "О. Г. Пиотрович" && c.Precision == "source_architect_label" && c.Source.Title == "Мосгорнаследие: ГИКЭ 16.09.2021, стр. 9" &&
			c.Source.URL == "https://www.mos.ru/upload/documents/files/2155/AktGIKEECPMeriprsohraneniuDegtyarnii_160921.pdf"
	case "reviewed-msk/degtyarny-expertise/8c8309d5cdf897e0d14028bfbe66b378e4628937c647c27d9c228ccee381ca5a/original_purpose":
		return r.FeatureID == "msk-osm-way-31251336" && r.OSMAddress == "Дегтярный переулок, 6 с1" && c.Field == "original_purpose" &&
			c.Value == "Доходный жилой дом" && c.Precision == "source_original_building_use" && c.Source.Title == "Мосгорнаследие: ГИКЭ 16.09.2021, стр. 9" &&
			c.Source.URL == "https://www.mos.ru/upload/documents/files/2155/AktGIKEECPMeriprsohraneniuDegtyarnii_160921.pdf"
	case "reviewed-msk/pokrovka-venue/56062c4f1652243e957891b7bdfca923ca40ddaf3de6b33e8fd59b4de2fd3c85/purpose":
		return r.FeatureID == "msk-osm-way-28226980" && r.OSMAddress == "улица Покровка, 47" && c.Field == "purpose" &&
			c.Value == "Деловое и конференционное пространство" && c.Precision == "source_current_building_use" && c.Source.Title == "Цифровое деловое пространство" &&
			c.Source.URL == "https://event.cdp.moscow/"
	case "reviewed-msk/pokrovka-cinema/713176d00f0a4163e645455eaf72b82255cab163ef60070268422623d56f6769/original_purpose":
		return r.FeatureID == "msk-osm-way-28226980" && r.OSMAddress == "улица Покровка, 47" && c.Field == "original_purpose" &&
			c.Value == "Кинотеатр «Новороссийск»" && c.Precision == "source_original_building_use" && c.Source.Title == "Московское наследие, стр. 80" &&
			c.Source.URL == "https://www.mos.ru/upload/documents/files/2224/4%2815%29_web.pdf"
	case "reviewed-msk/kazansky-repair/229c4371b49f16ec6c90014353084b86cdbda293b73d4fba1a39f0b44df5d274/purpose":
		return r.FeatureID == "msk-osm-way-39690142" && r.OSMAddress == "Казанский переулок, 8" && c.Field == "purpose" &&
			c.Value == "Многоквартирный жилой дом" && c.Precision == "source_current_building_use" && c.Source.Title == "Департамент капремонта Москвы, стр. 143" &&
			c.Source.URL == "https://www.mos.ru/upload/documents/files/4113/13_KP_2021-2023_1.pdf"
	case "reviewed-msk/ivanovsky-expertise/780661a695a37ca34ee00013ab751740bdbf2dbbb1b97f9707c468fa9b50f8c8/original_purpose":
		return r.FeatureID == "msk-osm-way-474477687" && r.OSMAddress == "Малый Ивановский переулок, 2/4с3" && c.Field == "original_purpose" &&
			c.Value == "Дом причта со служебными постройками" && c.Precision == "source_original_building_use" && c.Source.Title == "Мосгорнаследие: Ивановский монастырь, стр. 19" &&
			c.Source.URL == "https://www.mos.ru/upload/documents/files/8402/AktIvanovskiimonastir211021.pdf"
	}
	return false
}

// Preserve only source metadata needed by reviewed local records, without
// changing public GeoJSON or requiring a feed-wide tag schema. A malformed
// extra value leaves this one binding unavailable rather than breaking map.
type freeInputFeature struct {
	Feature
	Properties struct {
		Properties
		SourceID      json.RawMessage `json:"source_id"`
		SourceVersion json.RawMessage `json:"source_version"`
		Tags          json.RawMessage `json:"tags"`
	} `json:"properties"`
}

type freeSourceBinding struct {
	ID      string
	Version int
	QID     string
}

func (raw freeInputFeature) freeSource() (freeSourceBinding, bool) {
	var b freeSourceBinding
	var tags struct {
		QID string `json:"wikidata"`
	}
	if json.Unmarshal(raw.Properties.SourceID, &b.ID) != nil ||
		json.Unmarshal(raw.Properties.SourceVersion, &b.Version) != nil ||
		json.Unmarshal(raw.Properties.Tags, &tags) != nil {
		return b, false
	}
	b.QID = tags.QID
	return b, true
}

func freeOriginalGeometry(idx *cityIndex, f *Feature) (Geometry, bool) {
	if f == nil {
		return Geometry{}, false
	}
	g := f.Geometry
	if f.bytes > 0 {
		if idx == nil || idx.geometry == nil {
			return Geometry{}, false
		}
		g.Coordinates = make(json.RawMessage, f.bytes)
		if _, err := idx.geometry.ReadAt(g.Coordinates, f.offset); err != nil {
			return Geometry{}, false
		}
	}
	return g, (g.Type == "Polygon" || g.Type == "MultiPolygon") && len(g.Coordinates) != 0
}

func freeGeometryDigest(g Geometry) string {
	b, err := json.Marshal(g)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (r freeBuildingRecord) matchFeature(f *Feature, g Geometry) bool {
	if f == nil || f.ID != r.FeatureID || f.Properties.Source != "OpenStreetMap" ||
		f.Properties.SourceURL != r.SourceURL || f.Properties.Name != r.OSMName ||
		f.Properties.Address != r.OSMAddress || f.Properties.SiteIdentity != nil ||
		f.Properties.SiteScope != "" || len(f.Properties.SiteReported) != 0 ||
		freeGeometryDigest(g) != r.GeometrySHA256 {
		return false
	}
	if p := r.WikidataPoint; p != nil {
		// Match the full coordinate precision interval, not a nearest/edge
		// label. Use the restored geometry even when runtime spools it.
		probe := *f
		probe.Geometry = g
		for _, dx := range []float64{-p.Precision, 0, p.Precision} {
			for _, dy := range []float64{-p.Precision, 0, p.Precision} {
				if !probe.includes(p.Lon+dx, p.Lat+dy) {
					return false
				}
			}
		}
	}
	return true
}

func freeLegacyField(h *houses.House, field string) bool {
	if h == nil {
		return false
	}
	var v *string
	switch field {
	case "style":
		v = h.Style
	case "architect":
		v = h.Architect
	case "years":
		v = h.Years
	case "purpose":
		return h.Purpose != nil && h.Purpose.Now != ""
	}
	return v != nil && strings.TrimSpace(*v) != ""
}

// FreeBuildingClaims is a pure read projection. It makes no network request,
// writes no journal/cache, never changes identity/search aliases/eligibility,
// and returns fresh source-reported observations only if the exact frozen
// source, building and (for SPb) legacy physical row still match.
func (m *Map) FreeBuildingClaims(city, id string) map[string][]Fact {
	if !freeBuildingOverlayOK || m == nil {
		return nil
	}
	city = CityID(city)
	r, ok := freeBuildingOverlay.byLookup[city+"/"+id]
	if !ok {
		return nil
	}
	var f *Feature
	var idx *cityIndex
	var legacy *houses.House
	if city == "spb" {
		idx = m.indexes[city]
		if idx == nil || idx.freeTransportSHA256 != r.MapTransportSHA256 ||
			houses.LegacyDatasetSHA256() != freeBuildingOverlay.LegacyCSVGzipSHA256 {
			return nil
		}
		b, matched := idx.freeBindings[r.FeatureID]
		if !matched || b.ID != r.SourceID || b.Version != r.SourceVersion || b.QID != r.QID {
			return nil
		}
		f = idx.features[r.FeatureID]
		if f == nil {
			return nil
		}
		legacy = f.house
		if legacy == nil {
			if point := idx.features["spb-legacy-"+id]; point != nil && point.Geometry.Type == "Point" {
				legacy = point.house
			}
		}
		if legacy == nil || legacy.ID() != id || legacy.Name != r.Legacy.Name || legacy.Address != r.Legacy.Address ||
			legacy.Lat == nil || legacy.Lon == nil || *legacy.Lat != r.Legacy.Lat || *legacy.Lon != r.Legacy.Lon {
			return nil
		}
	} else if city == "msk" || city == "bangkok" {
		d := m.metro[city]
		if d == nil || d.manifest.City != city || d.manifest.Snapshot != r.MapSnapshot ||
			d.manifest.FootprintsSHA256 != r.FootprintsSHA256 {
			return nil
		}
		f, _ = d.byID(r.FeatureID)
	} else {
		// No accepted building-level Samui candidate in v1.
		return nil
	}
	g, ok := freeOriginalGeometry(idx, f)
	if !ok || !r.matchFeature(f, g) {
		return nil
	}
	if legacy != nil {
		probe := *f
		probe.Geometry = g
		if !probe.includes(*legacy.Lon, *legacy.Lat) {
			return nil
		}
	}
	out := map[string][]Fact{}
	for _, c := range r.Claims {
		if freeLegacyField(legacy, c.Field) || f.Properties.Reported[c.Field].Value != "" {
			continue
		}
		out[c.Field] = append(out[c.Field], c.fact(freeBuildingOverlay.CheckedAt))
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

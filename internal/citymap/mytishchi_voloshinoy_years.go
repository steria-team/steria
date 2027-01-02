package citymap

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

// The explicitly reviewed street pilot is a read-only overlay on the separate
// Mytishchi map extension. It never changes the main Moscow pack, existing
// paid records, search eligibility/queries, provider budgets, or raw OSM data.
const voloshinoyPrefix = "Мытищи, улица Веры Волошиной, "
const voloshinoySnapshot = "2027-01-01T00:04:00Z"
const voloshinoyFootprintsSHA = "b7b135b5e635c1f4726d4d58ef6695885a70cd3e10c46b05def889d46869ed60"
const voloshinoyRegisterSHA = "359d51286310897dd2c57265d369e636d17e9cdb8ed2335d191bcd5e082420e4"
const voloshinoyRegisterDate = "2026-09-17"
const voloshinoyCheckedAt = "2027-01-02"
const voloshinoyRegisterURL = "https://tochno.st/datasets/gisgkh"
const voloshinoyUniv24 = "https://eduprosvet.ru/sveden/files/vir/Pasport_dostupnosti_dlya_invalidov_obyekta_%28141014%2C_Moskovskaya_oblasty%2C_g._Mytischi%2C_ul._Very_Voloshinoi%2C_d._24%29.pdf"
const voloshinoyUniv31 = "https://eduprosvet.ru/sveden/files/aza/g._Mytischi%2C_ul._Very_Voloshinoi%2C_31.pdf"
const voloshinoyPrawdom = "https://prawdom.ru/dom.php?hm=very-voloshinoj-234600046_"
const voloshinoyInspection = "https://pro-alpinizm.ru/vypolnennye-raboty/tehnicheskoe-obsledovanie-fasada-doma-moskovskaya-oblast-gorod-mytishchi/"

//go:embed mytishchi_voloshinoy_years_v1.json
var voloshinoyYearBytes []byte

type voloshinoyYearClaim struct {
	Field             string  `json:"field"`
	Year              string  `json:"year"`
	Kind              string  `json:"kind"`
	URL               string  `json:"url"`
	SourceID          string  `json:"source_id"`
	Lat               float64 `json:"lat,omitempty"`
	Lon               float64 `json:"lon,omitempty"`
	CommissioningYear string  `json:"commissioning_year,omitempty"`
}

type voloshinoyYearRecord struct {
	FeatureID      string                `json:"feature_id"`
	GeometrySHA256 string                `json:"geometry_sha256"`
	Name           string                `json:"name"`
	Address        string                `json:"address"`
	Claims         []voloshinoyYearClaim `json:"claims"`
}

type voloshinoyYearData struct {
	Version               int                    `json:"version"`
	CheckedAt             string                 `json:"checked_at"`
	MapSnapshot           string                 `json:"map_snapshot"`
	FootprintsSHA256      string                 `json:"footprints_sha256"`
	RegistryArchiveSHA256 string                 `json:"registry_archive_sha256"`
	RegistrySnapshot      string                 `json:"registry_snapshot"`
	Records               []voloshinoyYearRecord `json:"records"`
	byID                  map[string]voloshinoyYearRecord
}

var voloshinoyID = regexp.MustCompile(`^msk-osm-way-[1-9][0-9]*$`)
var voloshinoyUUID = regexp.MustCompile(`^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
var voloshinoyYears = loadVoloshinoyYears(voloshinoyYearBytes)

func voloshinoyValidYear(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && len(s) == 4 && strconv.Itoa(n) == s && n >= 1500 && n <= 2027 && n != 1917
}

func (c voloshinoyYearClaim) fact() Fact {
	no := false
	src := Source{URL: c.URL, SourceID: c.SourceID}
	precision := "source_building_year"
	switch c.Kind {
	case "register", "register_near":
		src.Title = "Минстрой, ГИС ЖКХ; обработка «Если быть точным»"
		// Never create a second construction year from the commissioning
		// field. Show the distinct date in this exact citation's description.
		if c.CommissioningYear != c.Year {
			src.Title += " (ввод в эксплуатацию " + c.CommissioningYear + ")"
		}
		src.License = "CC BY 4.0"
		src.LicenseURL = "https://creativecommons.org/licenses/by/4.0/"
		src.Snapshot = voloshinoyRegisterDate
		src.Match = "exact_address_geometry"
		if c.Kind == "register_near" {
			src.Match = "mytishchi_register_near"
		}
	case "technical_inspection":
		src.Title = "Промальпинизм: техническое обследование фасада"
		src.Match = "exact_address"
	case "university":
		src.Title = "Государственный университет просвещения: паспорт доступности, с. 2"
		src.Match = "exact_address"
	case "university_candidate":
		src.Title = "Государственный университет просвещения: паспорт доступности, с. 2"
		src.Match = "mytishchi_review_probable_building"
	case "directory_candidate":
		src.Title = "Правдом: паспорт здания (волонтёрский справочник)"
		src.Match = "mytishchi_review_literal"
	case "directory_levels_candidate":
		src.Title = "Правдом: паспорт здания (этажность расходится)"
		src.Match = "mytishchi_review_floor_mismatch"
	case "commercial_conflict":
		src.Match = "mytishchi_review_conflict"
		switch c.URL {
		case "https://fortexgroup.ru/bc/razumihin/":
			src.Title = "Fortex Group: БЦ Разумихин"
		case "https://ipg-estate.ru/msk/ofisnaia-nedvizhimost/biznes-centr-razumihin":
			src.Title = "IPG.Estate: БЦ Разумихин"
		case "https://sodruzhestvo.pvt.ru/":
			src.Title = "БЦ Содружество: сайт аренды"
		case "https://mytishchi.cian.ru/biznes-centr-sodruzhestvo-mytishci-237870/":
			src.Title = "ЦИАН: БЦ Содружество"
		}
	}
	if c.Field == "year_candidate" {
		precision = "source_year_candidate"
	}
	return Fact{
		Value: c.Year, Source: src, Confidence: "source_reported", Verified: &no,
		CheckedAt: voloshinoyCheckedAt, Evidence: "mytishchi_reviewed_year", Precision: precision,
	}
}

// Match semantics and citation routes are a finite allowlist of the reviewed
// claims, not an import mechanism for arbitrary pages/addresses. In particular
// candidate and conflict records may never fill the main construction year.
func (c voloshinoyYearClaim) valid(r voloshinoyYearRecord) bool {
	if !voloshinoyValidYear(c.Year) {
		return false
	}
	number := strings.TrimPrefix(r.Address, voloshinoyPrefix)
	physicalYear := c.Field == "years"
	candidate := c.Field == "year_candidate"
	if c.Kind == "register" || c.Kind == "register_near" {
		return physicalYear && c.URL == voloshinoyRegisterURL && voloshinoyUUID.MatchString(c.SourceID) &&
			voloshinoyValidYear(c.CommissioningYear) && c.Lat > 55.89 && c.Lat < 55.90 && c.Lon > 37.70 && c.Lon < 37.73 &&
			(c.Kind != "register_near" || r.FeatureID == "msk-osm-way-91386615" && number == "19А" && c.Year == "1967")
	}
	if c.Lat != 0 || c.Lon != 0 || c.CommissioningYear != "" || !strings.HasPrefix(c.SourceID, "voloshinoy-2027-01-02/"+number+"/") {
		return false
	}
	switch c.Kind {
	case "technical_inspection":
		return physicalYear && c.URL == voloshinoyInspection && c.Year == "2007" && (number == "46" || number == "48")
	case "university":
		return physicalYear && r.FeatureID == "msk-osm-way-41749478" && number == "24" && c.URL == voloshinoyUniv24 && c.Year == "1988"
	case "university_candidate":
		return candidate && r.FeatureID == "msk-osm-way-51818271" && number == "31" && c.URL == voloshinoyUniv31 && c.Year == "1975"
	case "directory_candidate":
		return candidate && r.FeatureID == "msk-osm-way-52073287" && number == "14" && c.URL == voloshinoyPrawdom+"14" && c.Year == "1932"
	case "directory_levels_candidate":
		return candidate && r.FeatureID == "msk-osm-way-92220073" && number == "68" && c.URL == voloshinoyPrawdom+"68" && c.Year == "1997"
	case "commercial_conflict":
		return candidate && (r.FeatureID == "msk-osm-way-371905930" && number == "12" &&
			(c.URL == "https://fortexgroup.ru/bc/razumihin/" && c.Year == "2014" || c.URL == "https://ipg-estate.ru/msk/ofisnaia-nedvizhimost/biznes-centr-razumihin" && c.Year == "2015") ||
			r.FeatureID == "msk-osm-way-37517097" && number == "19" &&
				(c.URL == "https://sodruzhestvo.pvt.ru/" && c.Year == "1963" || c.URL == "https://mytishchi.cian.ru/biznes-centr-sodruzhestvo-mytishci-237870/" && c.Year == "1962"))
	}
	return false
}

func loadVoloshinoyYears(raw []byte) voloshinoyYearData {
	var d voloshinoyYearData
	if json.Unmarshal(raw, &d) != nil || d.Version != 1 || d.CheckedAt != voloshinoyCheckedAt ||
		d.MapSnapshot != voloshinoySnapshot || d.FootprintsSHA256 != voloshinoyFootprintsSHA ||
		d.RegistryArchiveSHA256 != voloshinoyRegisterSHA || d.RegistrySnapshot != voloshinoyRegisterDate ||
		len(d.Records) != 22 {
		return voloshinoyYearData{}
	}
	d.byID = make(map[string]voloshinoyYearRecord, len(d.Records))
	seen := map[string]bool{}
	var years, candidates int
	for _, r := range d.Records {
		if !voloshinoyID.MatchString(r.FeatureID) || !freeSHA.MatchString(r.GeometrySHA256) ||
			!strings.HasPrefix(r.Address, voloshinoyPrefix) || len(r.Claims) == 0 || len(r.Claims) > 2 {
			return voloshinoyYearData{}
		}
		if _, exists := d.byID[r.FeatureID]; exists {
			return voloshinoyYearData{}
		}
		for _, c := range r.Claims {
			key := c.Kind + "/" + c.SourceID
			if seen[key] || !c.valid(r) || c.Field != r.Claims[0].Field {
				return voloshinoyYearData{}
			}
			seen[key] = true
			f := c.fact()
			v := houses.MergeBuildingClaims(nil, map[string]Fact{c.Field: f})[c.Field]
			if len(v) != 1 || v[0].Source != f.Source || v[0].Confidence != f.Confidence || v[0].Value != f.Value ||
				v[0].Evidence != f.Evidence || v[0].Precision != f.Precision || v[0].CheckedAt != f.CheckedAt || v[0].Verified == nil || *v[0].Verified {
				return voloshinoyYearData{}
			}
		}
		if r.Claims[0].Field == "years" {
			years++
		} else {
			candidates++
		}
		d.byID[r.FeatureID] = r
	}
	if years != 17 || candidates != 5 {
		return voloshinoyYearData{}
	}
	return d
}

func (d voloshinoyYearData) claims(city string, base *diskCity, f *Feature) map[string][]Fact {
	if city != "msk" || base == nil || base.mytishchi == nil || !base.mytishchi.isMytishchi ||
		base.mytishchi.manifest.Snapshot != d.MapSnapshot || base.mytishchi.manifest.FootprintsSHA256 != d.FootprintsSHA256 ||
		f == nil || f.Properties.DistrictID != MytishchiLocality || f.metroSnapshot != d.MapSnapshot {
		return nil
	}
	r, ok := d.byID[f.ID]
	if !ok || f.Properties.Source != "OpenStreetMap" || f.Properties.SourceURL != "https://www.openstreetmap.org/way/"+strings.TrimPrefix(f.ID, "msk-osm-way-") ||
		f.Properties.Address != r.Address || f.Properties.Name != r.Name || f.Properties.SiteScope != "" || f.Properties.SiteIdentity != nil ||
		len(f.Properties.SiteReported) > 0 || freeGeometryDigest(f.Geometry) != r.GeometrySHA256 {
		return nil
	}
	out := map[string][]Fact{}
	for _, c := range r.Claims {
		// The near-boundary #19A observation is only a corroborating
		// candidate, never a primary new year. Its exact immutable contour and
		// record passed the independent 1.9m proximity review.
		if c.Kind == "register" && !f.includes(c.Lon, c.Lat) ||
			c.Kind == "register_near" && f.Properties.Reported["years"].Value != c.Year {
			return nil
		}
		out[c.Field] = append(out[c.Field], c.fact())
	}
	return out
}

func (m *Map) voloshinoyYearClaims(city, id string) map[string][]Fact {
	if m == nil || city != "msk" {
		return nil
	}
	if _, ok := voloshinoyYears.byID[id]; !ok {
		return nil
	}
	pack := m.metro[city]
	if pack == nil || pack.mytishchi == nil {
		return nil
	}
	f, _ := pack.mytishchi.byIDLocal(id)
	return voloshinoyYears.claims(city, pack, f)
}

// Apply after existing immutable and durable claims. Previously collected
// primary values (including a prior conflict) stay intact. Add agreeing
// citations only to an already-filled year; a missing year may use the exact
// reviewed source. Candidate rows remain independent and never fill years.
func mergeVoloshinoyYearClaims(base map[string]houses.BuildingFact, extra map[string][]Fact) map[string]houses.BuildingFact {
	for _, field := range []string{"years", "year_candidate"} {
		newClaims := extra[field]
		if len(newClaims) == 0 {
			continue
		}
		current := base[field]
		if current.Conflict {
			continue
		}
		if current.Value != "" {
			var agreeing []Fact
			for _, c := range newClaims {
				if c.Value == current.Value {
					agreeing = append(agreeing, c)
				}
			}
			if len(agreeing) != 0 {
				current.Sources = houses.MergeBuildingClaims(map[string][]Fact{field: append(append([]Fact(nil), current.Sources...), agreeing...)})[field]
				base[field] = current
			}
			continue
		}
		if base == nil {
			base = map[string]houses.BuildingFact{}
		}
		base[field] = houses.BuildBuildingFacts(map[string][]Fact{field: newClaims})[field]
	}
	return base
}

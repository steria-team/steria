package citymap

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

// Frozen, owner-approved citywide GIS ЖКХ wave, independent from the street
// pilot. Admission is exact to the immutable Mytishchi physical contour;
// a candidate is never a main year, a search target or a verified fact.
//
//go:embed mytishchi_city_years_v1.json.gz
var mytishchiCityYearGzip []byte

var mytishchiCityYearBytes = readCityYearGzip(mytishchiCityYearGzip)

type cityYearRecord struct {
	FeatureID          string  `json:"feature_id"`
	GeometrySHA        string  `json:"geometry_sha256"`
	Name               string  `json:"name"`
	Address            string  `json:"address"`
	SourceURL          string  `json:"source_url"`
	OSMType            string  `json:"osm_type"`
	OSMStartDate       string  `json:"osm_start_date"`
	BaselineYear       string  `json:"baseline_year"`
	Kind               string  `json:"kind"`
	Match              string  `json:"match"`
	GUID               string  `json:"gisgkh_guid"`
	RegistryAddress    string  `json:"registry_address"`
	CityOKTMO          string  `json:"city_oktmo"`
	QCGeo              string  `json:"qc_geo"`
	Lifecycle          string  `json:"lifecycle"`
	ConstructionYear   string  `json:"construction_year"`
	CommissioningYear  string  `json:"commissioning_year"`
	ReconstructionYear string  `json:"reconstruction_year"`
	Lat                float64 `json:"lat"`
	Lon                float64 `json:"lon"`
	Distance           float64 `json:"distance_m"`
}

type cityYearData struct {
	Version             int              `json:"version"`
	MapSnapshot         string           `json:"map_snapshot"`
	FootprintsSHA       string           `json:"footprints_sha256"`
	ArchiveSHA          string           `json:"registry_archive_sha256"`
	ParquetSHA          string           `json:"registry_parquet_sha256"`
	RegistrySnapshot    string           `json:"registry_snapshot"`
	RegistryPublished   string           `json:"registry_published"`
	CheckedAt           string           `json:"checked_at"`
	AuditSHA            string           `json:"audit_sha256"`
	AcceptedAuditTotal  int              `json:"accepted_audit_total"`
	ExcludedPilot       int              `json:"excluded_pilot"`
	ExcludedInvalidYear int              `json:"excluded_invalid_year"`
	ManualExcluded      int              `json:"manual_review_excluded"`
	Records             []cityYearRecord `json:"records"`
	byID                map[string]cityYearRecord
}

var mytishchiCityID = regexp.MustCompile(`^msk-osm-(way|relation)-[1-9][0-9]*$`)
var cityYears = loadCityYears(mytishchiCityYearBytes)

func (r cityYearRecord) valid() bool {
	if !mytishchiCityID.MatchString(r.FeatureID) || !freeSHA.MatchString(r.GeometrySHA) ||
		!voloshinoyUUID.MatchString(r.GUID) || r.SourceURL != "https://www.openstreetmap.org/"+strings.Replace(strings.TrimPrefix(r.FeatureID, "msk-osm-"), "-", "/", 1) ||
		strings.HasPrefix(r.Address, voloshinoyPrefix) || r.CityOKTMO != "46746000001" ||
		!strings.HasPrefix(r.RegistryAddress, "обл Московская, г Мытищи, ") ||
		r.QCGeo != "Точные координаты" || r.Lifecycle != "Эксплуатация" ||
		!voloshinoyValidYear(r.ConstructionYear) || r.ConstructionYear > "2026" ||
		(r.CommissioningYear != "" && (!voloshinoyValidYear(r.CommissioningYear) || r.CommissioningYear > "2026")) ||
		r.Lat < 55.878 || r.Lat > 55.986 || r.Lon < 37.665 || r.Lon > 37.814 ||
		(r.OSMType != "apartments" && r.OSMType != "residential" && r.OSMType != "yes") {
		return false
	}
	switch r.Match {
	case "interior":
		if r.Distance != 0 || !strings.HasPrefix(r.Address, "Мытищи, ") {
			return false
		}
	case "near":
		if !(r.Distance >= 0 && r.Distance <= 8) || !strings.HasPrefix(r.Address, "Мытищи, ") {
			return false
		}
	case "unaddressed":
		if r.Address != "" || r.Distance != 0 || r.OSMType == "yes" {
			return false
		}
	default:
		return false
	}
	switch r.Kind {
	case "new":
		return r.BaselineYear == "" && r.Match == "interior"
	case "candidate":
		return r.BaselineYear == "" && r.Match != "interior"
	case "corroboration":
		return r.BaselineYear == r.ConstructionYear && r.OSMStartDate == r.BaselineYear
	case "conflict":
		return voloshinoyValidYear(r.BaselineYear) && r.OSMStartDate == r.BaselineYear && r.BaselineYear != r.ConstructionYear
	}
	return false
}

func readCityYearGzip(raw []byte) []byte {
	stream, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	defer stream.Close()
	out, err := io.ReadAll(io.LimitReader(stream, 2<<20))
	sum := sha256.Sum256(out)
	if err != nil || len(out) >= 2<<20 || hex.EncodeToString(sum[:]) != "49d5bdc9e44e6b8e4015ded59ded786cd714bf6f85e9ae808e1cb465a986f971" {
		return nil
	}
	return out
}

func loadCityYears(raw []byte) cityYearData {
	var d cityYearData
	if json.Unmarshal(raw, &d) != nil || d.Version != 1 || d.MapSnapshot != voloshinoySnapshot ||
		d.FootprintsSHA != voloshinoyFootprintsSHA || d.ArchiveSHA != voloshinoyRegisterSHA ||
		d.ParquetSHA != "392ba46bedf07e0c3f83ea5b2e420c670805c90952ea7cc11579e8b74fb05d7c" ||
		d.RegistrySnapshot != "2026-08" || d.RegistryPublished != voloshinoyRegisterDate || d.CheckedAt != voloshinoyCheckedAt ||
		d.AuditSHA != "f77978dcab4373d1228b3d6f6b448e86409f1019199f019e50de707dc73a6150" ||
		d.AcceptedAuditTotal != 844 || d.ExcludedPilot != 16 || d.ExcludedInvalidYear != 5 || d.ManualExcluded != 42 || len(d.Records) != 823 {
		return cityYearData{}
	}
	d.byID = make(map[string]cityYearRecord, len(d.Records))
	seen := map[string]bool{}
	counts := map[string]int{}
	matches := map[string]int{}
	for _, r := range d.Records {
		if !r.valid() || seen[r.GUID] || d.byID[r.FeatureID].FeatureID != "" {
			return cityYearData{}
		}
		seen[r.GUID] = true
		d.byID[r.FeatureID] = r
		counts[r.Kind]++
		matches[r.Match]++
	}
	if counts["new"] != 103 || counts["candidate"] != 10 || counts["corroboration"] != 687 || counts["conflict"] != 23 ||
		matches["interior"] != 773 || matches["near"] != 45 || matches["unaddressed"] != 5 {
		return cityYearData{}
	}
	return d
}

func (r cityYearRecord) fact(candidate bool) Fact {
	no := false
	title := "Минстрой, ГИС ЖКХ; обработка «Если быть точным»"
	if r.CommissioningYear != "" && r.CommissioningYear != r.ConstructionYear {
		title += "; ввод в эксплуатацию " + r.CommissioningYear
	}
	if r.Kind == "conflict" {
		title += "; отличается от года OSM " + r.BaselineYear
	}
	match := "exact_address_geometry"
	switch r.Match {
	case "near":
		match = "mytishchi_register_near"
		title += "; точка рядом с контуром"
	case "unaddressed":
		match = "mytishchi_register_unaddressed"
		title += "; адрес контура не подтверждён"
	}
	precision := "source_building_year"
	if candidate {
		precision = "source_year_candidate"
	}
	return Fact{Value: r.ConstructionYear, Confidence: "source_reported", Verified: &no, CheckedAt: voloshinoyCheckedAt,
		Evidence: "mytishchi_city_year_review", Precision: precision,
		Source: Source{URL: voloshinoyRegisterURL, Title: title, SourceID: r.GUID, Match: match, Snapshot: voloshinoyRegisterDate,
			License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/"}}
}

func (d cityYearData) record(city string, base *diskCity, f *Feature) (cityYearRecord, bool) {
	if city != "msk" || base == nil || base.mytishchi == nil || !base.mytishchi.isMytishchi ||
		base.mytishchi.manifest.Snapshot != d.MapSnapshot || base.mytishchi.manifest.FootprintsSHA256 != d.FootprintsSHA ||
		base.mytishchi.manifest.Files["data-000.bin"].SHA256 != "d6889c60e76d470f88f0a7e469ac58baba8e6c87e0df2f8283398ff1d7e4f102" ||
		f == nil || f.Properties.DistrictID != MytishchiLocality || f.metroSnapshot != d.MapSnapshot {
		return cityYearRecord{}, false
	}
	r, ok := d.byID[f.ID]
	if !ok || f.Properties.Source != "OpenStreetMap" || f.Properties.SourceURL != r.SourceURL ||
		f.Properties.Address != r.Address || f.Properties.Name != r.Name || f.Properties.Reported["years"].Value != r.BaselineYear ||
		f.Properties.SiteScope != "" || f.Properties.SiteIdentity != nil || len(f.Properties.SiteReported) > 0 ||
		freeGeometryDigest(f.Geometry) != r.GeometrySHA || f.includes(r.Lon, r.Lat) != (r.Match != "near") {
		return cityYearRecord{}, false
	}
	return r, true
}

func (m *Map) cityYearRecord(city, id string) (cityYearRecord, bool) {
	if m == nil || city != "msk" || cityYears.byID[id].FeatureID == "" {
		return cityYearRecord{}, false
	}
	pack := m.metro[city]
	if pack == nil || pack.mytishchi == nil {
		return cityYearRecord{}, false
	}
	f, _ := pack.mytishchi.byIDLocal(id)
	return cityYears.record(city, pack, f)
}

// The source literal is retained only for the accepted new year candidates
// which have a full prior OSM ISO start_date. This is not a construction year
// or asserted opening date, and does not validate or contradict the registry.
func (r cityYearRecord) osmMilestone() (Fact, bool) {
	if (r.Kind != "new" && r.Kind != "candidate") || len(r.OSMStartDate) != 10 {
		return Fact{}, false
	}
	stamp, err := time.Parse("2006-01-02", r.OSMStartDate)
	if err != nil || stamp.Format("2006-01-02") != r.OSMStartDate {
		return Fact{}, false
	}
	no := false
	return Fact{Value: r.OSMStartDate, Confidence: "source_reported", Verified: &no,
		CheckedAt: voloshinoyCheckedAt, Evidence: "mytishchi_city_year_review", Precision: "source_osm_start_date_literal",
		Source: Source{URL: r.SourceURL, Title: "OpenStreetMap: дата start_date, не год постройки",
			SourceID: strings.TrimPrefix(r.FeatureID, "msk-osm-"), Match: "exact building footprint", Snapshot: voloshinoySnapshot,
			License: "ODbL-1.0", LicenseURL: "https://opendatacommons.org/licenses/odbl/1-0/"}}, true
}

// Keep any durable/cache primary year and its original confidence. A differing
// reviewed registry claim remains separate in expanded context. Corroborating
// claims enrich existing sources only; they do not create a missing year.
func mergeCityYearRecord(base map[string]houses.BuildingFact, r cityYearRecord) map[string]houses.BuildingFact {
	if f, ok := r.osmMilestone(); ok {
		if base == nil {
			base = map[string]houses.BuildingFact{}
		}
		if original := base["osm_start_date_milestone"]; original.Value == "" && !original.Conflict {
			base["osm_start_date_milestone"] = houses.BuildBuildingFacts(map[string][]Fact{"osm_start_date_milestone": {f}})["osm_start_date_milestone"]
		}
	}
	primary := base["years"]
	candidate := r.Kind == "candidate" || r.Kind == "conflict" || primary.Conflict || primary.Value != "" && primary.Value != r.ConstructionYear
	if r.Kind == "corroboration" && primary.Value == "" && !primary.Conflict {
		return base
	}
	f := r.fact(candidate)
	if !candidate {
		return mergeVoloshinoyYearClaims(base, map[string][]Fact{"years": {f}})
	}
	if base == nil {
		base = map[string]houses.BuildingFact{}
	}
	existing := base["year_candidate"]
	claims := append(append([]Fact(nil), existing.Sources...), f)
	base["year_candidate"] = houses.BuildBuildingFacts(map[string][]Fact{"year_candidate": claims})["year_candidate"]
	return base
}

package citymap

// Offline owner coverage benchmark. Ordinary test runs need no private assets.
// See doc/coverage-benchmark.md for the invocation and interpretation.
import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

var coverageBands = []string{"0–3", "3–7", "7–12", "12–20", ">=20"}

type coverageSample struct {
	ID       string  `json:"id"`
	Stratum  string  `json:"stratum"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Distance float64 `json:"distance_km"`
	Geometry string  `json:"geometry_type"`
	Rank     string  `json:"rank"`
}
type coverageManifest struct {
	Schema        int              `json:"schema"`
	Snapshot      string           `json:"snapshot"`
	Footprints    string           `json:"footprints_sha256"`
	Entries       string           `json:"entries_sha256"`
	Seed          string           `json:"seed"`
	Center        [2]float64       `json:"center"`
	Population    map[string]int   `json:"population"`
	GeometryTypes map[string]int   `json:"geometry_types"`
	Sample        []coverageSample `json:"sample"`
}

func coverageDistance(lat, lon float64) float64 {
	const rad = math.Pi / 180
	dlat, dlon := (lat-55.7517)*rad, (lon-37.6178)*rad
	a := math.Pow(math.Sin(dlat/2), 2) + math.Cos(55.7517*rad)*math.Cos(lat*rad)*math.Pow(math.Sin(dlon/2), 2)
	return 6371.0088 * 2 * math.Asin(math.Sqrt(math.Min(1, a)))
}
func coverageBand(km float64) string {
	switch {
	case km < 3:
		return coverageBands[0]
	case km < 7:
		return coverageBands[1]
	case km < 12:
		return coverageBands[2]
	case km < 20:
		return coverageBands[3]
	default:
		return coverageBands[4]
	}
}
func coverageRank(seed, id string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(seed+"\x00"+id)))
}
func (f coverageManifest) matches(p packManifest) bool {
	return f.Snapshot == p.Snapshot && f.Footprints == p.FootprintsSHA256 && f.Entries == p.Files["entries.bin"].SHA256
}

// Validate the entire frozen index population and exact lowest-ranked IDs.
// The pack loader has already verified all file checksums.
func validateCoverageManifest(f coverageManifest, d *diskCity) error {
	if f.Schema != 1 || f.Seed != "steria-msk-coverage-20270101" || f.Center != [2]float64{55.7517, 37.6178} || !f.matches(d.manifest) {
		return fmt.Errorf("frozen manifest schema, center or pack digest mismatch")
	}
	pop, top := map[string]int{}, map[string][]coverageSample{}
	for i := 0; i < d.manifest.Count; i++ {
		e, ok := d.entry(i)
		if !ok || !e.box.Valid() {
			return fmt.Errorf("invalid frozen entry %d", i)
		}
		lat, lon := (e.box[1]+e.box[3])/2, (e.box[0]+e.box[2])/2
		km := coverageDistance(lat, lon)
		b := coverageBand(km)
		pop[b]++
		x := coverageSample{ID: e.id, Rank: coverageRank(f.Seed, e.id)}
		a := top[b]
		if len(a) < 20 || x.Rank < a[len(a)-1].Rank {
			a = append(a, x)
			sort.Slice(a, func(i, j int) bool { return a[i].Rank < a[j].Rank || a[i].Rank == a[j].Rank && a[i].ID < a[j].ID })
			if len(a) > 20 {
				a = a[:20]
			}
			top[b] = a
		}
	}
	if !reflect.DeepEqual(pop, f.Population) {
		return fmt.Errorf("frozen population differs")
	}
	if f.GeometryTypes["Polygon"]+f.GeometryTypes["MultiPolygon"] != d.manifest.Count || len(f.GeometryTypes) > 2 {
		return fmt.Errorf("frozen population must consist of physical polygons")
	}
	seen := map[string]bool{}
	for _, s := range f.Sample {
		if seen[s.ID] {
			return fmt.Errorf("duplicate sampled building")
		}
		seen[s.ID] = true
		bit := false
		for _, want := range top[s.Stratum] {
			if want.ID == s.ID && want.Rank == s.Rank {
				bit = true
				break
			}
		}
		if !bit {
			return fmt.Errorf("sample rank or stratum mismatch")
		}
		p, ok := d.byIDLocal(s.ID)
		if !ok || p.ID != s.ID || !coverageShape(s, p) {
			return fmt.Errorf("frozen sampled polygon mismatch")
		}
	}
	wantN := 0
	for _, v := range top {
		wantN += len(v)
	}
	if len(f.Sample) != wantN {
		return fmt.Errorf("sample does not contain every selected ID")
	}
	return nil
}
func coverageShape(s coverageSample, p *Feature) bool {
	if p.Geometry.Type != s.Geometry || (s.Geometry != "Polygon" && s.Geometry != "MultiPolygon") || len(p.center) != 2 {
		return false
	}
	lat, lon := p.center[1], p.center[0]
	km := coverageDistance(lat, lon)
	return math.Abs(lat-s.Lat) < 1e-8 && math.Abs(lon-s.Lon) < 1e-8 &&
		math.Abs(km-s.Distance) < 1e-6 && coverageBand(km) == s.Stratum
}

// Future data snapshots can be compared on the frozen sample only with the
// original pack present, and only if every coordinate sequence is unchanged.
func coverageSameGeometry(a, b Geometry) bool {
	if a.Type != b.Type {
		return false
	}
	var ac, bc bytes.Buffer
	return json.Compact(&ac, a.Coordinates) == nil && json.Compact(&bc, b.Coordinates) == nil && bytes.Equal(ac.Bytes(), bc.Bytes())
}

var coverageYearPattern = regexp.MustCompile(`^([1-9][0-9]{3})(?:\s*[-–—]\s*([1-9][0-9]{3}))?$`)

// Do not infer a year from a title, a century, conflicting claims or a
// placeholder. A source-monument date is labelled separately from completion.
func coverageYear(f houses.BuildingFact, maxYear int) string {
	if f.Conflict {
		return "conflict"
	}
	if strings.TrimSpace(f.Value) == "" {
		return "unknown"
	}
	match := coverageYearPattern.FindStringSubmatch(strings.TrimSpace(f.Value))
	parsed := len(match) > 0
	if parsed {
		a, _ := strconv.Atoi(match[1])
		b := a
		if match[2] != "" {
			b, _ = strconv.Atoi(match[2])
		}
		if a > maxYear || b > maxYear {
			return "future_year"
		}
		parsed = a <= b
	}
	placeholder, explicit, monument, nonConstruction, policy := false, false, false, false, false
	for _, s := range f.Sources {
		if strings.TrimSpace(s.Value) != strings.TrimSpace(f.Value) || s.Confidence != f.Confidence || s.Source.URL == "" {
			continue
		}
		switch s.Source.Match {
		case "exact_address_geometry", "exact_address", "mapped physical building", "exact_id", "exact_identifier", "exact_coordinates", "exact_address_and_coordinates":
		default:
			continue
		}
		switch s.Precision {
		case "approximate_or_sentinel":
			placeholder = true
		case "source_monument_date":
			monument = true
		case "source_text", "source_building_year", "construction_year", "construction_year_range", "source_construction_period_current_building":
			explicit = true
			if s.Evidence == "trusted_house_register" && s.Confidence == "verified" {
				policy = true
			}
		case "source_register_creation_change_period", "source_building_start_year", "source_building_start_period":
			nonConstruction = true
		}
	}
	if placeholder && !explicit && !monument {
		return "placeholder"
	}
	if !parsed {
		return "unparsed"
	}
	if !explicit && !monument {
		if nonConstruction {
			return "non_completion_date"
		}
		return "unsubstantiated"
	}
	switch f.Confidence {
	case "verified", "source_reported", "ai_found":
	default:
		return "unsubstantiated"
	}
	kind := f.Confidence
	if kind == "verified" {
		// A confidence label is not independent ground-truth verification.
		kind = "app_verified"
		if policy {
			kind = "verified_by_policy"
		}
	}
	if monument && !explicit {
		return kind + "_monument_date"
	}
	return kind
}
func coverageUsable(class string) bool {
	switch class {
	case "app_verified", "verified_by_policy", "source_reported", "ai_found", "app_verified_monument_date", "source_reported_monument_date", "ai_found_monument_date":
		return true
	default:
		return false
	}
}

type coverageOutcome struct {
	Sample                coverageSample      `json:"sample"`
	DetailOK              bool                `json:"detail_ok"`
	UnifiedOK             bool                `json:"unified_ok"`
	Card                  houses.BuildingFact `json:"card"`
	Strict                houses.BuildingFact `json:"strict"`
	Expanded              houses.BuildingFact `json:"expanded"`
	Raw                   Fact                `json:"raw"`
	Reason                string              `json:"reason"`
	PhotoStatus           string              `json:"photo_status"`
	Photo                 any                 `json:"photo_metadata"`
	IllustrationAvailable bool                `json:"illustration_available"`
}
type coverageBandSummary struct {
	N             int            `json:"n"`
	Population    int            `json:"frozen_population"`
	DetailErrors  int            `json:"detail_errors"`
	UnifiedErrors int            `json:"unified_errors"`
	Card          map[string]int `json:"card_year_classes"`
	Strict        map[string]int `json:"strict_year_classes"`
	Expanded      map[string]int `json:"expanded_year_classes"`
	PhotoMetadata int            `json:"photo_metadata_count_not_exactness"`
	Illustrations int            `json:"illustrations"`
}
type coverageRate struct {
	SamplePercent             float64 `json:"sample_percent"`
	PopulationWeightedPercent float64 `json:"population_weighted_percent"`
}
type coverageSummary struct {
	Bands                map[string]*coverageBandSummary `json:"bands"`
	Card                 coverageRate                    `json:"card_usable_year_or_monument_date"`
	Strict               coverageRate                    `json:"strict_usable_year_or_monument_date"`
	Expanded             coverageRate                    `json:"expanded_usable_year_or_monument_date"`
	CardConstruction     coverageRate                    `json:"card_construction_year"`
	StrictConstruction   coverageRate                    `json:"strict_construction_year"`
	ExpandedConstruction coverageRate                    `json:"expanded_construction_year"`
	Photo                coverageRate                    `json:"photo_metadata_availability_not_exactness"`
}

func summarizeCoverage(pop map[string]int, rows []coverageOutcome, maxYear int) coverageSummary {
	out := coverageSummary{Bands: map[string]*coverageBandSummary{}}
	for _, b := range coverageBands {
		out.Bands[b] = &coverageBandSummary{Population: pop[b], Card: map[string]int{}, Strict: map[string]int{}, Expanded: map[string]int{}}
	}
	for _, r := range rows {
		b := out.Bands[r.Sample.Stratum]
		b.N++
		if !r.DetailOK {
			b.DetailErrors++
			b.Card["read_error"]++
		} else {
			b.Card[coverageYear(r.Card, maxYear)]++
			if r.Photo != nil {
				b.PhotoMetadata++
			}
			if r.IllustrationAvailable {
				b.Illustrations++
			}
		}
		if !r.UnifiedOK {
			b.UnifiedErrors++
			b.Strict["read_error"]++
			b.Expanded["read_error"]++
		} else {
			b.Strict[coverageYear(r.Strict, maxYear)]++
			b.Expanded[coverageYear(r.Expanded, maxYear)]++
		}
	}
	usable := func(m map[string]int) int {
		n := 0
		for k, v := range m {
			if coverageUsable(k) {
				n += v
			}
		}
		return n
	}
	construction := func(m map[string]int) int {
		return m["app_verified"] + m["verified_by_policy"] + m["source_reported"] + m["ai_found"]
	}
	n, p := 0, 0
	for _, b := range out.Bands {
		n += b.N
		p += b.Population
		if b.N == 0 {
			continue
		}
		for _, x := range []struct {
			r    *coverageRate
			hits int
		}{{&out.Card, usable(b.Card)}, {&out.Strict, usable(b.Strict)}, {&out.Expanded, usable(b.Expanded)}, {&out.CardConstruction, construction(b.Card)}, {&out.StrictConstruction, construction(b.Strict)}, {&out.ExpandedConstruction, construction(b.Expanded)}, {&out.Photo, b.PhotoMetadata}} {
			x.r.SamplePercent += float64(x.hits)
			x.r.PopulationWeightedPercent += float64(b.Population) * float64(x.hits) / float64(b.N)
		}
	}
	for _, r := range []*coverageRate{&out.Card, &out.Strict, &out.Expanded, &out.CardConstruction, &out.StrictConstruction, &out.ExpandedConstruction, &out.Photo} {
		if n > 0 {
			r.SamplePercent *= 100 / float64(n)
		}
		if p > 0 {
			r.PopulationWeightedPercent *= 100 / float64(p)
		}
	}
	return out
}

func TestMoscowCoverageBenchmark(t *testing.T) {
	manifestPath := os.Getenv("BENCH_MANIFEST")
	if manifestPath == "" {
		t.Skip("private coverage manifest not configured")
	}
	packPath, outPath := os.Getenv("BENCH_PACK"), os.Getenv("BENCH_OUT")
	if packPath == "" || outPath == "" {
		t.Fatal("BENCH_PACK and BENCH_OUT are required")
	}
	raw, e := os.ReadFile(manifestPath)
	if e != nil {
		t.Fatal(e)
	}
	var in coverageManifest
	if e = json.Unmarshal(raw, &in); e != nil {
		t.Fatal(e)
	}
	// Explicitly no provider, automatic guard, credentials, owner/private
	// journal or mutable catalog is configured. All local caches are temporary.
	m, e := Load("", nil, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(packPath); e != nil {
		t.Fatal(e)
	}
	d := m.metro["msk"]
	if d == nil {
		t.Fatal("Moscow pack missing")
	}
	frozen := d
	if !in.matches(d.manifest) {
		path := os.Getenv("BENCH_FROZEN_PACK")
		if os.Getenv("BENCH_ALLOW_NEW_PACK") != "1" || path == "" {
			t.Fatal("pack changed: require explicit BENCH_ALLOW_NEW_PACK=1 and original BENCH_FROZEN_PACK")
		}
		frozen, e = openDiskCity(path, "msk")
		if e != nil {
			t.Fatal(e)
		}
		defer frozen.close()
	}
	if e = validateCoverageManifest(in, frozen); e != nil {
		t.Fatal(e)
	}
	// Verify every exact geometry before any read, fail closed on changes.
	for _, s := range in.Sample {
		p, ok := d.byIDLocal(s.ID)
		if !ok || p.ID != s.ID || !coverageShape(s, p) {
			t.Fatal("sample polygon no longer comparable")
		}
		if frozen != d {
			old, ok := frozen.byIDLocal(s.ID)
			if !ok || !coverageSameGeometry(old.Geometry, p.Geometry) {
				t.Fatal("sample geometry changed")
			}
		}
	}
	m.SetUnifiedFreeClaims(m.OpenBuildingClaims)
	rows := make([]coverageOutcome, 0, len(in.Sample))
	for _, s := range in.Sample {
		r := coverageOutcome{Sample: s}
		detail, ok := m.Detail("msk", s.ID)
		r.DetailOK = ok
		r.Card = detail.BuildingFacts["years"]
		r.PhotoStatus = detail.PhotoStatus
		if h, ok := detail.House.(houses.House); ok {
			if h.Photo != nil {
				r.Photo = h.Photo
			}
			r.IllustrationAvailable = h.Illustration != ""
		}
		if f, ok := m.Feature("msk", s.ID); ok {
			r.Raw = f.Properties.Reported["years"]
		}
		u, ok := m.UnifiedRead("msk", s.ID, "coverage-local-no-journal", true, nil, nil)
		r.UnifiedOK = ok
		r.Reason = u.Reason
		r.Strict = ProjectUnifiedAccuracy(u, "strict").BuildingFacts["years"]
		r.Expanded = ProjectUnifiedAccuracy(u, "expanded").BuildingFacts["years"]
		rows = append(rows, r)
	}
	runAt := time.Now().UTC()
	result := struct {
		RunAt       string            `json:"run_utc"`
		MaxYear     int               `json:"max_year"`
		CodeSHA     string            `json:"code_sha_caller_reported,omitempty"`
		CodeVersion string            `json:"code_version_caller_reported,omitempty"`
		ManifestSHA string            `json:"frozen_manifest_sha256"`
		FrozenPack  packManifest      `json:"frozen_pack"`
		TestedPack  packManifest      `json:"tested_pack"`
		Summary     coverageSummary   `json:"summary"`
		Rows        []coverageOutcome `json:"rows"`
	}{runAt.Format(time.RFC3339), runAt.Year(), os.Getenv("BENCH_CODE_SHA"), os.Getenv("BENCH_CODE_VERSION"), fmt.Sprintf("%x", sha256.Sum256(raw)), frozen.manifest, d.manifest, summarizeCoverage(in.Population, rows, runAt.Year()), rows}
	b, e := json.MarshalIndent(result, "", "  ")
	if e != nil {
		t.Fatal(e)
	}
	// An output must be a new private file, never overwrite a journal or the
	// input manifest even when paths have been mistyped.
	file, e := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = file.Write(b); e != nil {
		file.Close()
		t.Fatal(e)
	}
	if e = file.Close(); e != nil {
		t.Fatal(e)
	}
}

func TestCoverageSummaryNoGuessing(t *testing.T) {
	f := func(value, precision string) houses.BuildingFact {
		return houses.BuildingFact{Value: value, Confidence: "source_reported", Sources: []houses.ResearchFact{{Value: value, Confidence: "source_reported", Precision: precision, Source: houses.ResearchSource{URL: "https://example.org/year", Match: "exact_address"}}}}
	}
	exact := f("1900", "source_building_year")
	placeholder := f("1917", "approximate_or_sentinel")
	policy := f("1900", "source_building_year")
	policy.Confidence, policy.Sources[0].Confidence = "verified", "verified"
	policy.Sources[0].Evidence = "trusted_house_register"
	if coverageYear(policy, 2027) != "verified_by_policy" {
		t.Fatal("owner confidence policy must stay distinct from independent verification")
	}
	if coverageYear(f("2050", "source_building_year"), 2027) != "future_year" ||
		coverageYear(f("2020–2028", "construction_year_range"), 2027) != "future_year" ||
		coverageYear(placeholder, 2027) != "placeholder" || coverageYear(f("XVIII век", "source_text"), 2027) != "unparsed" ||
		coverageYear(f("1910–1900", "source_text"), 2027) != "unparsed" || coverageYear(f("1900", "source_register_creation_change_period"), 2027) != "non_completion_date" || coverageYear(f("1900", "source_monument_date"), 2027) != "source_reported_monument_date" ||
		coverageYear(houses.BuildingFact{Value: "1900", Confidence: "source_reported"}, 2027) != "unsubstantiated" {
		t.Fatal("a placeholder, nonyear, or unsupported fact must not be guessed")
	}
	rows := []coverageOutcome{{Sample: coverageSample{Stratum: "0–3"}, DetailOK: true, UnifiedOK: true, Card: exact, Strict: placeholder, Expanded: exact},
		{Sample: coverageSample{Stratum: "0–3"}, DetailOK: false, UnifiedOK: false, Card: exact, Strict: exact, Expanded: exact},
		{Sample: coverageSample{Stratum: "3–7"}, DetailOK: true, UnifiedOK: true, Card: placeholder, Strict: exact, Expanded: exact, IllustrationAvailable: true}}
	s := summarizeCoverage(map[string]int{"0–3": 10, "3–7": 90}, rows, 2027)
	if math.Abs(s.Card.SamplePercent-100.0/3) > 1e-9 || s.Card.PopulationWeightedPercent != 5 ||
		s.Strict.PopulationWeightedPercent != 90 || s.Expanded.PopulationWeightedPercent != 95 || s.Photo.SamplePercent != 0 ||
		s.CardConstruction.PopulationWeightedPercent != 5 || s.Bands["0–3"].DetailErrors != 1 || s.Bands["3–7"].Illustrations != 1 {
		t.Fatalf("wrong denominator/classification: %+v", s)
	}
}

package citymap

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func openVoloshinoyPack(t *testing.T) *Map {
	t.Helper()
	t.Setenv("MAP_CANONICAL_FACTS_ENABLED", "true")
	dir := t.TempDir()
	assembleFreeMetroPacks(t, filepath.Join("..", "..", "map-data", "mytishchi"), dir, "msk")
	ext, err := openDiskCity(dir, "msk", mytishchiCoverage)
	if err != nil {
		t.Fatal(err)
	}
	ext.isMytishchi = true
	t.Cleanup(ext.close)
	return &Map{metro: map[string]*diskCity{"msk": {manifest: packManifest{City: "msk"}, mytishchi: ext}}}
}

func TestVoloshinoyYearActualPack(t *testing.T) {
	m := openVoloshinoyPack(t)
	if len(voloshinoyYears.byID) != 22 {
		t.Fatal("invalid reviewed overlay")
	}
	ext := m.metro["msk"].mytishchi
	n, baseline, primary, possible, unresolved := 0, 0, 0, 0, 0
	for i := 0; i < ext.manifest.Count; i++ {
		f, ok := ext.feature(i)
		if !ok {
			t.Fatal(i)
		}
		if len(f.Properties.Address) < len(voloshinoyPrefix) || f.Properties.Address[:len(voloshinoyPrefix)] != voloshinoyPrefix {
			continue
		}
		n++
		if f.Properties.Reported["years"].Value != "" {
			baseline++
		}
		d, ok := m.Detail("msk", f.ID)
		if !ok || d.ID != f.ID || d.Address != f.Properties.Address || d.Name != f.Properties.Name {
			t.Fatal("identity changed", d.ID)
		}
		if d.House.(houses.House).BuildingFacts["years"].Value != d.BuildingFacts["years"].Value ||
			d.Info["years"].Value != f.Properties.Reported["years"].Value {
			t.Fatal("raw map changed or canonical divergence", f.ID)
		}
		year := d.BuildingFacts["years"]
		candidate := d.BuildingFacts["year_candidate"]
		if year.Value != "" {
			primary++
			if year.Confidence != "source_reported" || year.Conflict {
				t.Fatalf("unexpected primary %+v", year)
			}
		}
		if candidate.Value != "" {
			possible++
		}
		if candidate.Conflict {
			unresolved++
			if len(candidate.Sources) != 2 || candidate.Value != "" {
				t.Fatal("conflict collapsed", candidate)
			}
		}
		if (candidate.Value != "" || candidate.Conflict) && year.Value != "" {
			t.Fatal("candidate promoted", f.ID)
		}
		want, reviewed := voloshinoyYears.byID[f.ID]
		got := m.voloshinoyYearClaims("msk", f.ID)
		if !reviewed {
			if len(got) != 0 {
				t.Fatal("unreviewed contour", f.ID)
			}
			continue
		}
		for _, claim := range want.Claims {
			v := d.BuildingFacts[claim.Field]
			found := false
			for _, source := range v.Sources {
				want := claim.fact()
				if source.Source == want.Source && source.Value == want.Value && source.Confidence == want.Confidence &&
					source.Evidence == want.Evidence && source.Precision == want.Precision && !source.IsVerified() {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing exact claim %s %+v / %+v", f.ID, claim, v)
			}
		}
		if m.viewportReviewed("msk", f) != (year.Value != "") {
			t.Fatal("viewport year/candidate divergence", f.ID)
		}
		r, ok := m.UnifiedRead("msk", f.ID, "", false, nil, nil)
		if !ok {
			t.Fatal(f.ID)
		}
		expanded := ProjectUnifiedAccuracy(r, "expanded")
		balanced := ProjectUnifiedAccuracy(r, "balanced")
		strict := ProjectUnifiedAccuracy(r, "strict")
		if !reflect.DeepEqual(expanded.BuildingFacts, d.BuildingFacts) || strict.BuildingFacts["years"].Value != "" || len(strict.BuildingFacts["years"].Sources) != 0 {
			t.Fatalf("read projection divergence: %s %+v %+v", f.ID, expanded.BuildingFacts, strict.BuildingFacts)
		}
		if candidate.Value != "" || candidate.Conflict {
			for _, view := range []UnifiedDetail{balanced, strict} {
				if c := view.BuildingFacts["year_candidate"]; c.Value != "" || c.Conflict || len(c.Sources) != 0 ||
					!fieldIn(view.FilteredFields, "year_candidate") || !fieldIn(view.MissingFields, "years") {
					t.Fatalf("candidate leaked or blocked search: %s %+v", f.ID, view)
				}
			}
			if !fieldIn(expanded.MissingFields, "years") || fieldIn(expanded.MissingFields, "year_candidate") || fieldIn(expanded.FoundFields, "year_candidate") {
				t.Fatal("candidate became search result", f.ID)
			}
		} else if balanced.BuildingFacts["years"].Value != year.Value || fieldIn(expanded.MissingFields, "years") {
			t.Fatal("reviewed year lost / unnecessary search", f.ID)
		}
	}
	if n != 74 || baseline != 15 || primary != 17 || possible != 3 || unresolved != 2 {
		t.Fatal(n, baseline, primary, possible, unresolved)
	}
	// #11 retail; #20 garage; #31 smaller second contour; #35 garage
	for _, id := range []string{"msk-osm-way-51818333", "msk-osm-way-137328710", "msk-osm-way-654423995", "msk-osm-way-137328625"} {
		d, ok := m.Detail("msk", id)
		if !ok || d.BuildingFacts["years"].Value != "" || d.BuildingFacts["year_candidate"].Value != "" || d.BuildingFacts["year_candidate"].Conflict {
			t.Fatalf("wrong neighbouring contour: %+v", d)
		}
	}
	if m.voloshinoyYearClaims("bangkok", "msk-osm-way-41749478") != nil ||
		(*Map)(nil).voloshinoyYearClaims("msk", "msk-osm-way-41749478") != nil ||
		(&Map{}).voloshinoyYearClaims("msk", "msk-osm-way-41749478") != nil {
		t.Fatal("unexpected other city/map claim")
	}
	d, ok := m.Lookup("msk", voloshinoyPrefix+"24")
	if !ok || d.BuildingFacts["years"].Value != "1988" {
		t.Fatal("shared lookup path lost primary", d)
	}
	again, _ := m.Detail("msk", d.ID)
	if !reflect.DeepEqual(d.BuildingFacts, again.BuildingFacts) {
		t.Fatal("lookup diverged")
	}
	// Read-only kill switch, view, and exact-ID map do not mutate claims.
	t.Setenv("MAP_CANONICAL_FACTS_ENABLED", "false")
	if d, _ = m.Detail("msk", d.ID); d.BuildingFacts != nil || d.Info["years"].Value != "" {
		t.Fatal("legacy/kill switch modified")
	}
}

func TestVoloshinoyYearValidation(t *testing.T) {
	clone := func() voloshinoyYearData {
		var d voloshinoyYearData
		if err := json.Unmarshal(voloshinoyYearBytes, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	check := func(change func(*voloshinoyYearData)) {
		d := clone()
		change(&d)
		raw, _ := json.Marshal(d)
		if len(loadVoloshinoyYears(raw).byID) != 0 {
			t.Fatalf("unsafe data accepted")
		}
	}
	for _, mutate := range []func(*voloshinoyYearData){
		func(d *voloshinoyYearData) { d.Version++ },
		func(d *voloshinoyYearData) { d.CheckedAt = "" },
		func(d *voloshinoyYearData) { d.MapSnapshot = "" },
		func(d *voloshinoyYearData) { d.FootprintsSHA256 = "" },
		func(d *voloshinoyYearData) { d.RegistryArchiveSHA256 = "" },
		func(d *voloshinoyYearData) { d.RegistrySnapshot = "" },
		func(d *voloshinoyYearData) { d.Records = nil },
		func(d *voloshinoyYearData) { d.Records[0].FeatureID = "bangkok-osm-way-1" },
		func(d *voloshinoyYearData) { d.Records[0].GeometrySHA256 = "" },
		func(d *voloshinoyYearData) {
			d.Records[0].Address = "Москва, улица Веры Волошиной, 9/24"
		},
		func(d *voloshinoyYearData) { d.Records[0].Claims = nil },
		func(d *voloshinoyYearData) { d.Records[1].FeatureID = d.Records[0].FeatureID },
		func(d *voloshinoyYearData) { d.Records[0].Claims = append(d.Records[0].Claims, d.Records[0].Claims[0]) },
		func(d *voloshinoyYearData) { d.Records[0].Claims[0].Year = "1917" },
		func(d *voloshinoyYearData) { d.Records[0].Claims[0].Field = "year_candidate" },
		func(d *voloshinoyYearData) { d.Records[0].Claims[0].URL = "https://example.org" },
		func(d *voloshinoyYearData) { d.Records[0].Claims[0].Kind = "unknown" },
		func(d *voloshinoyYearData) { d.Records[0].Claims[0].Kind = "register_near" },
		func(d *voloshinoyYearData) { d.Records[0].Claims[0].CommissioningYear = "2014-11-11" },
		func(d *voloshinoyYearData) { d.Records[0].Claims[0].Lat = 0 },
		func(d *voloshinoyYearData) { d.Records[0].Claims[0].SourceID = "abc" },
		func(d *voloshinoyYearData) { d.Records[2].Claims[0].Lat = 55.89 },
		func(d *voloshinoyYearData) { d.Records[2].Claims[0].SourceID = "abc" },
		func(d *voloshinoyYearData) { d.Records[2].Claims[0].URL = "https://example.org" },
		// A page-shaped claim with an unrecognized kind reaches the
		// explicit fail-closed fallback, not merely the coordinate guard.
		func(d *voloshinoyYearData) { d.Records[2].Claims[0].Kind = "unknown_page_type" },
		// A syntactically valid page-specific claim whose provenance is too
		// long for the public canonical schema fails the round-trip guard.
		func(d *voloshinoyYearData) { d.Records[2].Claims[0].SourceID += strings.Repeat("a", 181) },
		// A valid, differently classified, unique row may not change the
		// reviewed aggregate (17 primary records / five contextual records).
		func(d *voloshinoyYearData) {
			c := d.Records[0].Claims[0]
			c.SourceID = "11111111-1111-4111-8111-111111111111"
			if !c.valid(d.Records[2]) {
				t.Fatal("count test did not reach valid claim gate")
			}
			d.Records[2].Claims = []voloshinoyYearClaim{c}
		},
	} {
		check(mutate)
	}
	if len(loadVoloshinoyYears([]byte("bad")).byID) != 0 {
		t.Fatal("invalid JSON")
	}
}

func TestVoloshinoyYearContourMismatch(t *testing.T) {
	m := openVoloshinoyPack(t)
	base := m.metro["msk"]
	const id = "msk-osm-way-137207963"
	f, _ := base.mytishchi.byIDLocal(id)
	if f == nil || len(voloshinoyYears.claims("msk", base, f)) != 1 {
		t.Fatal("reference failed")
	}
	if len(voloshinoyYears.claims("msk", nil, f)) != 0 || len(voloshinoyYears.claims("msk", &diskCity{}, f)) != 0 ||
		len(voloshinoyYears.claims("bangkok", base, f)) != 0 || len(voloshinoyYears.claims("msk", base, nil)) != 0 {
		t.Fatal("other pack accepted")
	}
	for _, change := range []func(*Feature){
		func(f *Feature) { f.ID = "msk-osm-way-999" },
		func(f *Feature) { f.Properties.DistrictID = "" },
		func(f *Feature) { f.metroSnapshot = "" },
		func(f *Feature) { f.Properties.Source = "something else" },
		func(f *Feature) { f.Properties.SourceURL = "https://www.openstreetmap.org/way/1" },
		func(f *Feature) { f.Properties.Address += "А" },
		func(f *Feature) { f.Properties.Name = "Другой дом" },
		func(f *Feature) { f.Properties.SiteScope = "site" },
		func(f *Feature) { f.Properties.SiteIdentity = &OSMIdentity{} },
		func(f *Feature) { f.Properties.SiteReported = map[string]Fact{"name": {Value: "tenant"}} },
		func(f *Feature) { f.Geometry.Type = "MultiPolygon" },
		func(f *Feature) { f.box[0] += 1 },
	} {
		copy := *f
		change(&copy)
		if v := voloshinoyYears.claims("msk", base, &copy); len(v) != 0 {
			t.Fatalf("wrong contour accepted %+v", v)
		}
	}
	ext := base.mytishchi
	save := ext.manifest
	ext.manifest.FootprintsSHA256 = ""
	if len(voloshinoyYears.claims("msk", base, f)) != 0 {
		t.Fatal("wrong digest")
	}
	ext.manifest = save
	ext.manifest.Snapshot = "later"
	if len(voloshinoyYears.claims("msk", base, f)) != 0 {
		t.Fatal("wrong snapshot")
	}
	ext.manifest = save
	ext.isMytishchi = false
	if len(voloshinoyYears.claims("msk", base, f)) != 0 {
		t.Fatal("wrong locality")
	}
	ext.isMytishchi = true
	near, _ := ext.byIDLocal("msk-osm-way-91386615")
	delete(near.Properties.Reported, "years")
	if len(voloshinoyYears.claims("msk", base, near)) != 0 {
		t.Fatal("near-only claim became new primary")
	}
}

func TestVoloshinoyYearMergePreservesPreviouslyKnown(t *testing.T) {
	extra := map[string][]Fact{"years": {{Value: "2017", Confidence: "source_reported", Source: Source{URL: voloshinoyRegisterURL}}}}
	year := houses.BuildBuildingFacts(map[string][]Fact{"years": {{Value: "2019", Confidence: "verified", Source: Source{URL: "https://example.org/existing"}}}})
	old := year["years"]
	if got := mergeVoloshinoyYearClaims(year, extra)["years"]; !reflect.DeepEqual(old, got) {
		t.Fatal("prior year overwritten", got)
	}
	year = houses.BuildBuildingFacts(map[string][]Fact{"years": {{Value: "2017", Confidence: "verified", Source: Source{URL: "https://example.org/existing"}}}})
	if got := mergeVoloshinoyYearClaims(year, extra)["years"]; got.Value != "2017" || got.Confidence != "verified" || len(got.Sources) != 2 {
		t.Fatal("agreement not added", got)
	}
	conflict := houses.BuildingFact{Confidence: "conflict", Conflict: true}
	year["years"] = conflict
	if got := mergeVoloshinoyYearClaims(year, extra)["years"]; !reflect.DeepEqual(conflict, got) {
		t.Fatal("prior conflict overwritten", got)
	}
	if got := mergeVoloshinoyYearClaims(nil, extra)["years"]; got.Value != "2017" || got.Confidence != "source_reported" {
		t.Fatal("missing year not filled", got)
	}
}

package citymap

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func TestMytishchiOfficialActualPack(t *testing.T) {
	dir := t.TempDir()
	makeLocalPack(t, dir, "улица Мира, 10", 1, 37.61, 55.75, voloshinoySnapshot)
	if err := BuildMetroPack(PackBuildOptions{City: "msk", Input: "../../map-data/mytishchi/mytishchi.geojson.gz", OutputDir: filepath.Join(dir, "mytishchi"), Snapshot: voloshinoySnapshot, Mytishchi: true}); err != nil {
		t.Fatal(err)
	}
	for _, spool := range []bool{false, true} {
		name, cache := "memory", ""
		if spool {
			name, cache = "spool", t.TempDir()
		}
		t.Run(name, func(t *testing.T) {
			m, err := Load("", nil, cache)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err = m.EnableMetropolises(dir); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			provider := func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
				calls.Add(1)
				return ResearchResult{}, nil
			}
			m.SetUnifiedFreeProvider(provider)
			if err = m.EnableUnifiedResearch(t.TempDir(), 5, 100, 200000, true, provider); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(m.unified.filename)
			absent := os.IsNotExist(err)
			if err != nil && !absent {
				t.Fatal(err)
			}
			base := m.metro["msk"]
			ext := base.mytishchi
			counts := map[string]int{}
			for i := 0; i < ext.manifest.Count; i++ {
				f, ok := ext.feature(i)
				if !ok {
					t.Fatal(i)
				}
				pin, approved := mytishchiOfficialPins[f.ID]
				claims := mytishchiOfficialFeatureClaims("msk", base, f)
				if (len(claims) > 0) != approved {
					t.Fatalf("pin mismatch %s: %+v (%s)", f.ID, claims, freeGeometryDigest(f.Geometry))
				}
				if !approved {
					continue
				}
				counts[pin.precision]++
				d, ok := m.Detail("msk", f.ID)
				if !ok || d.Address != pin.address || d.Name != pin.rawName || d.Info["years"].Value != "" {
					t.Fatal(f.ID, d)
				}
				h := d.House.(houses.House)
				if h.Photo != nil || h.Address != pin.address || !reflect.DeepEqual(h.BuildingFacts, d.BuildingFacts) {
					t.Fatal("raw card changed", f.ID, h)
				}
				got := d.BuildingFacts[pin.field]
				if got.Value != "2025" || got.Confidence != "source_reported" || len(got.Sources) != len(pin.sources) {
					t.Fatal(f.ID, got)
				}
				for _, want := range claims[pin.field] {
					found := false
					for _, actual := range got.Sources {
						if reflect.DeepEqual(actual, want) && !actual.IsVerified() {
							found = true
						}
					}
					if !found {
						t.Fatal("missing exact provenance", f.ID, want, got)
					}
				}
				if pin.field != "years" && d.BuildingFacts["years"].Value != "" {
					t.Fatal("probable candidate filled years", f.ID)
				}
				if pin.precision != "source_building_year" {
					for _, claim := range got.Sources {
						if claim.Precision != pin.precision || !strings.Contains(claim.Source.Title, "Год ввода в эксплуатацию, принят за оценку года постройки") {
							t.Fatal("commissioning estimate provenance lost", f.ID, claim)
						}
					}
				}
				if m.viewportReviewed("msk", f) != (pin.field == "years") {
					t.Fatal("incorrect map signal", f.ID)
				}
				col := FeatureCollection{Features: []Feature{*f}}
				m.markViewportInfo("msk", &col)
				if flag := col.Features[0].Properties.HasMeaningfulInfo; flag == nil || *flag != (pin.field == "years") {
					t.Fatal("incorrect map flag", f.ID, flag)
				}
				for _, owner := range []bool{false, true} {
					u, ok := m.UnifiedRead("msk", f.ID, "fixture", owner, nil, nil)
					if !ok {
						t.Fatal(f.ID)
					}
					for _, mode := range []string{"expanded", "balanced", "strict", "expanded"} {
						p := ProjectUnifiedAccuracy(u, mode)
						hidden := mode == "strict" || mode == "balanced" && f.ID == "msk-osm-way-1381515672"
						if hidden {
							if v := p.BuildingFacts[pin.field]; v.Value != "" || v.Confidence != "unknown" || len(v.Sources) != 0 || !fieldIn(p.FilteredFields, pin.field) {
								t.Fatal(f.ID, mode, v, p.FilteredFields)
							}
						} else if !reflect.DeepEqual(p.BuildingFacts[pin.field], got) {
							t.Fatal(f.ID, mode, p.BuildingFacts[pin.field], got)
						}
						if fieldIn(p.MissingFields, "years") != (pin.field != "years" || mode == "strict") || fieldIn(p.FoundFields, "year_candidate") || fieldIn(p.MissingFields, "year_candidate") {
							t.Fatal(f.ID, mode, p.MissingFields, p.FoundFields)
						}
					}
				}
			}
			if !reflect.DeepEqual(counts, map[string]int{"source_building_year": 2, "approximate": 2, "source_year_candidate": 1}) {
				t.Fatal(counts)
			}
			after, err := os.ReadFile(m.unified.filename)
			if calls.Load() != 0 || os.IsNotExist(err) != absent || !reflect.DeepEqual(before, after) {
				t.Fatal("GET mutated durable jobs/provider", calls.Load(), err)
			}
		})
	}
}

func TestMytishchiOfficialFailClosed(t *testing.T) {
	m := openVoloshinoyPack(t)
	base := m.metro["msk"]
	ext := base.mytishchi
	id := "msk-osm-way-1378186969"
	f, ok := m.Feature("msk", id)
	if !ok || len(m.mytishchiOfficialClaims("msk", id)) == 0 {
		t.Fatal(id)
	}
	if (*Map)(nil).mytishchiOfficialClaims("msk", id) != nil || m.mytishchiOfficialClaims("spb", id) != nil || m.mytishchiOfficialClaims("msk", "bad") != nil || (&Map{}).mytishchiOfficialClaims("msk", id) != nil {
		t.Fatal("scope ignored")
	}
	if mytishchiOfficialFeatureClaims("spb", base, f) != nil || mytishchiOfficialFeatureClaims("msk", nil, f) != nil || mytishchiOfficialFeatureClaims("msk", base, nil) != nil {
		t.Fatal("invalid viewport scope")
	}
	for _, mutate := range []func(*Feature){
		func(x *Feature) { x.ID = "bad" },
		func(x *Feature) { x.metroSnapshot = "bad" },
		func(x *Feature) { x.Properties.DistrictID = "bad" },
		func(x *Feature) { x.Properties.Source = "bad" },
		func(x *Feature) { x.Properties.SourceURL = "bad" },
		func(x *Feature) { x.Properties.Address = "bad" },
		func(x *Feature) { x.Properties.Name = "bad" },
		func(x *Feature) { x.Properties.Reported = map[string]Fact{"years": {Value: "2001"}} },
		func(x *Feature) { x.Properties.SiteIdentity = &OSMIdentity{} },
		func(x *Feature) { x.Properties.SiteScope = "site" },
		func(x *Feature) { x.Properties.SiteReported = map[string]Fact{"years": {Value: "2001"}} },
		func(x *Feature) { x.Geometry.Coordinates = json.RawMessage("[[[0,0],[1,0],[0,1],[0,0]]]") },
	} {
		x := *f
		mutate(&x)
		if mytishchiOfficialFeatureClaims("msk", base, &x) != nil {
			t.Fatal("altered contour accepted", x)
		}
	}
	base.mytishchi = nil
	if m.mytishchiOfficialClaims("msk", id) != nil || mytishchiOfficialFeatureClaims("msk", base, f) != nil {
		t.Fatal("missing extension")
	}
	base.mytishchi = ext
	ext.isMytishchi = false
	if m.mytishchiOfficialClaims("msk", id) != nil {
		t.Fatal("wrong locality")
	}
	ext.isMytishchi = true
	snap, sha, count := ext.manifest.Snapshot, ext.manifest.FootprintsSHA256, ext.manifest.Count
	ext.manifest.Snapshot = "bad"
	if m.mytishchiOfficialClaims("msk", id) != nil {
		t.Fatal("snapshot changed")
	}
	ext.manifest.Snapshot = snap
	ext.manifest.FootprintsSHA256 = "bad"
	if m.mytishchiOfficialClaims("msk", id) != nil {
		t.Fatal("footprint changed")
	}
	ext.manifest.FootprintsSHA256 = sha
	entry := ext.manifest.Files["data-000.bin"]
	bad := entry
	bad.SHA256 = "bad"
	ext.manifest.Files["data-000.bin"] = bad
	if m.mytishchiOfficialClaims("msk", id) != nil {
		t.Fatal("pack data changed")
	}
	ext.manifest.Files["data-000.bin"] = entry
	ext.manifest.Count = 0
	if m.mytishchiOfficialClaims("msk", id) != nil {
		t.Fatal("missing contour")
	}
	ext.manifest.Count = count
}

func TestMytishchiOfficialDurableAndProjectionGuards(t *testing.T) {
	m := openVoloshinoyPack(t)
	extra := m.mytishchiOfficialClaims("msk", "msk-osm-way-1378186969")
	old := houses.BuildingFact{Value: "2020", Confidence: "verified"}
	base := map[string]houses.BuildingFact{"years": old, "name": old}
	merged := mergeMytishchiOfficialClaims(base, extra)
	if !reflect.DeepEqual(old, merged["years"]) || !reflect.DeepEqual(old, merged["name"]) || merged["year_candidate"].Value != "2025" {
		t.Fatal(merged)
	}
	estimated := m.mytishchiOfficialClaims("msk", "msk-osm-way-1553590458")
	actual := houses.BuildingFact{Value: "2020", Confidence: "verified"}
	equal := houses.BuildingFact{Value: "2025", Confidence: "source_reported"}
	conflict := houses.BuildingFact{Conflict: true, Confidence: "verified"}
	for _, prior := range []houses.BuildingFact{actual, equal, conflict} {
		base := map[string]houses.BuildingFact{"years": prior, "name": old}
		out := mergeMytishchiOfficialClaims(base, estimated)
		if !reflect.DeepEqual(out["years"], prior) || !reflect.DeepEqual(out["name"], old) {
			t.Fatal("estimate overwrote established year", out)
		}
		if prior.Value == "2025" {
			if out["year_candidate"].Value != "" {
				t.Fatal("duplicated already-known date", out)
			}
		} else {
			if c := out["year_candidate"]; c.Value != "2025" || len(c.Sources) != 1 || c.Sources[0].Precision != "source_year_candidate" || c.Sources[0].IsVerified() {
				t.Fatal("unqualified competing estimate", out)
			}
		}
	}
	candidate := m.mytishchiOfficialClaims("msk", "msk-osm-way-1381515672")
	out := mergeMytishchiOfficialClaims(nil, candidate)
	if out["years"].Value != "" || out["year_candidate"].Value != "2025" {
		t.Fatal("probable match promoted", out)
	}
	// Preserve an existing reviewed candidate rather than silently replacing it.
	prior := houses.BuildingFact{Value: "1990", Confidence: "source_reported"}
	out = mergeMytishchiOfficialClaims(map[string]houses.BuildingFact{"year_candidate": prior}, candidate)
	if !reflect.DeepEqual(out["year_candidate"], prior) {
		t.Fatal("prior candidate changed", out)
	}
	if mergeMytishchiOfficialClaims(nil, nil) != nil {
		t.Fatal("unrelated change")
	}
}

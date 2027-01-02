package citymap

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func TestMytishchiSupplementalFactsExactPack(t *testing.T) {
	dir := t.TempDir()
	makeLocalPack(t, dir, "улица Мира, 10", 1, 37.61, 55.75, mytishchiPhotoSnapshot)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: "../../map-data/mytishchi/mytishchi.geojson.gz", OutputDir: filepath.Join(dir, "mytishchi"), Snapshot: mytishchiPhotoSnapshot, Mytishchi: true}); e != nil {
		t.Fatal(e)
	}
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	if len(mytishchiCityPhotoPins) != 63 || len(mytishchiPhotoPins) != 67 {
		t.Fatal("wrong reviewed count")
	}
	if len(mytishchiSupplementalPins) != 5 {
		t.Fatal("wrong supplemental count")
	}
	seenID, seenAsset, seenURL := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, p := range mytishchiPhotoPins {
		if seenID[p.id] || seenAsset[p.asset] || seenURL[p.originalURL] {
			t.Fatal("duplicated physical ID or asset", p.id)
		}
		seenID[p.id], seenAsset[p.asset], seenURL[p.originalURL] = true, true, true
	}
	for id, pin := range mytishchiSupplementalPins {
		d, ok := m.Detail("msk", id)
		if !ok {
			t.Fatal(id)
		}
		h := d.House.(houses.House)
		p, _ := findMytishchiPhotoPin(id)
		if h.Address != p.address || d.Address != p.address || h.Photo == nil {
			t.Fatal(id, "changed raw address or no photo", d.Address, h.Address, h.Photo)
		}
		if got := d.BuildingFacts["years"]; got.Value != pin.year || pin.year != "" && (got.Confidence != "source_reported" || len(got.Sources) != 1 || got.Sources[0].Precision != pin.precision || got.Sources[0].Source.URL != pin.source.URL || got.Sources[0].IsVerified()) {
			t.Fatal(id, got)
		}
		if got := d.BuildingFacts["address_candidate"]; got.Value != pin.address || pin.address != "" && (len(got.Sources) != 1 || got.Sources[0].Source.URL != pin.source.URL || got.Sources[0].Precision != "source_building_address_candidate" || got.Sources[0].IsVerified()) {
			t.Fatal(id, got)
		}
		// Shared viewport gate; source addresses alone and photos are
		// not meaningful information. Exact four source periods are.
		f, ok := m.Feature("msk", id)
		if !ok {
			t.Fatal(id, "missing feature")
		}
		if got := m.viewportReviewed("msk", f); got != (pin.year != "") {
			t.Fatal(id, "map info wrong", got, pin.year)
		}
		col := FeatureCollection{Features: []Feature{*f}}
		m.markViewportInfo("msk", &col)
		if flag := col.Features[0].Properties.HasMeaningfulInfo; flag == nil || *flag != (pin.year != "") {
			t.Fatal(id, "map filter flag wrong", flag)
		}
		if mytishchiSupplementalFeatureClaims("spb", m.metro["msk"], f) != nil || mytishchiSupplementalFeatureClaims("msk", nil, f) != nil || mytishchiSupplementalFeatureClaims("msk", m.metro["msk"], nil) != nil {
			t.Fatal("invalid viewport scope accepted")
		}
		for _, mutate := range []func(*Feature){
			func(x *Feature) { x.ID = "bad" }, func(x *Feature) { x.metroSnapshot = "bad" }, func(x *Feature) { x.Properties.SourceURL = "bad" },
			func(x *Feature) { x.Properties.SiteReported = map[string]Fact{"years": {Value: "1920"}} },
		} {
			x := *f
			mutate(&x)
			if mytishchiSupplementalFeatureClaims("msk", m.metro["msk"], &x) != nil {
				t.Fatal("altered viewport footprint accepted", id)
			}
		}

	}
	for _, id := range []string{"msk-osm-way-995878021", "msk-osm-way-767953607"} {
		f, ok := m.Feature("msk", id)
		if !ok || mytishchiSupplementalFeatureClaims("msk", m.metro["msk"], f) != nil {
			t.Fatal("alternate contour accepted", id)
		}
	}
	id := "msk-osm-way-143812937"
	if m.mytishchiSupplementalClaims("spb", id) != nil || m.mytishchiSupplementalClaims("msk", "bad") != nil || (*Map)(nil).mytishchiSupplementalClaims("msk", id) != nil || (&Map{}).mytishchiSupplementalClaims("msk", id) != nil {
		t.Fatal("unguarded claims")
	}
	base := m.metro["msk"]
	ext := base.mytishchi
	base.mytishchi = nil
	if m.mytishchiSupplementalClaims("msk", id) != nil {
		t.Fatal("missing extension")
	}
	base.mytishchi = ext
	ext.isMytishchi = false
	if m.mytishchiSupplementalClaims("msk", id) != nil {
		t.Fatal("wrong locality")
	}
	ext.isMytishchi = true
	snap, sha, count := ext.manifest.Snapshot, ext.manifest.FootprintsSHA256, ext.manifest.Count
	ext.manifest.Snapshot = "bad"
	if m.mytishchiSupplementalClaims("msk", id) != nil {
		t.Fatal("snapshot changed")
	}
	ext.manifest.Snapshot = snap
	ext.manifest.FootprintsSHA256 = "bad"
	if m.mytishchiSupplementalClaims("msk", id) != nil {
		t.Fatal("footprint changed")
	}
	ext.manifest.FootprintsSHA256 = sha
	entry := ext.manifest.Files["data-000.bin"]
	changed := entry
	changed.SHA256 = "bad"
	ext.manifest.Files["data-000.bin"] = changed
	if m.mytishchiSupplementalClaims("msk", id) != nil {
		t.Fatal("data changed")
	}
	ext.manifest.Files["data-000.bin"] = entry
	ext.manifest.Count = 0
	if m.mytishchiSupplementalClaims("msk", id) != nil {
		t.Fatal("missing building")
	}
	ext.manifest.Count = count
	// Wrong static footprint pin is fail-closed even on the same extension.
	for i, p := range mytishchiPhotoPins {
		if p.id == id {
			mytishchiPhotoPins[i].geometrySHA256 = "bad"
			if m.mytishchiSupplementalClaims("msk", id) != nil {
				t.Fatal("wrong geometry")
			}
			mytishchiPhotoPins[i] = p
			break
		}
	}
}

func TestMytishchiSupplementalNeverOverwrite(t *testing.T) {
	p := mytishchiSupplementalPins["msk-osm-way-1555328948"]
	no := false
	f := Fact{Value: p.year, Confidence: "source_reported", Verified: &no, CheckedAt: "2027-01-02", Evidence: "mytishchi_supplemental_review", Precision: p.precision, Source: p.source}
	f.Source.Match = "reviewed_exact_subject"
	a := f
	a.Value = p.address
	a.Precision = "source_building_address_candidate"
	extra := map[string][]Fact{"years": {f}, "address_candidate": {a}}
	if mergeMytishchiSupplementalClaims(nil, nil) != nil {
		t.Fatal("empty changes")
	}
	out := mergeMytishchiSupplementalClaims(nil, extra)
	if out["years"].Value != p.year || out["address_candidate"].Value != p.address {
		t.Fatal(out)
	}
	old := houses.BuildingFact{Value: "1948", Confidence: "verified"}
	oldAddress := houses.BuildingFact{Value: "existing address", Confidence: "verified"}
	out = mergeMytishchiSupplementalClaims(map[string]houses.BuildingFact{"years": old, "address": oldAddress}, extra)
	if !reflect.DeepEqual(out["years"], old) || !reflect.DeepEqual(out["address"], oldAddress) || out["year_candidate"].Value != p.year {
		t.Fatal(out)
	}
	// Existing canonical conflict and contextual address are left intact.
	old = houses.BuildingFact{Conflict: true, Confidence: "verified"}
	out = mergeMytishchiSupplementalClaims(map[string]houses.BuildingFact{"years": old, "address_candidate": oldAddress}, extra)
	if !reflect.DeepEqual(out["years"], old) || !reflect.DeepEqual(out["address_candidate"], oldAddress) || out["year_candidate"].Value != p.year {
		t.Fatal(out)
	}
	// Existing legacy candidate without provenance never silently replaced.
	out = mergeMytishchiSupplementalClaims(map[string]houses.BuildingFact{"years": old, "year_candidate": oldAddress}, extra)
	if !reflect.DeepEqual(out["year_candidate"], oldAddress) {
		t.Fatal(out)
	}
	// Existing canonical contextual source retained with additional evidence.
	oldCandidate := f
	oldCandidate.Value = "1950"
	oldCandidate.Source.URL = "https://example.org/years"
	base := houses.BuildBuildingFacts(map[string][]Fact{"year_candidate": {oldCandidate}})
	base["years"] = old
	out = mergeMytishchiSupplementalClaims(base, extra)
	if !out["year_candidate"].Conflict || len(out["year_candidate"].Sources) != 2 {
		t.Fatal(out)
	}
}

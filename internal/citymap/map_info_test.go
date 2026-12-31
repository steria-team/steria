package citymap

import (
	"context"
	"testing"
)

func TestViewportMeaningfulInfoExcludesLabelsSitesAndIncludesExactCache(t *testing.T) {
	m := unifiedMap(t, 3)
	m.SetUnifiedFreeProvider(func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		return ResearchResult{Claims: map[string][]Fact{"style": {uf("Modernism", "https://public.example/style")}}}, nil
	})
	if e := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, false, nil); e != nil {
		t.Fatal(e)
	}
	bounds := Bounds{100, 9.49, 100.01, 9.51}
	r := m.Features("samui", bounds, 18)
	if len(r.Features) != 3 {
		t.Fatal(len(r.Features))
	}
	for _, f := range r.Features {
		if f.Properties.HasMeaningfulInfo == nil || *f.Properties.HasMeaningfulInfo {
			t.Fatal("raw map label counted", f.ID)
		}
	}
	if _, code, e := m.UnifiedEntry("samui", unifiedOne, "", false, nil, nil, nil); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	waitEntry(t, m, unifiedOne, "known", "not_tried")
	r = m.Features("samui", bounds, 18)
	for _, f := range r.Features {
		if f.Properties.HasMeaningfulInfo == nil || *f.Properties.HasMeaningfulInfo != (f.ID == unifiedOne) {
			t.Fatal("wrong canonical signal", f.ID, f.Properties.HasMeaningfulInfo)
		}
	}
	// Site/POI evidence cannot be used as physical building info.
	fake := r.Features[1]
	fake.Properties.SiteReported = map[string]Fact{"style": uf("False style", "https://public.example/site")}
	fake.Properties.HasInfo = true
	x := FeatureCollection{Features: []Feature{fake}}
	m.markViewportInfo("samui", &x)
	if x.Features[0].Properties.HasMeaningfulInfo == nil || *x.Features[0].Properties.HasMeaningfulInfo {
		t.Fatal("site or old flag treated as physical fact")
	}
}

func TestViewportMeaningfulOnlyExactRelevantPersistedClaims(t *testing.T) {
	m := unifiedMap(t, 6)
	if e := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, false, nil); e != nil {
		t.Fatal(e)
	}
	bounds := Bounds{100, 9.49, 100.01, 9.51}
	r := m.Features("samui", bounds, 18)
	if len(r.Features) != 6 {
		t.Fatal(len(r.Features))
	}
	ids := map[string]string{}
	for i := range r.Features {
		f := &r.Features[i]
		id, identity := m.viewportIdentity("samui", f)
		if identity == "" {
			t.Fatal("missing fixture identity", id)
		}
		ids[id] = identity
	}
	relevant := map[string][]Fact{"years": {uf("1920", "https://public.example/exact")}}
	onlyLabels := map[string][]Fact{"name": {uf("Renamed label", "https://public.example/label")}, "address": {uf("22 Road", "https://public.example/label")}}
	one, two, three, four, five, six := "samui-osm-way-1", "samui-osm-way-2", "samui-osm-way-3", "samui-osm-way-4", "samui-osm-way-5", "samui-osm-way-6"
	m.unified.mu.Lock()
	m.unified.db.Free["samui/"+one] = unifiedFreeJob{Identity: ids[one], Claims: relevant}
	m.unified.db.Free["samui/"+two] = unifiedFreeJob{Identity: "stale", Claims: relevant}
	m.unified.db.Free["samui/"+three] = unifiedFreeJob{Identity: ids[three], Claims: onlyLabels}
	m.unified.db.Jobs["samui/"+four] = unifiedJob{Identity: ids[four], Claims: relevant}
	m.unified.db.Jobs["samui/"+five] = unifiedJob{Identity: ids[one], Claims: relevant} // exact other contour, not this one
	m.unified.db.Jobs["samui/"+six] = unifiedJob{Identity: ids[six], Claims: map[string][]Fact{"years": {uf("unknown", "https://public.example/no")}}}
	m.unified.mu.Unlock()
	// Stale, label-only, generic and other-contour facts must never count.
	// A raw site/label and legacy has_info bit remain nonphysical metadata.
	for i := range r.Features {
		if r.Features[i].ID == three {
			r.Features[i].Properties.Reported = map[string]Fact{"address": uf("22 Road", "https://public.example/raw")}
			r.Features[i].Properties.SiteReported = map[string]Fact{"architect": uf("Wrong", "https://public.example/site")}
			r.Features[i].Properties.HasInfo = true
		}
	}
	m.markViewportInfo("samui", &r)
	for _, f := range r.Features {
		want := f.ID == one || f.ID == four
		if f.Properties.HasMeaningfulInfo == nil || *f.Properties.HasMeaningfulInfo != want {
			t.Fatal("wrong exact claim flag", f.ID, want)
		}
	}
	// Even an exact persisted claim must stop contributing when the physical
	// geometry changes. The key still matches; fingerprint must be checked.
	for i := range r.Features {
		if r.Features[i].ID == one {
			f := r.Features[i]
			f.Geometry.Coordinates = []byte(`[100.5,9.5]`)
			stale := FeatureCollection{Features: []Feature{f}}
			m.markViewportInfo("samui", &stale)
			if *stale.Features[0].Properties.HasMeaningfulInfo {
				t.Fatal("stale geometry inherited prior claim")
			}
		}
	}
}

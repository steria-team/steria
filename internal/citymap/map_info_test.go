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

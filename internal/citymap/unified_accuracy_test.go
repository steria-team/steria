package citymap

import (
	"github.com/steria-team/steria/internal/houses"
	"testing"
)

func TestUnifiedAccuracySameJobPreserveBaselineAndHideOnlyUnsupported(t *testing.T) {
	fact := func(value, confidence, precision, path string) Fact {
		return Fact{Value: value, Confidence: confidence, Precision: precision, Source: Source{URL: "https://example.org/" + path}}
	}
	base := houses.BuildBuildingFacts(map[string][]Fact{
		"address":          {fact("Москва, Тверская ул. 10", "map_derived", "", "address")},
		"architect":        {fact("Иванов", "source_reported", "", "dataset")},
		"style":            {fact("Модерн", "ai_found", "source_structured_record", "style")},
		"years":            {fact("около 1910", "ai_found", "source_qualified_period", "year")},
		"purpose":          {fact("Музей", "ai_found", "source_structured_record", "museum"), fact("Школа", "ai_found", "source_structured_record", "school")},
		"original_purpose": {fact("Жилой дом", "verified", "reviewed_public_facts", "verified")},
	})
	d := UnifiedDetail{JobID: "unchanged", Status: "partial", BuildingFacts: base, MissingFields: []string{}, FoundFields: []string{"style", "years", "purpose", "original_purpose"}, Quota: UnifiedQuota{BudgetRemainingMilliRub: 597000}}
	strict := ProjectUnifiedAccuracy(d, "strict")
	balanced := ProjectUnifiedAccuracy(d, "balanced")
	wide := ProjectUnifiedAccuracy(d, "expanded")
	if strict.BuildingFacts["style"].Confidence != "unknown" || strict.BuildingFacts["years"].Confidence != "unknown" || strict.BuildingFacts["purpose"].Confidence != "unknown" || strict.BuildingFacts["architect"].Value != "Иванов" || strict.BuildingFacts["original_purpose"].Value != "Жилой дом" || strict.BuildingFacts["address"].Value == "" || len(strict.FilteredFields) != 3 || len(strict.FoundFields) != 1 {
		t.Fatal(strict)
	}
	if balanced.BuildingFacts["years"].Confidence != "unknown" || balanced.BuildingFacts["style"].Value != "Модерн" || !balanced.BuildingFacts["purpose"].Conflict || len(balanced.FilteredFields) != 1 {
		t.Fatal(balanced)
	}
	if wide.BuildingFacts["years"].Value != "около 1910" || len(wide.FilteredFields) != 0 || !wide.BuildingFacts["purpose"].Conflict {
		t.Fatal(wide)
	}
	for _, got := range []UnifiedDetail{strict, balanced, wide} {
		if got.JobID != d.JobID || got.Quota != d.Quota || got.SearchAvailable || got.Status != d.Status {
			t.Fatal("mode changed admission or cache", got)
		}
	}
	if d.BuildingFacts["years"].Value != "около 1910" {
		t.Fatal("mutated shared cache")
	}
	if _, ok := UnifiedAccuracy("unsafe"); ok {
		t.Fatal("unsupported mode")
	}
}

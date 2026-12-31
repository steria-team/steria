package citymap

import (
	"encoding/json"
	"fmt"
	"github.com/steria-team/steria/internal/houses"
	"strings"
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

func TestUnifiedDiagnosticHostsBoundedNoPathOrPrivateNames(t *testing.T) {
	d := &UnifiedDiagnostics{CandidateResults: 15}
	h := d.AddCandidateURL("https://WWW.MOS.RU/path?raw_query=private#anchor")
	if h == nil || h.Host != "www.mos.ru" {
		t.Fatal(h)
	}
	h.Record("unsafe_url")
	d.AddCandidateURL("https://www.mos.ru/another").Record("pdf")
	for _, u := range []string{"http://127.0.0.1/a", "https://[::1]/", "https://localhost/a", "https://server.local/", "https://server.localdomain/", "https://a.internal/", "https://user:private@public.ru/path", "https://public.ru:443/", "https://bad_host.ru/", "ftp://example.ru/"} {
		if got := d.AddCandidateURL(u); got != nil {
			t.Fatal("private/malformed host retained", u, got)
		}
	}
	for i := 0; i < 13; i++ {
		d.AddCandidateURL(fmt.Sprintf("https://host%d.ru/article", i)).Record("not_approved")
	}
	if got := d.AddCandidateURL("https://last.ru"); got == nil {
		t.Fatal("valid fifteenth host missing")
	}
	// At most 15 distinct names; 16 actual candidates would be rejected by
	// journal validation independently of the bounded collection.
	if got := d.AddCandidateURL("https://extra.ru"); got != nil || len(d.Hosts) != 15 {
		t.Fatal(got, len(d.Hosts))
	}
	if validUnifiedDiagnostics(d) {
		t.Fatal("diagnostic candidate total mismatch")
	}
	d.Hosts = d.Hosts[:14]
	if !validUnifiedDiagnostics(d) {
		t.Fatal(d)
	}
	b, _ := json.Marshal(d)
	for _, bad := range []string{"raw_query", "private#anchor", "/path", "/another", "/article", "127.0.0.1", "localhost", "server.local"} {
		if strings.Contains(string(b), bad) {
			t.Fatal("private or raw candidate retained", bad, string(b))
		}
	}
}

func TestUnifiedReadReasonBounds(t *testing.T) {
	d := &UnifiedDiagnostics{SearchQueries: 1, CandidateResults: 2, PageReads: 2, PolicyDenied: 1, ReadFailed: 1}
	h := d.AddCandidateURL("https://www.mos.ru/private")
	h.Record("policy_denied")
	d.RecordReadReason(h, "robots_disallow")
	h = d.AddCandidateURL("https://www.mos.ru/error")
	h.Record("read_failed")
	d.RecordReadReason(h, "private URL should never be persisted")
	if !validUnifiedDiagnostics(d) || d.ReadReasons["robots_disallow"] != 1 || d.ReadReasons["unknown"] != 1 || h.ReadReasons["unknown"] != 1 {
		t.Fatal(d)
	}
	h.ReadReasons["unknown"] = 2
	if validUnifiedDiagnostics(d) {
		t.Fatal("host reason exceeds total")
	}
	h.ReadReasons["unknown"] = 1
	delete(d.ReadReasons, "unknown")
	if validUnifiedDiagnostics(d) {
		t.Fatal("host reason absent in global map")
	}
	d.ReadReasons["unknown"] = 1
	d.ReadReasons["raw-secret"] = 1
	if validUnifiedDiagnostics(d) {
		t.Fatal("arbitrary diagnostic reason accepted")
	}
}

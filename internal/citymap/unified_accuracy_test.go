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
	if strict.BuildingFacts["style"].Confidence != "unknown" || strict.BuildingFacts["years"].Confidence != "unknown" || strict.BuildingFacts["purpose"].Confidence != "unknown" || strict.BuildingFacts["architect"].Confidence != "unknown" || strict.BuildingFacts["original_purpose"].Value != "Жилой дом" || strict.BuildingFacts["address"].Value == "" || len(strict.FilteredFields) != 4 || len(strict.FoundFields) != 1 {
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

func TestStrictVerifiedOnlyEveryHistoricalAndRegisterField(t *testing.T) {
	fact := func(value, confidence, path string) Fact {
		return Fact{Value: value, Confidence: confidence, Source: Source{URL: "https://example.org/" + path}}
	}
	falseFlag := false
	rejected := fact("Unverified old value", "verified", "old")
	rejected.Verified = &falseFlag
	claims := houses.BuildBuildingFacts(map[string][]Fact{
		"name":             {fact("Navigation name", "map_derived", "name")},
		"address":          {fact("Navigation address", "source_reported", "address")},
		"years":            {fact("1910", "source_reported", "import"), fact("1911", "ai_found", "model")},
		"style":            {fact("Modernism", "verified", "style"), fact("Baroque", "source_reported", "legacy-style")},
		"architect":        {fact("Architect A", "verified", "a"), fact("Architect B", "verified", "b"), fact("Architect C", "ai_found", "c")},
		"purpose":          {fact("Warehouse", "map_derived", "purpose")},
		"original_purpose": {rejected},
		"floors":           {fact("5", "source_reported", "floors")},
		"series":           {fact("A-1", "verified", "series"), fact("B-2", "ai_found", "series2")},
	})
	// A legacy scalar alone never carries usable source evidence.
	claims["purpose"] = houses.BuildingFact{Value: "Old scalar", Confidence: "verified"}
	before := UnifiedDetail{JobID: "fixed", FactsRevision: "source-revision", Status: "partial", SearchAvailable: true, EntryAvailable: true, FreeSearchAvailable: true, Reason: "known cache", BuildingFacts: claims, FoundFields: []string{"years", "style", "purpose", "architect"}, Quota: UnifiedQuota{Owner: true, BudgetRemainingMilliRub: 200000}}
	strict := ProjectUnifiedAccuracy(before, "strict")
	for _, field := range []string{"years", "purpose", "original_purpose", "floors"} {
		f := strict.BuildingFacts[field]
		if f.Value != "" || f.Confidence != "unknown" || f.Conflict || len(f.Sources) != 0 || !fieldIn(strict.FilteredFields, field) {
			t.Fatal("unverified field visible", field, f, strict.FilteredFields)
		}
	}
	for _, field := range []string{"name", "address"} {
		if strict.BuildingFacts[field].Value != before.BuildingFacts[field].Value || fieldIn(strict.FilteredFields, field) {
			t.Fatal("navigation identity hidden", field, strict)
		}
	}
	if f := strict.BuildingFacts["style"]; f.Value != "Modernism" || f.Confidence != "verified" || f.Conflict || len(f.Sources) != 1 || fieldIn(strict.FilteredFields, "style") {
		t.Fatal("verified style lost", f)
	}
	if f := strict.BuildingFacts["series"]; f.Value != "A-1" || f.Confidence != "verified" || f.Conflict || len(f.Sources) != 1 {
		t.Fatal("verified registry lost", f)
	}
	if f := strict.BuildingFacts["architect"]; !f.Conflict || f.Value != "" || f.Confidence != "conflict" || len(f.Sources) != 2 {
		t.Fatal("verified-only contradiction lost", f)
	}
	for field, f := range strict.BuildingFacts {
		if field == "name" || field == "address" {
			continue
		}
		for _, s := range f.Sources {
			if s.Confidence != "verified" || !s.IsVerified() {
				t.Fatal("nonverified source retained", field, s)
			}
		}
	}
	if strict.JobID != before.JobID || strict.FactsRevision != before.FactsRevision || strict.Status != before.Status || strict.SearchAvailable != before.SearchAvailable || strict.EntryAvailable != before.EntryAvailable || strict.FreeSearchAvailable != before.FreeSearchAvailable || strict.Quota != before.Quota || strict.Reason != before.Reason {
		t.Fatal("presentation changed persisted state/admission", strict)
	}
	if fieldIn(strict.MissingFields, "floors") || fieldIn(strict.MissingFields, "series") || fieldIn(strict.MissingFields, "architect") || fieldIn(strict.FoundFields, "years") || fieldIn(strict.FoundFields, "purpose") {
		t.Fatal("search target scope changed", strict)
	}
	// Expanded and balanced read the original accepted evidence, never the
	// strict projection. Toggling cannot discard a conflicting stored source.
	wide := ProjectUnifiedAccuracy(before, "expanded")
	if b, _ := json.Marshal(before.BuildingFacts); string(b) != mustPrecisionJSON(t, wide.BuildingFacts) {
		t.Fatal("expanded changed stored facts")
	}
	if !wide.BuildingFacts["style"].Conflict || wide.BuildingFacts["floors"].Value != "5" || len(wide.BuildingFacts["architect"].Sources) != 3 {
		t.Fatal(wide)
	}
}
func mustPrecisionJSON(t *testing.T, v any) string {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

// Strict accuracy keeps the old catalogue of Petersburg, which the owner
// counts as verified, and still hides the same source in another city.
func TestStrictKeepsPetersburgCatalogue(t *testing.T) {
	years, style, architect := "1902-1904", "Модерн", "Сюзор П. Ю."
	h := houses.House{Name: "Дом Зингера", Address: "Невский пр., 28", Years: &years, Style: &style, Architect: &architect}
	got := ProjectUnifiedAccuracy(UnifiedDetail{BuildingFacts: houses.LegacyBuildingFacts(h)}, "strict")
	for field, want := range map[string]string{"years": years, "style": style, "architect": architect} {
		if f := got.BuildingFacts[field]; f.Value != want || f.Confidence != "verified" || fieldIn(got.FilteredFields, field) {
			t.Fatal(field, f, got.FilteredFields)
		}
	}
	imported := houses.BuildBuildingFacts(map[string][]Fact{"years": {{Value: years, Confidence: "source_reported", Source: Source{URL: "https://kontikimaps.ru/how-old/cities250/datasets/"}}}})
	if f := ProjectUnifiedAccuracy(UnifiedDetail{BuildingFacts: imported}, "strict").BuildingFacts["years"]; f.Value != "" {
		t.Fatal("imported year of another city shown as verified", f)
	}
}

package citymap

import (
	"context"
	"testing"
	"time"
)

// A search that an older server finished without a year can be made once more,
// only by the owner's button, and keeps its earlier facts and its ledger.
func TestUnifiedOldSearchWithoutYearCanBeRepeatedOnce(t *testing.T) {
	m, calls := unifiedMap(t, 2), 0
	answer := map[string][]Fact{"architect": {uf("Architect One", "https://public.example/1")}}
	fn := func(ctx context.Context, r ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls++
		finish, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488)
		if e != nil {
			return ResearchResult{}, e
		}
		return ResearchResult{Claims: answer}, finish(UnifiedCallOutcome{HTTPStatus: 200})
	}
	dir := t.TempDir()
	if e := m.EnableUnifiedResearch(dir, 5, 100, 600000, true, fn); e != nil {
		t.Fatal(e)
	}
	key := "samui/" + unifiedOne
	wait := func(done func(unifiedJob) bool) unifiedJob {
		for range 3000 {
			m.unified.mu.Lock()
			j := m.unified.db.Jobs[key]
			m.unified.mu.Unlock()
			if j.Stage == "" && done(j) {
				return j
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("no result")
		return unifiedJob{}
	}
	start := func(owner bool) int {
		_, code, e := m.UnifiedStart("samui", unifiedOne, "u", owner, nil, nil)
		if e != nil {
			t.Fatal(e)
		}
		return code
	}
	if start(true) != 202 {
		t.Fatal("no first search")
	}
	first := wait(func(j unifiedJob) bool { return j.Status == "partial" })
	if start(true) != 200 || calls != 1 {
		t.Fatal("a search of this revision was repeated")
	}
	first.Revision = 0
	m.unified.mu.Lock()
	m.unified.db.Jobs[key] = first
	m.unified.mu.Unlock()
	if d, _ := m.UnifiedRead("samui", unifiedOne, "u", true, nil, nil); d.Status != "not_tried" || !d.SearchAvailable || d.EntryAvailable || d.BuildingFacts["architect"].Value != "Architect One" {
		t.Fatalf("%+v", d)
	}
	if d, _ := m.UnifiedRead("samui", unifiedOne, "u", false, nil, nil); d.Status != "partial" || d.SearchAvailable {
		t.Fatalf("a visitor may repeat: %+v", d)
	}
	if _, code, _ := m.UnifiedEntry("samui", unifiedOne, "u", true, nil, nil, nil); code != 200 || calls != 1 {
		t.Fatal("opening the card repeated the search")
	}
	answer = map[string][]Fact{"years": {uf("1966", "https://public.example/2")}}
	if start(true) != 202 {
		t.Fatal("no second search")
	}
	second := wait(func(j unifiedJob) bool { return j.ID != first.ID && j.Status == "partial" })
	if second.Claims["years"][0].Value != "1966" || second.Claims["architect"][0].Value != "Architect One" || calls != 2 {
		t.Fatalf("%+v", second)
	}
	if u, _ := m.UnifiedUsage("", 0, 10); u.CallCount != 2 || u.JobReservedMilliRub != 6000 {
		t.Fatalf("the ledger lost a search: %+v", u)
	}
	first.Status, first.Claims = "unknown", nil
	if supersededUnifiedJob(unifiedTarget{key: key, identity: first.Identity}, first, true) {
		t.Fatal("an unknown outcome may be replayed")
	}
	// The archived record is valid after a restart.
	m.Close()
	again := unifiedMap(t, 2)
	if e := again.EnableUnifiedResearch(dir, 5, 100, 600000, true, fn); e != nil {
		t.Fatal(e)
	}
	if d, _ := again.UnifiedRead("samui", unifiedOne, "u", true, nil, nil); d.BuildingFacts["years"].Value != "1966" || d.SearchAvailable {
		t.Fatalf("%+v", d)
	}
}

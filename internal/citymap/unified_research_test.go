package citymap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

const unifiedOne = "samui-osm-way-1"

func unifiedMap(t *testing.T, n int) *Map {
	t.Helper()
	dir := t.TempDir()
	var features []any
	for i := 1; i <= n; i++ {
		features = append(features, map[string]any{"type": "Feature", "id": fmt.Sprintf("samui-osm-way-%d", i), "geometry": map[string]any{"type": "Point", "coordinates": []float64{100 + float64(i)/1000, 9.5}}, "properties": map[string]any{"name": fmt.Sprintf("Test Pavilion %d", i), "address": fmt.Sprintf("%d Shore Road", i+20), "source": "OpenStreetMap", "source_url": fmt.Sprintf("https://www.openstreetmap.org/way/%d", i)}})
	}
	raw, _ := json.Marshal(map[string]any{"type": "FeatureCollection", "features": features})
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	m, e := Load(dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(m.Close)
	return m
}
func uf(v, source string) Fact {
	return Fact{Value: v, Source: Source{URL: source}, Confidence: "source_reported", CheckedAt: "2026-12-31"}
}
func unifiedWait(t *testing.T, m *Map, id, status string) UnifiedDetail {
	t.Helper()
	deadline := time.Now().Add(time.Second * 3)
	for {
		out, ok := m.UnifiedRead("samui", id, "reader", false, nil, nil)
		if ok && out.Status == status {
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("want %s, got %+v", status, out)
		}
		time.Sleep(time.Millisecond)
	}
}
func TestUnifiedFreeFirstAndDedup(t *testing.T) {
	dir := t.TempDir()
	m := unifiedMap(t, 3)
	m.SetUnifiedFreeClaims(func(city, id string) map[string][]Fact {
		if id != unifiedOne {
			return nil
		}
		return map[string][]Fact{"years": {uf("1920", "https://www.wikidata.org/wiki/Q1")}}
	})
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	fn := func(ctx context.Context, r ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls.Add(1)
		if fieldIn(r.UnifiedFields, "years") || !fieldIn(r.UnifiedFields, "architect") {
			t.Errorf("wrong missing fields %v", r.UnifiedFields)
		}
		stage("searching_web")
		finish, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488)
		if e != nil {
			return ResearchResult{}, e
		}
		close(started)
		<-release
		if e = finish(UnifiedCallOutcome{HTTPStatus: 200}); e != nil {
			return ResearchResult{}, e
		}
		return ResearchResult{Claims: map[string][]Fact{"years": {uf("2000", "https://bad.example/1")}, "architect": {uf("Architect One", "https://public.example/1"), uf("Architect Two", "https://public.example/2")}, "style": {uf("Modernism", "https://public.example/1")}}}, nil
	}
	if e := m.EnableUnifiedResearch(dir, 5, 100, 600000, true, fn); e != nil {
		t.Fatal(e)
	}
	before, ok := m.UnifiedRead("samui", unifiedOne, "", false, nil, nil)
	if !ok || before.BuildingFacts["years"].Value != "1920" || !before.SearchAvailable || before.Reason != "auth_required" || calls.Load() != 0 || before.Quota.BudgetRemainingMilliRub != 600000 {
		t.Fatal(before)
	}
	d, code, e := m.UnifiedStart("samui", unifiedOne, "u", false, nil, nil)
	if e != nil || code != 202 {
		t.Fatal(d, code, e)
	}
	<-started
	dup, code, e := m.UnifiedStart("samui", unifiedOne, "other", false, nil, nil)
	if e != nil || code != 202 || dup.JobID != d.JobID || calls.Load() != 1 {
		t.Fatal(dup, code, e)
	}
	close(release)
	got := unifiedWait(t, m, unifiedOne, "partial")
	if got.BuildingFacts["years"].Value != "1920" || !got.BuildingFacts["architect"].Conflict || got.BuildingFacts["architect"].Confidence != "conflict" || got.BuildingFacts["style"].Confidence != "ai_found" || got.Quota.BudgetRemainingMilliRub != 597000 {
		t.Fatal(got)
	}
	if _, code, e := m.UnifiedStart("samui", unifiedOne, "other", false, nil, nil); e != nil || code != 200 || calls.Load() != 1 {
		t.Fatal(code, e, calls.Load())
	}
	// Same canonical result survives restart and is shared with other readers.
	m.Close()
	m2 := unifiedMap(t, 3)
	m2.SetUnifiedFreeClaims(m.unifiedFreeClaims)
	if e = m2.EnableUnifiedResearch(dir, 5, 100, 600000, true, fn); e != nil {
		t.Fatal(e)
	}
	reopened := unifiedWait(t, m2, unifiedOne, "partial")
	if reopened.JobID != got.JobID || reopened.BuildingFacts["style"].Value != got.BuildingFacts["style"].Value || calls.Load() != 1 || got.SearchedAt == nil || reopened.SearchedAt == nil || !got.SearchedAt.Equal(*reopened.SearchedAt) {
		t.Fatal(reopened)
	}
	raw, e := os.ReadFile(filepath.Join(dir, "unified-research-v1.json"))
	if e != nil {
		t.Fatal(e)
	}
	var db unifiedJournal
	if json.Unmarshal(raw, &db) != nil {
		t.Fatal("invalid journal")
	}
	j := db.Jobs["samui/"+unifiedOne]
	if len(j.Calls) != 1 || j.Calls[0].Outcome != "observed" || j.Calls[0].ReservedMilliRub != 488 || j.UserHash == "u" {
		t.Fatal(j)
	}
}
func TestUnifiedAllKnownAndDisabledNeverSpend(t *testing.T) {
	m := unifiedMap(t, 2)
	m.SetUnifiedFreeClaims(func(city, id string) map[string][]Fact {
		result := map[string][]Fact{}
		if id == unifiedOne {
			for _, k := range unifiedFields {
				result[k] = []Fact{uf("Known "+k, "https://public.example/a")}
			}
		}
		return result
	})
	if e := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, false, nil); e != nil {
		t.Fatal(e)
	}
	d, code, e := m.UnifiedStart("samui", unifiedOne, "u", false, nil, nil)
	if e != nil || code != 200 || d.Reason != "all_known" || len(d.MissingFields) != 0 || len(m.unified.db.Jobs) != 0 {
		t.Fatal(d, code, e)
	}
	d, code, e = m.UnifiedStart("samui", "samui-osm-way-2", "u", false, nil, nil)
	if e != nil || code != 409 || d.Reason != "disabled" || len(m.unified.db.Jobs) != 0 {
		t.Fatal(d, code, e)
	}
}
func TestUnifiedTerminalOutcomesAndQuotas(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		provider UnifiedProvider
		status   string
	}{
		{"empty", func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
			return ResearchResult{}, nil
		}, "not_found"},
		{"error", func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
			return ResearchResult{}, errors.New("mock failure")
		}, "failed"},
		{"unknown", func(ctx context.Context, _ ResearchRequest, _ func(string)) (ResearchResult, error) {
			done, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488)
			if e != nil {
				return ResearchResult{}, e
			}
			return ResearchResult{}, done(UnifiedCallOutcome{Unknown: true})
		}, "unknown"},
		{"full", func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
			r := ResearchResult{Facts: map[string]Fact{}}
			for _, f := range unifiedFields {
				r.Facts[f] = uf(f, "https://public.example/a")
			}
			return r, nil
		}, "known"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			m := unifiedMap(t, 4)
			var calls atomic.Int32
			fn := func(ctx context.Context, r ResearchRequest, s func(string)) (ResearchResult, error) {
				calls.Add(1)
				return scenario.provider(ctx, r, s)
			}
			if e := m.EnableUnifiedResearch(t.TempDir(), 1, 1, 6000, true, fn); e != nil {
				t.Fatal(e)
			}
			if d, c, e := m.UnifiedStart("samui", unifiedOne, "", false, nil, nil); e != nil || c != 401 {
				t.Fatal(d, c, e)
			}
			if _, c, e := m.UnifiedStart("samui", unifiedOne, "user", false, nil, nil); e != nil || c != 202 {
				t.Fatal(c, e)
			}
			unifiedWait(t, m, unifiedOne, scenario.status)
			if _, c, e := m.UnifiedStart("samui", unifiedOne, "user", false, nil, nil); e != nil || c != 200 || calls.Load() != 1 {
				t.Fatal(c, e, calls.Load())
			}
			if d, c, e := m.UnifiedStart("samui", "samui-osm-way-2", "user", false, nil, nil); e != nil || c != 429 || d.Reason != "quota_exhausted" {
				t.Fatal(d, c, e)
			}
			if d, c, e := m.UnifiedStart("samui", "samui-osm-way-2", "other", false, nil, nil); e != nil || c != 429 || d.Reason != "quota_exhausted" {
				t.Fatal(d, c, e)
			}
			if _, c, e := m.UnifiedStart("samui", "samui-osm-way-2", "owner", true, nil, nil); e != nil || c != 202 {
				t.Fatal(c, e)
			}
			unifiedWait(t, m, "samui-osm-way-2", scenario.status)
			if d, c, e := m.UnifiedStart("samui", "samui-osm-way-3", "owner", true, nil, nil); e != nil || c != 429 || d.Reason != "budget_exhausted" {
				t.Fatal(d, c, e)
			}
		})
	}
}
func TestUnifiedInterruptedNeverReplays(t *testing.T) {
	m := unifiedMap(t, 1)
	dir := t.TempDir()
	target, ok := m.unifiedTarget("samui", unifiedOne, nil, nil)
	if !ok || target.reason != "" {
		t.Fatal(target)
	}
	id := "00112233445566778899aabbccddeeff"
	now := time.Now().UTC()
	initial := unifiedJournal{Version: 1, Jobs: map[string]unifiedJob{target.key: {ID: id, Identity: target.identity, Day: now.Format(time.DateOnly), UserHash: hashUnified("user"), ReserveMilliRub: 3000, Status: "running", Missing: unifiedFields, Calls: []UnifiedCall{{ID: id + "/1", Operation: "direct_web", TariffVersion: unifiedTariffVersion, ReservedMilliRub: 488, ReservedAt: now, Outcome: "reserved"}}}}}
	b, _ := json.Marshal(initial)
	if e := os.WriteFile(filepath.Join(dir, "unified-research-v1.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
	if e := m.EnableUnifiedResearch(dir, 5, 100, 600000, true, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) { panic("replay") }); e != nil {
		t.Fatal(e)
	}
	d, c, e := m.UnifiedStart("samui", unifiedOne, "user", false, nil, nil)
	if e != nil || c != 200 || d.Status != "unknown" || d.Reason != "unknown_outcome" || d.Quota.BudgetRemainingMilliRub != 597000 {
		t.Fatal(d, c, e)
	}
}
func TestUnifiedStorageFailureBeforeAdmission(t *testing.T) {
	m := unifiedMap(t, 1)
	dir := t.TempDir()
	if e := m.EnableUnifiedResearch(dir, 5, 100, 600000, true, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		panic("sent after storage failure")
	}); e != nil {
		t.Fatal(e)
	}
	m.unified.filename = dir
	if _, c, e := m.UnifiedStart("samui", unifiedOne, "user", false, nil, nil); e == nil || c != 503 {
		t.Fatal(c, e)
	}
	if !m.unified.broken {
		t.Fatal("must fail closed")
	}
}
func TestUnifiedMeterMaxAndUnknown(t *testing.T) {
	m := unifiedMap(t, 1)
	fn := func(ctx context.Context, _ ResearchRequest, _ func(string)) (ResearchResult, error) {
		for range 3 {
			fin, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488)
			if e != nil {
				return ResearchResult{}, e
			}
			if e = fin(UnifiedCallOutcome{HTTPStatus: 200}); e != nil {
				return ResearchResult{}, e
			}
		}
		if _, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488); e == nil {
			t.Error("fourth web call allowed")
		}
		fin, e := ReserveUnifiedProviderCall(ctx, "flash_extract", 1300)
		if e != nil {
			return ResearchResult{}, e
		}
		in, out := 10000, 1500
		if e = fin(UnifiedCallOutcome{HTTPStatus: 200, InputTokens: &in, OutputTokens: &out}); e != nil {
			return ResearchResult{}, e
		}
		if _, e := ReserveUnifiedProviderCall(ctx, "flash_extract", 1300); e == nil {
			t.Error("second extraction allowed")
		}
		return ResearchResult{}, nil
	}
	if e := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, true, fn); e != nil {
		t.Fatal(e)
	}
	if _, c, e := m.UnifiedStart("samui", unifiedOne, "user", false, nil, nil); e != nil || c != 202 {
		t.Fatal(c, e)
	}
	unifiedWait(t, m, unifiedOne, "not_found")
	m.unified.mu.Lock()
	defer m.unified.mu.Unlock()
	calls := m.unified.db.Jobs["samui/"+unifiedOne].Calls
	if len(calls) != 4 || calls[3].EstimatedMilliRub == nil || *calls[3].EstimatedMilliRub != 1300 {
		t.Fatal(calls)
	}
}

func TestUnifiedStoreSingleOwner(t *testing.T) {
	dir := t.TempDir()
	m, n := unifiedMap(t, 1), unifiedMap(t, 1)
	if e := m.EnableUnifiedResearch(dir, 5, 100, 600000, false, nil); e != nil {
		t.Fatal(e)
	}
	if e := n.EnableUnifiedResearch(dir, 5, 100, 600000, false, nil); e == nil {
		t.Fatal("second owner acquired same journal")
	}
	m.Close()
	if e := n.EnableUnifiedResearch(dir, 5, 100, 600000, false, nil); e != nil {
		t.Fatal(e)
	}
}

func TestUnifiedUTCResetAndNoDispatchAfterDayChange(t *testing.T) {
	m := unifiedMap(t, 3)
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 31, 23, 59, 58, 0, time.UTC).Unix())
	provider := func(ctx context.Context, _ ResearchRequest, _ func(string)) (ResearchResult, error) {
		clock.Store(time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC).Unix())
		if _, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488); e == nil {
			t.Error("late call used prior-day reservation")
		}
		return ResearchResult{}, errors.New("day changed")
	}
	if e := m.EnableUnifiedResearch(t.TempDir(), 1, 1, 3000, true, provider); e != nil {
		t.Fatal(e)
	}
	m.unified.now = func() time.Time { return time.Unix(clock.Load(), 0) }
	if _, c, e := m.UnifiedStart("samui", unifiedOne, "user", false, nil, nil); e != nil || c != 202 {
		t.Fatal(c, e)
	}
	unifiedWait(t, m, unifiedOne, "failed")
	d, _ := m.UnifiedRead("samui", "samui-osm-way-2", "user", false, nil, nil)
	if !d.SearchAvailable || d.Quota.Remaining != 1 || d.Quota.GlobalRemaining != 1 || d.Quota.BudgetRemainingMilliRub != 3000 {
		t.Fatal(d)
	}
	prev, ok := m.UnifiedUsage("2026-12-31", 0, 10)
	if !ok || prev.CallCount != 0 || prev.JobReservedMilliRub != 3000 {
		t.Fatal(prev)
	}
}

func TestUnifiedCommonLedgerReadiness(t *testing.T) {
	m := unifiedMap(t, 1)
	var ready atomic.Bool
	var called atomic.Int32
	m.SetUnifiedPaidReady(ready.Load)
	if err := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, true, func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		called.Add(1)
		return ResearchResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	d, ok := m.UnifiedRead("samui", unifiedOne, "user", false, nil, nil)
	if !ok || d.SearchAvailable || d.Reason != "storage_unavailable" {
		t.Fatal(d)
	}
	if d, status, err := m.UnifiedStart("samui", unifiedOne, "user", false, nil, nil); status != 409 || err != nil || d.Reason != "storage_unavailable" || called.Load() != 0 {
		t.Fatal(status, d, err, called.Load())
	}
	usage, _ := m.UnifiedUsage("", 0, 100)
	if usage.JobReservedMilliRub != 0 || usage.Enabled {
		t.Fatal(usage)
	}
	ready.Store(true)
	d, ok = m.UnifiedRead("samui", unifiedOne, "user", false, nil, nil)
	if !ok || !d.SearchAvailable || called.Load() != 0 {
		t.Fatal(d)
	}
	if _, status, err := m.UnifiedStart("samui", unifiedOne, "user", false, nil, nil); err != nil || status != 202 {
		t.Fatal(status, err)
	}
	unifiedWait(t, m, unifiedOne, "not_found")
	if called.Load() != 1 {
		t.Fatal(called.Load())
	}
}

func TestUnifiedNYCExactOTIAndPreservesLPC(t *testing.T) {
	m := nycFixture(t)
	var providerCalls atomic.Int32
	if err := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, true, func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		providerCalls.Add(1)
		if req.City != "nyc" || req.ID != "nyc-oti-778052" || len(req.UnifiedFields) != 1 || req.UnifiedFields[0] != "purpose" {
			t.Error("wrong OTI identity or overwritten LPC facts", req.ID, req.UnifiedFields)
		}
		return ResearchResult{Claims: map[string][]Fact{"purpose": {uf("Office", "https://public.example/empire")}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range m.Cities() {
		if c.ID == "nyc" && !c.BuildingResearchEnabled {
			t.Fatal("unified city capability missing")
		}
	}
	const unknown = "nyc-oti-504294"
	if d, ok := m.UnifiedRead("nyc", unknown, "user", false, nil, nil); !ok || d.ID != unknown || !fieldIn(d.MissingFields, "architect") || d.BuildingFacts["years"].Value != "" || providerCalls.Load() != 0 {
		t.Fatal("unknown physical NYC building misrepresented", d)
	}
	for _, tc := range []struct{ city, id string }{{"spb", unknown}, {"nyc", "nyc-osm-way-504294"}} {
		if d, ok := m.UnifiedRead(tc.city, tc.id, "user", false, nil, nil); ok {
			t.Fatal("cross-city/non-OTI alias accepted", d)
		}
	}
	if d, ok := m.UnifiedRead("nyc", "nyc-oti-397738", "user", false, nil, nil); !ok || d.SearchAvailable {
		t.Fatal("rear/ambiguous address permitted paid search", d)
	}
	id := "nyc-oti-778052"
	d, ok := m.UnifiedRead("nyc", id, "user", false, nil, nil)
	if !ok || !d.SearchAvailable || len(d.MissingFields) != 1 || !fieldIn(d.MissingFields, "purpose") || d.BuildingFacts["years"].Value != "1929 - 1931" || d.BuildingFacts["style"].Confidence != "source_reported" || d.BuildingFacts["original_purpose"].Value != "Commercial, offices" {
		t.Fatal(d)
	}
	if _, code, err := m.UnifiedStart("nyc", id, "user", false, nil, nil); err != nil || code != 202 {
		t.Fatal(code, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		out, _ := m.UnifiedRead("nyc", id, "user", false, nil, nil)
		if out.Status == "known" {
			if out.BuildingFacts["purpose"].Confidence != "ai_found" || out.BuildingFacts["original_purpose"].Value != "Commercial, offices" {
				t.Fatal(out)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(out)
		}
		time.Sleep(time.Millisecond)
	}
	ordinary, ok := m.Detail("nyc", id)
	if !ok || ordinary.BuildingFacts["purpose"].Confidence != "ai_found" || ordinary.BuildingFacts["years"].Value != "1929 - 1931" || providerCalls.Load() != 1 {
		t.Fatal(ordinary.BuildingFacts, providerCalls.Load())
	}
}

func TestUnifiedSearchedAtOnlyExactCompletedJob(t *testing.T) {
	m := unifiedMap(t, 1)
	if err := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, false, nil); err != nil {
		t.Fatal(err)
	}
	target, ok := m.unifiedTarget("samui", unifiedOne, nil, nil)
	if !ok || target.identity == "" {
		t.Fatal(target)
	}
	at := time.Date(2027, 1, 1, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct {
		name, status string
		at           time.Time
		identity     string
		revision     int
		owner, want  bool
	}{
		{"not tried", "", at, target.identity, unifiedSearchRevision, false, false},
		{"queued", "queued", at, target.identity, unifiedSearchRevision, false, false},
		{"running", "running", at, target.identity, unifiedSearchRevision, false, false},
		{"known", "known", at, target.identity, unifiedSearchRevision, false, true},
		{"partial", "partial", at, target.identity, unifiedSearchRevision, false, true},
		{"not found", "not_found", at, target.identity, unifiedSearchRevision, false, true},
		{"failed", "failed", at, target.identity, unifiedSearchRevision, false, false},
		{"unknown", "unknown", at, target.identity, unifiedSearchRevision, false, false},
		{"old zero date", "partial", time.Time{}, target.identity, unifiedSearchRevision, false, false},
		{"wrong identity", "known", at, "stale", unifiedSearchRevision, false, false},
		{"explicit new search eligible after improvement", "not_found", at, target.identity, unifiedSearchRevision - 1, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m.unified.mu.Lock()
			if tc.status == "" {
				delete(m.unified.db.Jobs, target.key)
			} else {
				m.unified.db.Jobs[target.key] = unifiedJob{ID: "fixed-job", Status: tc.status, At: tc.at, Identity: tc.identity, Revision: tc.revision}
			}
			m.unified.mu.Unlock()
			d, ok := m.UnifiedRead("samui", unifiedOne, "reader", tc.owner, nil, nil)
			if !ok || (d.SearchedAt != nil) != tc.want {
				t.Fatal(d)
			}
			for _, mode := range []string{"strict", "balanced", "expanded"} {
				raw, err := json.Marshal(ProjectUnifiedAccuracy(d, mode))
				if err != nil {
					t.Fatal(err)
				}
				var payload map[string]any
				if err = json.Unmarshal(raw, &payload); err != nil {
					t.Fatal(err)
				}
				if tc.want {
					if payload["searched_at"] != at.Format(time.RFC3339) {
						t.Fatal(string(raw))
					}
				} else {
					if _, exists := payload["searched_at"]; exists {
						t.Fatal(string(raw))
					}
				}
			}
		})
	}
}

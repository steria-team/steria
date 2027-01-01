package citymap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tracedMap(t *testing.T, provider UnifiedProvider) (*Map, string) {
	t.Helper()
	m := unifiedMap(t, 3)
	dir := t.TempDir()
	if e := m.EnableFullResearch(dir, 10, 3, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		return ResearchResult{}, errors.New("unused")
	}); e != nil {
		t.Fatal(e)
	}
	if e := m.EnableUnifiedResearch(dir, 5, 100, 600000, true, provider); e != nil {
		t.Fatal(e)
	}
	return m, dir
}

func waitTrace(t *testing.T, m *Map, id string) TraceRun {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		page, ok := m.TraceList("samui", id, 0, 10)
		if !ok || len(page.Runs) == 0 || page.Runs[0].FinishedAt == nil {
			continue
		}
		run, ok := m.TraceDetail("samui", id, page.Runs[0].RunID)
		if !ok {
			t.Fatal("listed run has no detail")
		}
		return run
	}
	t.Fatal("no finished trace")
	return TraceRun{}
}

func TestUnifiedSearchWritesOwnerTrace(t *testing.T) {
	const id = "samui-osm-way-1"
	m, dir := tracedMap(t, func(ctx context.Context, r ResearchRequest, stage func(string)) (ResearchResult, error) {
		stage("searching_web")
		done, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488)
		if e != nil {
			return ResearchResult{}, e
		}
		if e = done(UnifiedCallOutcome{HTTPStatus: 200}); e != nil {
			return ResearchResult{}, e
		}
		r.Trace.Retrieval(TraceRetrieval{Language: "ru", Query: "дом 21", Status: "completed", Results: []TraceRetrievalResult{
			{URL: "https://a.example.org/x", Title: "Дом 21", Decision: "selected", Reason: "source_evidence_selected", Fields: []string{"years", "made_up"}},
			{URL: "https://b.example.org/y", Decision: "rejected", Reason: "robots_disallow"}}})
		stage("reading_sources")
		return ResearchResult{Claims: map[string][]Fact{"years": {uf("1901", "https://a.example.org/x"), uf("1905", "https://b.example.org/y")}}}, nil
	})
	if _, code, e := m.UnifiedStart("samui", id, "reader", false, nil, nil); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	run := waitTrace(t, m, id)
	if run.ResearchAlgorithm != "unified" || run.UnifiedMode != "manual" || run.Reconstructed || run.Status != "partial" ||
		run.TargetAddress != "21 Shore Road" || len(run.RequestedFields) != len(unifiedFields) {
		t.Fatalf("summary: %+v", run)
	}
	stages := []string{}
	for _, e := range run.Events {
		stages = append(stages, e.Stage)
	}
	if got := strings.Join(stages, ","); got != "queued,identification,searching_web,reading_sources,saving,done" {
		t.Fatal(got)
	}
	if len(run.Calls) != 1 || run.Calls[0].EstimatedMilliRub == nil || *run.Calls[0].EstimatedMilliRub != 488 {
		t.Fatalf("calls: %+v", run.Calls)
	}
	rows := run.Retrieval[0].Results
	if len(rows) != 2 || len(rows[0].Fields) != 1 || rows[0].Title != "Дом 21" || rows[1].Reason != "robots_disallow" {
		t.Fatalf("results: %+v", rows)
	}
	if len(run.Facts) != 2 || run.Facts[0].Reason != "conflicting_ai_found_facts" || run.SavedFacts["years"].Value == "" {
		t.Fatalf("facts: %+v %+v", run.Facts, run.SavedFacts)
	}

	// The journal still tells about the search when its trace is gone.
	if e := os.Remove(filepath.Join(dir, "research-traces", run.RunID+".json")); e != nil {
		t.Fatal(e)
	}
	m.research.traces.mu.Lock()
	delete(m.research.traces.runs, run.RunID)
	m.research.traces.mu.Unlock()
	again := waitTrace(t, m, id)
	if !again.Reconstructed || again.RunID != run.JobID || len(again.Events) != 0 || len(again.Calls) != 1 || len(again.Facts) != 2 || again.TargetAddress != "21 Shore Road" {
		t.Fatalf("rebuilt: %+v", again)
	}
	if page, _ := m.TraceList("samui", "samui-osm-way-2", 0, 10); page.Total != 0 {
		t.Fatal("a neighbour got the history", page)
	}
}

func TestUnifiedTraceKeepsFailure(t *testing.T) {
	m, _ := tracedMap(t, func(_ context.Context, _ ResearchRequest, stage func(string)) (ResearchResult, error) {
		stage("searching_web")
		return ResearchResult{}, errors.New("private transport text")
	})
	if _, code, e := m.UnifiedStart("samui", "samui-osm-way-2", "reader", false, nil, nil); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	run := waitTrace(t, m, "samui-osm-way-2")
	if run.Status != "failed" || len(run.Errors) != 1 || run.Errors[0].Code != "research_failed" || run.Errors[0].Stage != "searching_web" {
		t.Fatalf("%+v", run)
	}
}

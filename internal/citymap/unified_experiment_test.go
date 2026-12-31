package citymap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func experimentMap(t *testing.T, pack, journal string, provider UnifiedProvider) *Map {
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = m.EnableMetropolises(pack); e != nil {
		t.Fatal(e)
	}
	if e = m.EnableUnifiedResearch(journal, 10, 100, 600000, true, provider); e != nil {
		t.Fatal(e)
	}
	return m
}
func waitExperiment(t *testing.T, m *Map, outcome string) UnifiedExperimentSession {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		p, e := m.UnifiedExperimentStatus()
		if e == nil && len(p.Sessions) > 0 {
			s := p.Sessions[len(p.Sessions)-1]
			if len(s.Attempts) > 0 && s.Attempts[len(s.Attempts)-1].Outcome == outcome {
				return s
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("experiment did not reach", outcome)
	return UnifiedExperimentSession{}
}
func TestOwnerExperimentStopsTenAndReviewReset(t *testing.T) {
	pack, journal := t.TempDir(), t.TempDir()
	src := writeMetroSynthetic(t, pack, "msk", 20)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: pack, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	var release = make(chan struct{})
	started := make(chan struct{})
	provider := func(ctx context.Context, r ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls.Add(1)
		stage("searching_web")
		finish, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488)
		if e != nil {
			return ResearchResult{}, e
		}
		if r.ID == "msk-osm-way-1" {
			close(started)
			<-release
		}
		if e = finish(UnifiedCallOutcome{HTTPStatus: 200}); e != nil {
			return ResearchResult{}, e
		}
		if r.ID == "msk-osm-way-2" || r.ID == "msk-osm-way-3" {
			return ResearchResult{Claims: map[string][]Fact{"style": {uf("Modernism", "https://public.example/style")}}}, nil
		}
		return ResearchResult{}, nil
	}
	m := experimentMap(t, pack, journal, provider)
	t.Setenv("MAP_OWNER_TEXT_EXPERIMENT_ENABLED", "false")
	if _, e := m.UnifiedExperimentBegin(60000); !errors.Is(e, ErrUnifiedExperimentUnavailable) {
		t.Fatal(e)
	}
	t.Setenv("MAP_OWNER_TEXT_EXPERIMENT_ENABLED", "true")
	st, e := m.UnifiedExperimentBegin(60000)
	if e != nil || len(st.Sessions) != 1 {
		t.Fatal(st, e)
	}
	sid := st.Sessions[0].ID
	start := func(n int, owner bool) (UnifiedDetail, int, error) {
		return m.UnifiedExperimentSearch(sid, "msk", fmt.Sprintf("msk-osm-way-%d", n), "owner", owner, nil, nil)
	}
	if _, code, _ := start(1, false); code != 403 {
		t.Fatal(code)
	}
	if _, code, e := start(1, true); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	<-started
	if _, code, _ := start(2, true); code != 409 {
		t.Fatal("two in flight", code)
	}
	close(release)
	s := waitExperiment(t, m, "empty")
	if s.ConsecutiveEmpty != 1 {
		t.Fatal(s)
	}
	if _, code, _ := start(2, true); code != 202 {
		t.Fatal(code)
	}
	s = waitExperiment(t, m, "candidate")
	if s.Status != "awaiting_review" || s.ConsecutiveEmpty != 1 {
		t.Fatal(s)
	}
	if _, code, _ := start(3, true); code != 409 {
		t.Fatal(code)
	}
	a := s.Attempts[len(s.Attempts)-1]
	if _, e = m.UnifiedExperimentReview(sid, a.JobID, "confirmed", "style", "https://other.example"); !errors.Is(e, ErrUnifiedExperimentInvalid) {
		t.Fatal(e)
	}
	st, e = m.UnifiedExperimentReview(sid, a.JobID, "confirmed", "style", "https://public.example/style")
	if e != nil || st.Sessions[0].ConsecutiveEmpty != 0 {
		t.Fatal(st, e)
	}
	if _, code, _ := start(3, true); code != 202 {
		t.Fatal(code)
	}
	s = waitExperiment(t, m, "candidate")
	a = s.Attempts[len(s.Attempts)-1]
	st, e = m.UnifiedExperimentReview(sid, a.JobID, "rejected", "", "")
	if e != nil || st.Sessions[0].ConsecutiveEmpty != 1 {
		t.Fatal(st, e)
	}
	for n := 4; n <= 12; n++ {
		if _, code, e := start(n, true); code != 202 || e != nil {
			t.Fatal(n, code, e)
		}
		s = waitExperiment(t, m, "empty")
		if s.ConsecutiveEmpty != n-2 {
			t.Fatal(n, s)
		}
	}
	if s.Status != "stopped" || s.Reason != "ten_consecutive_empty" || s.ConsecutiveEmpty != 10 || s.ReservedMilliRub != 36000 {
		t.Fatal(s)
	}
	if _, code, _ := start(13, true); code != 409 || calls.Load() != 12 {
		t.Fatal(code, calls.Load())
	}
	// Ordinary user flow is not globally disabled by an owner experiment.
	if _, code, e := m.UnifiedStart("msk", "msk-osm-way-13", "ordinary", false, nil, nil); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	m.Close()
	m = experimentMap(t, pack, journal, provider)
	defer m.Close()
	st, e = m.UnifiedExperimentStatus()
	if e != nil || st.Sessions[0].ConsecutiveEmpty != 10 || st.Sessions[0].Status != "stopped" {
		t.Fatal(st, e)
	}
}
func TestOwnerExperimentCrashUnknownDoesNotResume(t *testing.T) {
	pack, journal := t.TempDir(), t.TempDir()
	src := writeMetroSynthetic(t, pack, "msk", 3)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: pack, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	t.Setenv("MAP_OWNER_TEXT_EXPERIMENT_ENABLED", "true")
	gate := make(chan struct{})
	started := make(chan struct{})
	var calls atomic.Int32
	provider := func(ctx context.Context, r ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls.Add(1)
		finish, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488)
		if e != nil {
			return ResearchResult{}, e
		}
		close(started)
		<-gate
		return ResearchResult{}, finish(UnifiedCallOutcome{Unknown: true})
	}
	m := experimentMap(t, pack, journal, provider)
	st, e := m.UnifiedExperimentBegin(30000)
	if e != nil {
		t.Fatal(e)
	}
	sid := st.Sessions[0].ID
	if _, code, e := m.UnifiedExperimentSearch(sid, "msk", "msk-osm-way-1", "owner", true, nil, nil); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	<-started
	crash := t.TempDir()
	raw, e := os.ReadFile(filepath.Join(journal, "unified-research-v1.json"))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(crash, "unified-research-v1.json"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	reopened := experimentMap(t, pack, crash, provider)
	defer reopened.Close()
	st, e = reopened.UnifiedExperimentStatus()
	if e != nil || st.Sessions[0].Status != "halted" || st.Sessions[0].Attempts[0].Outcome != "failed_or_unknown" {
		t.Fatal(st, e)
	}
	if _, code, _ := reopened.UnifiedExperimentSearch(sid, "msk", "msk-osm-way-2", "owner", true, nil, nil); code != 409 || calls.Load() != 1 {
		t.Fatal(code, calls.Load())
	}
	close(gate)
	s := waitExperiment(t, m, "failed_or_unknown")
	if s.Status != "halted" || s.Reason != "failure_or_unknown" {
		t.Fatal(s)
	}
	m.Close()
}

func TestOwnerExperimentFailureHaltsAndNoDispatchNeutral(t *testing.T) {
	pack, journal := t.TempDir(), t.TempDir()
	src := writeMetroSynthetic(t, pack, "msk", 4)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: pack, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	t.Setenv("MAP_OWNER_TEXT_EXPERIMENT_ENABLED", "true")
	var sends atomic.Int32
	provider := func(ctx context.Context, r ResearchRequest, stage func(string)) (ResearchResult, error) {
		if r.ID == "msk-osm-way-1" {
			return ResearchResult{}, nil
		}
		f, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488)
		if e != nil {
			return ResearchResult{}, e
		}
		sends.Add(1)
		if e = f(UnifiedCallOutcome{HTTPStatus: 429}); e != nil {
			return ResearchResult{}, e
		}
		if _, e = ReserveUnifiedProviderCall(ctx, "direct_web", 488); e == nil {
			t.Error("experimental retry after provider rejection allowed")
			sends.Add(1)
		}
		return ResearchResult{}, nil
	}
	m := experimentMap(t, pack, journal, provider)
	defer m.Close()
	st, e := m.UnifiedExperimentBegin(30000)
	if e != nil {
		t.Fatal(e)
	}
	sid := st.Sessions[0].ID
	if _, code, _ := m.UnifiedExperimentSearch(sid, "msk", "msk-osm-way-1", "owner", true, nil, nil); code != 202 {
		t.Fatal(code)
	}
	s := waitExperiment(t, m, "no_paid_dispatch")
	if s.ConsecutiveEmpty != 0 || s.Status != "active" {
		t.Fatal(s)
	}
	if _, code, _ := m.UnifiedExperimentSearch(sid, "msk", "msk-osm-way-2", "owner", true, nil, nil); code != 202 {
		t.Fatal(code)
	}
	s = waitExperiment(t, m, "failed_or_unknown")
	if s.Status != "halted" || s.ConsecutiveEmpty != 0 || sends.Load() != 1 {
		t.Fatal(s, sends.Load())
	}
	if _, code, _ := m.UnifiedExperimentSearch(sid, "msk", "msk-osm-way-3", "owner", true, nil, nil); code != 409 {
		t.Fatal(code)
	}
}

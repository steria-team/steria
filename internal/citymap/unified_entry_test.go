package citymap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/aiauto"
)

func waitEntry(t *testing.T, m *Map, id, free, paid string) UnifiedDetail {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		d, ok := m.UnifiedRead("samui", id, "owner", true, nil, nil)
		if ok && (free == "" || d.FreeStatus == free) && (paid == "" || d.Status == paid) {
			return d
		}
		time.Sleep(time.Millisecond)
	}
	d, _ := m.UnifiedRead("samui", id, "owner", true, nil, nil)
	t.Fatalf("wanted free %s paid %s, got %+v", free, paid, d)
	return d
}
func TestCardEntryFreeFirstCachedVisitorAndOwnerOnlyAuto(t *testing.T) {
	dir := t.TempDir()
	m := unifiedMap(t, 6)
	defer m.Close()
	guard, e := aiauto.Open(dir, true)
	if e != nil {
		t.Fatal(e)
	}
	defer guard.Close()
	if _, e = guard.Configure(true, false); e != nil {
		t.Fatal(e)
	}
	m.SetAutoAIGuard(guard)
	m.SetUnifiedFreeClaims(func(city, id string) map[string][]Fact {
		if id == "samui-osm-way-6" {
			return map[string][]Fact{"years": {uf("1901", "https://public.example/a")}}
		}
		if id == "samui-osm-way-3" {
			return map[string][]Fact{"years": {uf("1900", "https://public.example/a")}, "architect": {uf("Architect", "https://public.example/a")}, "style": {uf("Modernism", "https://public.example/a")}, "purpose": {uf("Museum", "https://public.example/a")}, "original_purpose": {uf("School", "https://public.example/a")}}
		}
		return nil
	})
	var freeCalls, paidCalls, physical, afterCalls atomic.Int32
	m.SetUnifiedFreeProvider(func(ctx context.Context, r ResearchRequest, stage func(string)) (ResearchResult, error) {
		freeCalls.Add(1)
		stage("reading_sources")
		if r.ID == "samui-osm-way-1" {
			return ResearchResult{Claims: map[string][]Fact{"style": {uf("Modernism", "https://public.example/a")}}}, nil
		}
		if r.ID == "samui-osm-way-4" {
			return ResearchResult{}, errors.New("mock transport")
		}
		if r.ID == "samui-osm-way-5" {
			return ResearchResult{UnifiedFreeUnsupported: true}, nil
		}
		return ResearchResult{}, nil
	})
	provider := func(ctx context.Context, r ResearchRequest, stage func(string)) (ResearchResult, error) {
		paidCalls.Add(1)
		stage("searching_web")
		if !UnifiedAutomaticContext(ctx) {
			t.Error("expected auto context")
		}
		if _, e := ReserveUnifiedProviderCall(ctx, "flash_extract", 1300); !errors.Is(e, aiauto.ErrDenied) {
			t.Error("unbounded auto extraction accepted", e)
		}
		for i := 0; i < 3; i++ {
			done, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488)
			if e != nil {
				return ResearchResult{}, e
			}
			physical.Add(1)
			if e = done(UnifiedCallOutcome{HTTPStatus: 200}); e != nil {
				return ResearchResult{}, e
			}
		}
		if _, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488); e == nil {
			t.Error("fourth search accepted")
		}
		return ResearchResult{Claims: map[string][]Fact{"years": {uf("1920", "https://public.example/a")}}}, nil
	}
	if e = m.EnableUnifiedResearch(dir, 5, 100, 600000, true, provider); e != nil {
		t.Fatal(e)
	}
	read, _ := m.UnifiedRead("samui", "samui-osm-way-1", "owner", true, nil, nil)
	if !read.EntryAvailable || read.FreeStatus != "not_tried" || freeCalls.Load() != 0 {
		t.Fatal(read)
	}
	// Guest card entry may only run the free reader. Owner reopen after a
	// successful free partial fact must not silently pay.
	if _, code, e := m.UnifiedEntry("samui", "samui-osm-way-1", "", false, nil, nil, nil); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	d := waitEntry(t, m, "samui-osm-way-1", "known", "not_tried")
	if d.BuildingFacts["style"].Value != "Modernism" || paidCalls.Load() != 0 {
		t.Fatal(d, paidCalls.Load())
	}
	strict := ProjectUnifiedAccuracy(d, "strict")
	if strict.BuildingFacts["style"].Value != "" || strict.FactsRevision != d.FactsRevision {
		t.Fatal(strict)
	}
	if _, code, e := m.UnifiedEntry("samui", "samui-osm-way-1", "owner", true, nil, nil, func() { afterCalls.Add(1) }); code != 200 || e != nil {
		t.Fatal(code, e)
	}
	if paidCalls.Load() != 0 || freeCalls.Load() != 1 {
		t.Fatal(freeCalls.Load(), paidCalls.Load())
	}
	// Existing immutable complete cache must not invoke any free/paid provider.
	if _, code, e := m.UnifiedEntry("samui", "samui-osm-way-3", "owner", true, nil, nil, nil); code != 200 || e != nil {
		t.Fatal(code, e)
	}
	if freeCalls.Load() != 1 || paidCalls.Load() != 0 {
		t.Fatal("cached charged")
	}
	// Year already present, only secondary fields missing: opening must not
	// run even the free source provider, much less automatic paid retrieval.
	if cached, code, e := m.UnifiedEntry("samui", "samui-osm-way-6", "owner", true, nil, nil, nil); code != 200 || e != nil || cached.BuildingFacts["years"].Value != "1901" || cached.EntryAvailable || cached.FreeSearchAvailable || freeCalls.Load() != 1 || paidCalls.Load() != 0 {
		t.Fatal(cached, code, e)
	}

	// Visitor free no-match does not auto-pay; actual later owner entry can.
	if _, code, e := m.UnifiedEntry("samui", "samui-osm-way-2", "visitor", false, nil, nil, nil); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	waitEntry(t, m, "samui-osm-way-2", "not_found", "not_tried")
	if paidCalls.Load() != 0 {
		t.Fatal("visitor paid")
	}
	if _, code, e := m.UnifiedEntry("samui", "samui-osm-way-2", "owner", true, nil, nil, func() { afterCalls.Add(1) }); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	d = waitEntry(t, m, "samui-osm-way-2", "not_found", "partial")
	deadline := time.Now().Add(time.Second)
	for guard.AttemptStatus("samui", d.ID, "facts") != "completed" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if d.BuildingFacts["years"].Value != "1920" || paidCalls.Load() != 1 || physical.Load() != 3 {
		t.Fatal(d, paidCalls.Load(), physical.Load())
	}
	if _, code, e := m.UnifiedEntry("samui", "samui-osm-way-2", "owner", true, nil, nil, nil); code != 200 || e != nil {
		t.Fatal(code, e)
	}
	if paidCalls.Load() != 1 {
		t.Fatal("owner paid replay")
	}
	// Free failure is terminal, not a paid fallback.
	if _, code, e := m.UnifiedEntry("samui", "samui-osm-way-4", "owner", true, nil, nil, nil); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	waitEntry(t, m, "samui-osm-way-4", "failed", "not_tried")
	if _, code, e := m.UnifiedEntry("samui", "samui-osm-way-4", "owner", true, nil, nil, nil); code != 200 || e != nil || paidCalls.Load() != 1 {
		t.Fatal(code, e, paidCalls.Load())
	}
	// Exact owner unsupported free sources can advance once server-side.
	if _, code, e := m.UnifiedEntry("samui", "samui-osm-way-5", "owner", true, nil, nil, nil); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	d = waitEntry(t, m, "samui-osm-way-5", "unsupported", "partial")
	if paidCalls.Load() != 2 || physical.Load() != 6 {
		t.Fatal(d, paidCalls.Load(), physical.Load())
	}
}
func TestCardEntryInterruptedFreeUnknownAndNoAutoReplay(t *testing.T) {
	dir := t.TempDir()
	m := unifiedMap(t, 2)
	defer m.Close()
	g, e := aiauto.Open(t.TempDir(), true)
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	_, _ = g.Configure(true, false)
	m.SetAutoAIGuard(g)
	started, release := make(chan struct{}), make(chan struct{})
	var paid atomic.Int32
	m.SetUnifiedFreeProvider(func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		close(started)
		<-release
		return ResearchResult{}, nil
	})
	provider := func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		paid.Add(1)
		return ResearchResult{}, nil
	}
	if e = m.EnableUnifiedResearch(dir, 5, 100, 600000, true, provider); e != nil {
		t.Fatal(e)
	}
	if _, code, e := m.UnifiedEntry("samui", unifiedOne, "owner", true, nil, nil, nil); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	<-started
	crash := t.TempDir()
	b, e := os.ReadFile(filepath.Join(dir, "unified-research-v1.json"))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(crash, "unified-research-v1.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
	m2 := unifiedMap(t, 2)
	defer m2.Close()
	m2.SetAutoAIGuard(g)
	m2.SetUnifiedFreeProvider(func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		t.Error("replayed free")
		return ResearchResult{}, nil
	})
	if e = m2.EnableUnifiedResearch(crash, 5, 100, 600000, true, provider); e != nil {
		t.Fatal(e)
	}
	d := waitEntry(t, m2, unifiedOne, "unknown", "not_tried")
	if d.EntryAvailable {
		t.Fatal(d)
	}
	if _, code, e := m2.UnifiedEntry("samui", unifiedOne, "owner", true, nil, nil, nil); code != 200 || e != nil || paid.Load() != 0 {
		t.Fatal(code, e, paid.Load())
	}
	// Cancel old process before its free worker can advance to paid.
	m.unified.cancel()
	close(release)
}

func TestCardEntryPauseResumeInvalidatesPendingFreeAndFactImageContinuation(t *testing.T) {
	dir := t.TempDir()
	m := unifiedMap(t, 2)
	defer m.Close()
	g, e := aiauto.Open(dir, true, true)
	if e != nil {
		t.Fatal(e)
	}
	m.SetAutoAIGuard(g)
	freeStarted, freeRelease := make(chan struct{}), make(chan struct{})
	paidStarted, paidRelease := make(chan struct{}), make(chan struct{})
	var free, physical, after atomic.Int32
	m.SetUnifiedFreeProvider(func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		free.Add(1)
		close(freeStarted)
		<-freeRelease
		return ResearchResult{}, nil
	})
	if e = m.EnableUnifiedResearch(dir, 5, 100, 600000, true, func(ctx context.Context, r ResearchRequest, stage func(string)) (ResearchResult, error) {
		finish, e := ReserveUnifiedProviderCall(ctx, "direct_web", 488)
		if e != nil {
			return ResearchResult{}, e
		}
		physical.Add(1)
		close(paidStarted)
		<-paidRelease
		if e = finish(UnifiedCallOutcome{HTTPStatus: 200}); e != nil {
			return ResearchResult{}, e
		}
		if _, e = ReserveUnifiedProviderCall(ctx, "direct_web", 488); e == nil {
			t.Error("next paid dispatch admitted after pause/resume")
		}
		return ResearchResult{Claims: map[string][]Fact{"years": {uf("1920", "https://public.example/a")}}}, nil
	}); e != nil {
		t.Fatal(e)
	}
	callback := func() { after.Add(1) }
	// First explicit owner open was enabled, the free worker has not yet
	// completed. A second tab may observe it but cannot enqueue another.
	if _, code, e := m.UnifiedEntry("samui", unifiedOne, "owner", true, nil, nil, callback); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	<-freeStarted
	if _, code, e := m.UnifiedEntry("samui", unifiedOne, "owner", true, nil, nil, callback); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	if _, e = g.Configure(false, false); e != nil {
		t.Fatal(e)
	}
	if _, e = g.Configure(true, false); e != nil {
		t.Fatal(e)
	}
	close(freeRelease)
	m.unified.workers.Wait()
	if free.Load() != 1 || physical.Load() != 0 || after.Load() != 0 {
		t.Fatal("free continuation resurrected", free.Load(), physical.Load(), after.Load())
	}
	if s, e := g.Status(); e != nil || s.ReservedMilliRub != 0 {
		t.Fatal("settings reserved", s, e)
	}
	// Only a fresh genuine owner open after resume can start facts.
	if _, code, e := m.UnifiedEntry("samui", unifiedOne, "owner", true, nil, nil, callback); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	<-paidStarted
	if _, code, e := m.UnifiedEntry("samui", unifiedOne, "owner", true, nil, nil, callback); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	// Existing admitted HTTP outcome may settle, but no further physical
	// provider send or image callback may survive an intervening pause/resume.
	if _, e = g.Configure(false, false); e != nil {
		t.Fatal(e)
	}
	if _, e = g.Configure(true, false); e != nil {
		t.Fatal(e)
	}
	close(paidRelease)
	m.unified.workers.Wait()
	if physical.Load() != 1 || after.Load() != 0 {
		t.Fatal("paid/image continuation after invalidation", physical.Load(), after.Load())
	}
	if s, e := g.Status(); e != nil || s.ReservedMilliRub != 3000 || s.FactsCount != 1 || s.ImageCount != 0 {
		t.Fatal(s, e)
	}
}

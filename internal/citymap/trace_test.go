package citymap

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTraceDetachedClientSingleFlightAndPersistence(t *testing.T) {
	m := loadFixture(t)
	dir := t.TempDir()
	id := "samui-osm-way-123"
	gate := make(chan struct{})
	started := make(chan struct{})
	var calls atomic.Int32
	fn := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls.Add(1)
		if ctx.Err() != nil {
			t.Error("client cancellation cancelled worker")
		}
		stage("research")
		req.Trace.RawAnswer(`<think>HIDDEN_THOUGHT</think>{"facts":[{"field":"purpose","value":"Hotel","url":"https://official.example/hotel?access_token=SECRET_QUERY","excerpt":"Contact private@example.org, +66987654321; password: SECRET_PASSWORD"}],"reasoning":"HIDDEN_REASONING","authorization":"SECRET_HEADER"}`)
		stage("checking_sources")
		req.Trace.Facts([]TraceFact{{Field: "purpose", Value: "Hotel", SourceURL: "https://official.example/hotel", Decision: "verified", Confidence: "verified", Reason: "accepted_verified"}, {Field: "years", Value: "2010", Decision: "rejected", Reason: "opening_not_construction"}})
		close(started)
		<-gate
		if ctx.Err() != nil {
			t.Error("worker context unexpectedly cancelled")
		}
		stage("photos")
		req.Trace.Photos([]TracePhoto{{Page: "https://commons.wikimedia.org/wiki/File:Example.jpg", License: "CC BY 4.0", Decision: "rejected", Reason: "photo_too_far"}})
		return ResearchResult{Facts: map[string]Fact{"purpose": (Fact{Value: "Hotel", Source: Source{URL: "https://official.example/hotel"}, CheckedAt: "2026-12-30T10:00:00Z"}).WithProvenance(true)}, PhotoAttempted: true}, nil
	}
	if err := m.EnableFullResearch(dir, 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, code, err := m.Start(ctx, "samui", id, "private-user"); code != 202 || err != nil {
		t.Fatal(code, err)
	}
	<-started
	cancel()
	if _, code, _ := m.Start(context.Background(), "samui", id, "second-user"); code != 202 {
		t.Fatal(code)
	}
	p, ok := m.TraceList("samui", id, 0, 10)
	if !ok || p.Total != 1 || p.Runs[0].Status != "researching" || p.Runs[0].Stage != "checking_sources" {
		t.Fatal(p, ok)
	}
	runID := p.Runs[0].RunID
	run, ok := m.TraceDetail("samui", id, runID)
	if !ok || run.RawStatus != "sanitized_projection" || !strings.Contains(run.RawAIAnswer, "Hotel") || len(run.Facts) != 2 {
		t.Fatal(run, ok)
	}
	close(gate)
	deadline := time.Now().Add(2 * time.Second)
	for {
		run, _ = m.TraceDetail("samui", id, runID)
		if run.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(run)
		}
		time.Sleep(time.Millisecond)
	}
	if run.FinishedAt == nil || run.DurationMS == nil || run.SavedFacts["purpose"].Value != "Hotel" || run.PhotoStatus != "not_found" || calls.Load() != 1 || len(run.Photos) != 1 {
		t.Fatal(run, calls.Load())
	}
	raw, err := os.ReadFile(filepath.Join(dir, "research-traces", runID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"HIDDEN_THOUGHT", "HIDDEN_REASONING", "SECRET_QUERY", "SECRET_PASSWORD", "SECRET_HEADER", "private@example.org", "66987654321", "private-user", "second-user"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("trace leaked %s", secret)
		}
	}
	m = loadFixture(t)
	if err := m.EnableFullResearch(dir, 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	again, ok := m.TraceDetail("samui", id, runID)
	if !ok || again.Status != "partial" || again.SavedFacts["purpose"].Value != "Hotel" || calls.Load() != 1 {
		t.Fatal(again, ok)
	}
	if _, ok := m.TraceDetail("samui", "samui-osm-way-124", runID); ok {
		t.Fatal("trace visible through different feature")
	}
}

func TestInterruptedResearchTraceDoesNotReplay(t *testing.T) {
	dir := t.TempDir()
	m := loadFixture(t)
	id := "samui-osm-way-123"
	var calls atomic.Int32
	fn := func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		calls.Add(1)
		return ResearchResult{}, nil
	}
	if err := m.EnableFullResearch(dir, 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	r := m.research
	old := map[string]Fact{"purpose": (Fact{Value: "Hotel", Source: Source{URL: "https://example.org"}, CheckedAt: "2026-12-30T10:00:00Z"}).WithProvenance(true)}
	r.db.Records[key("samui", id)] = record{Status: "researching", Stage: "research", Refresh: true, Info: old, AlgorithmVersion: 2, At: time.Now()}
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	trace := r.traces.begin(ResearchRequest{City: "samui", ID: id, Refresh: true}, 2, old, "not_tried")
	trace.Stage("research")
	m = loadFixture(t)
	if err := m.EnableFullResearch(dir, 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	d, _ := m.Detail("samui", id)
	run, ok := m.TraceDetail("samui", id, trace.ID())
	if !ok || run.Status != "failed" || run.SavedFacts["purpose"].Value != "Hotel" || len(run.Errors) != 1 || run.Errors[0].Code != "interrupted_unknown" || d.Status != "partial" || d.Info["purpose"].Value != "Hotel" || calls.Load() != 0 {
		t.Fatal(run, d, calls.Load())
	}
}

func TestTraceRawMalformedAndBounds(t *testing.T) {
	if raw, _, status := sanitizeRawAnswer("<think>PRIVATE"); raw != "" || status != "malformed_hidden" {
		t.Fatal(raw, status)
	}
	raw, _, status := sanitizeRawAnswer(`{"facts":[{"field":"description","value":"PRIVATE RESIDENT NAME"},{"field":"years","value":"2010-2012"},{"field":"purpose","value":"Hotel","excerpt":"Contact test@example.org; access_token:PRIVATE"}]}`)
	if status != "sanitized_projection" || strings.Contains(raw, "PRIVATE") || strings.Contains(raw, "test@example.org") || !strings.Contains(raw, "2010-2012") {
		t.Fatal(raw, status)
	}
}

// Capture the real durable files at both sides of the card commit, then
// restore the still-active trace as if the process crashed between writes.
func TestTraceCardCommitCrashWindows(t *testing.T) {
	for _, mode := range []string{"initial", "photo", "refresh", "refresh_failed"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			m := loadFixture(t)
			id := "samui-osm-way-123"
			old := map[string]Fact{"purpose": (Fact{Value: "Hotel", Source: Source{URL: "https://example.org"}, CheckedAt: "2026-12-30T10:00:00Z"}).WithProvenance(true)}
			var calls atomic.Int32
			gate := make(chan struct{})
			started := make(chan struct{})
			fn := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
				calls.Add(1)
				stage("research")
				if req.PhotoOnly != (mode == "photo") || req.Refresh != (mode == "refresh" || mode == "refresh_failed") {
					t.Errorf("wrong mode: %+v", req)
				}
				close(started)
				<-gate
				if mode == "photo" {
					return ResearchResult{PhotoAttempted: true, Photo: &LicensedPhoto{Source: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a1/F.jpg/960px-F.jpg", Page: "https://commons.wikimedia.org/wiki/File:F.jpg", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", CheckedAt: "2026-12-30T10:00:00Z", Author: "Public Photographer", Lat: req.Lat, Lon: req.Lon}}, nil
				}
				if mode == "refresh_failed" {
					return ResearchResult{}, context.DeadlineExceeded
				}
				return ResearchResult{Facts: map[string]Fact{"years": (Fact{Value: "2010", Source: Source{URL: "https://example.org/construction"}, CheckedAt: "2026-12-30T10:00:00Z"}).WithProvenance(true)}, PhotoAttempted: true}, nil
			}
			if err := m.EnableFullResearch(dir, 5, 5, fn); err != nil {
				t.Fatal(err)
			}
			r := m.research
			if mode != "initial" {
				rec := record{Status: "partial", Stage: "done", Info: old, At: time.Now().Add(-time.Hour), AlgorithmVersion: 0}
				if mode != "photo" {
					rec.PhotoCheckedAt = time.Now()
				}
				r.db.Records[key("samui", id)] = rec
				if err := r.save(); err != nil {
					t.Fatal(err)
				}
			}
			if _, code, err := m.Start(context.Background(), "samui", id, "visitor"); code != 202 || err != nil {
				t.Fatal(code, err)
			}
			<-started
			page, _ := m.TraceList("samui", id, 0, 10)
			runID := page.Runs[0].RunID
			traceFile := filepath.Join(dir, "research-traces", runID+".json")
			read := func(path string) []byte {
				t.Helper()
				b, e := os.ReadFile(path)
				if e != nil {
					t.Fatal(e)
				}
				return b
			}
			cardBefore, traceBefore := read(r.filename), read(traceFile)
			close(gate)
			deadline := time.Now().Add(2 * time.Second)
			var expected TraceRun
			for {
				expected, _ = m.TraceDetail("samui", id, runID)
				if expected.FinishedAt != nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal(expected)
				}
				time.Sleep(time.Millisecond)
			}
			cardAfter := read(r.filename)
			// The last durable trace before finalizing is active; stage saving itself is
			// not authority that the card committed.
			var active TraceRun
			if err := json.Unmarshal(traceBefore, &active); err != nil {
				t.Fatal(err)
			}
			active.Stage = "saving"
			traceBefore, _ = json.Marshal(active)
			for _, after := range []bool{false, true} {
				dest := t.TempDir()
				if err := os.MkdirAll(filepath.Join(dest, "research-traces"), 0700); err != nil {
					t.Fatal(err)
				}
				card := cardBefore
				if after {
					card = cardAfter
				}
				if err := os.WriteFile(filepath.Join(dest, "research.json"), card, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dest, "research-traces", runID+".json"), traceBefore, 0600); err != nil {
					t.Fatal(err)
				}
				// A stale run from the same building must not borrow a newer committed result.
				stale := active
				stale.RunID = "0123456789abcdef0123456789abcdef"
				stale.SavedFacts = nil
				staleRaw, _ := json.Marshal(stale)
				if err := os.WriteFile(filepath.Join(dest, "research-traces", stale.RunID+".json"), staleRaw, 0600); err != nil {
					t.Fatal(err)
				}
				reopened := loadFixture(t)
				if err := reopened.EnableFullResearch(dest, 5, 5, fn); err != nil {
					t.Fatal(err)
				}
				got, ok := reopened.TraceDetail("samui", id, runID)
				if !ok || got.FinishedAt == nil {
					t.Fatal(got)
				}
				if after {
					if got.Status != expected.Status || got.PhotoStatus != expected.PhotoStatus || !reflect.DeepEqual(got.SavedFacts, expected.SavedFacts) {
						t.Fatalf("wrong committed trace: got %+v want %+v", got, expected)
					}
					if mode == "refresh_failed" && (len(got.Errors) == 0 || got.Errors[len(got.Errors)-1].Code != "research_refresh_failed") {
						t.Fatal(got.Errors)
					}
				} else if got.Status != "failed" || len(got.Errors) == 0 || got.Errors[len(got.Errors)-1].Code != "interrupted_unknown" || got.SavedFacts["years"].Value != "" {
					t.Fatal(got)
				}
				previous, _ := reopened.TraceDetail("samui", id, stale.RunID)
				if previous.Status != "failed" || previous.Errors[len(previous.Errors)-1].Code != "interrupted_unknown" || len(previous.SavedFacts) != 0 {
					t.Fatal(previous)
				}
				q := reopened.Quota("visitor", false)
				want := 4
				if mode == "photo" {
					want = 5
				}
				if *q.PersonalRemaining != want || *q.GlobalRemaining != want || calls.Load() != 1 {
					t.Fatal(q, calls.Load())
				}
			}
		})
	}
}

func TestRetrievalTraceTypedProviderCodeSanitization(t *testing.T) {
	q := sanitizeRetrieval(TraceRetrieval{Language: "th", Status: "failed", Reason: "provider_auth", HTTPStatus: 200, SearchXMLCode: 42, ProviderCode: "permission_denied"})
	if q.HTTPStatus != 200 || q.SearchXMLCode != 42 || q.ProviderCode != "permission_denied" {
		t.Fatal(q)
	}
	q = sanitizeRetrieval(TraceRetrieval{Language: "th", Status: "failed", HTTPStatus: 99999, SearchXMLCode: 9999999, ProviderCode: "raw token secret"})
	if q.HTTPStatus != 0 || q.SearchXMLCode != 0 || q.ProviderCode != "" {
		t.Fatal(q)
	}
}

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

func TestRefusalCauseTraceAllowlist(t *testing.T) {
	for _, cause := range []string{"message_refusal", "finish_reason_content_filter", "provider_http_policy", "private payload"} {
		d := TraceError{Stage: "extracting", Code: "refused", ProviderCode: "content_filter", Operation: "chat", HTTPStatus: 200, RefusalCause: cause}
		if cause == "provider_http_policy" {
			d.HTTPStatus = 400
		}
		got := sanitizeTraceError(d)
		if cause == "private payload" {
			d.RefusalCause = ""
		}
		if got != d {
			t.Fatalf("%+v != %+v", got, d)
		}
	}
	for _, bad := range []TraceError{
		{Stage: "not-a-stage", Code: "private payload", ProviderCode: "private payload", Operation: "private payload", HTTPStatus: 999, RefusalCause: "message_refusal"},
		{Stage: "extracting", Code: "invalid_response", ProviderCode: "content_filter", Operation: "chat", HTTPStatus: 200, RefusalCause: "message_refusal"},
		{Stage: "extracting", Code: "refused", ProviderCode: "content_filter", Operation: "chat", HTTPStatus: 200, RefusalCause: "provider_http_policy"},
		{Stage: "extracting", Code: "refused", ProviderCode: "permission_denied", Operation: "chat", HTTPStatus: 403, RefusalCause: "provider_http_policy"},
	} {
		got := sanitizeTraceError(bad)
		if got.RefusalCause != "" || strings.Contains(got.Stage+got.Code+got.ProviderCode+got.Operation, "private payload") {
			t.Fatal(got)
		}
	}
}

func TestRedactedPublicOriginOnly(t *testing.T) {
	long := strings.Repeat("historical-building-", 4)
	for _, tc := range []struct{ raw, origin, url string }{
		{"https://archive.example.org/" + long, "https://archive.example.org", ""},
		{"https://archive.example.org/house", "", "https://archive.example.org/house"},
		{"https://archive.example.org/" + long + "?key=private", "", ""},
		{"https://archive.example.org/" + long + "#private", "", ""},
		{"https://user:password@archive.example.org/" + long, "", ""},
		{"https://archive.example.org:443/" + long, "", ""},
		{"https://archive.example.org/password/" + long, "", ""},
		{"https://archive.example.org/secret/" + long, "", ""},
		{"https://archive.example.org/email@example.org/" + long, "", ""},
		{"https://archive.example.org/" + strings.Repeat("ab", 20) + "." + strings.Repeat("bc", 20) + "." + strings.Repeat("cd", 20), "", ""},
		{"https://192.168.0.1/" + long, "", ""},
		{"https://private.local/" + long, "", ""},
		{"https://private.internal/" + long, "", ""},
		{"https://private.test/" + long, "", ""},
		{"https://" + strings.Repeat("x", 40) + ".example.org/" + long, "", ""},
		{"http://archive.example.org/" + long, "", ""},
	} {
		got := sanitizeRetrieval(TraceRetrieval{Results: []TraceRetrievalResult{{
			URL: tc.raw, SourceOrigin: "UNTRUSTED_LABEL", URLRedacted: true, Decision: "selected",
		}}}).Results[0]
		if got.URL != tc.url || got.SourceOrigin != tc.origin || got.URLRedacted != (tc.url == "") || got.Decision != "selected" {
			t.Errorf("raw=%q got %+v, origin=%q url=%q", tc.raw, got, tc.origin, tc.url)
		}
	}
}

func TestMetroRefusalTraceSurvivesReload(t *testing.T) {
	dir := t.TempDir()
	now := func() time.Time { return time.Date(2026, 12, 30, 19, 0, 0, 0, time.UTC) }
	store, err := openTraceStore(dir, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, city := range []string{"spb", "samui", "msk", "bangkok", "unknown", "MSK", "msk%2fprivate"} {
		feature := "test-osm-way-123"
		r := store.begin(ResearchRequest{City: city, ID: feature, Accuracy: "expanded", Managed: true}, 1, nil, "")
		if r == nil {
			t.Fatal("nil trace")
		}
		ids[city] = r.ID()
		r.Retrieval(TraceRetrieval{Status: "completed", Language: "en", Results: []TraceRetrievalResult{{
			URL: "https://archive.example.org/" + strings.Repeat("very-long-public-building-slug-", 3), Decision: "selected", Reason: "source_evidence_selected",
		}}})
		r.ProviderError(TraceError{Stage: "extracting", Code: "refused", HTTPStatus: 200, ProviderCode: "content_filter", Operation: "chat", RefusalCause: "message_refusal"})
		r.Finish("failed", nil, "not_found")
	}
	reopened, err := openTraceStore(dir, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	for city, runID := range ids {
		got, ok := reopened.get(city, "test-osm-way-123", runID)
		if city == "unknown" || city == "MSK" || city == "msk%2fprivate" {
			if ok {
				t.Fatal("unknown city reloaded", city)
			}
			// Existing files remain untouched; schema rejection isn't deletion.
			if _, err := os.Stat(filepath.Join(dir, "research-traces", runID+".json")); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if !ok || got.Status != "failed" || len(got.Errors) != 1 || got.Errors[0].RefusalCause != "message_refusal" ||
			got.Errors[0].ProviderCode != "content_filter" || got.Errors[0].HTTPStatus != 200 || got.Errors[0].Operation != "chat" ||
			len(got.Retrieval) != 1 || len(got.Retrieval[0].Results) != 1 || got.Retrieval[0].Results[0].SourceOrigin != "https://archive.example.org" ||
			got.Retrieval[0].Results[0].URL != "" || !got.Retrieval[0].Results[0].URLRedacted {
			t.Fatalf("city=%s got=%+v ok=%v", city, got, ok)
		}
		raw, e := os.ReadFile(filepath.Join(dir, "research-traces", runID+".json"))
		if e != nil || strings.Contains(string(raw), "very-long-public-building-slug") {
			t.Fatal("redacted path persisted", e)
		}
	}
	for _, bad := range []string{"https://archive.example.org/private", "https://user@archive.example.org", "https://private.local", "https://archive.example.org?private=secret"} {
		q := sanitizeStoredRetrieval(TraceRetrieval{Results: []TraceRetrievalResult{{URLRedacted: true, SourceOrigin: bad}}})
		if q.Results[0].SourceOrigin != "" || !q.Results[0].URLRedacted {
			t.Fatal(q)
		}
	}
}

package citymap

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// The common search («Найти сведения» and the opening of a card) writes the
// same owner-only history as the older searches. Writing it never decides
// anything: a missing or failed trace changes neither the job nor its cost.
func (u *UnifiedResearch) beginTrace(t unifiedTarget, mode, jobID string) *TraceRecorder {
	req := t.req
	req.UnifiedMode = mode
	trace := u.traces.begin(req, 0, nil, "not_tried")
	trace.update(func(run *TraceRun) { run.JobID = jobID })
	trace.Stage("identification")
	if mode == "free" {
		trace.Stage("free_sources")
	}
	return trace
}

func finishUnifiedTrace(trace *TraceRecorder, status string, claims map[string][]Fact, err error) {
	if trace == nil {
		return
	}
	if err != nil {
		code := "research_failed"
		if isTimeout(err) {
			code = "research_timeout"
		}
		trace.update(func(run *TraceRun) {
			if len(run.Errors) < 16 {
				run.Errors = append(run.Errors, TraceError{Stage: run.Stage, Code: code, At: trace.store.now().UTC()})
			}
		})
	} else if status == "unknown" {
		trace.Error("saving", "interrupted_unknown")
	}
	// Claims read by the page parsers reach the trace here; those judged one by
	// one while checking an answer are already there, with their quotes.
	trace.update(func(run *TraceRun) {
		for _, f := range unifiedTraceFacts(claims) {
			known := slices.ContainsFunc(run.Facts, func(old TraceFact) bool {
				return old.Decision != "rejected" && old.Field == f.Field && old.Value == f.Value && old.SourceURL == f.SourceURL
			})
			if !known && len(run.Facts) < 16 {
				run.Facts = append(run.Facts, f)
			}
		}
	})
	trace.Finish(unifiedTraceStatus(status), firstClaims(claims), "not_tried")
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}

func unifiedTraceStatus(status string) string {
	switch status {
	case "known", "partial", "not_found", "queued":
		return status
	case "running":
		return "researching"
	case "unsupported":
		return "not_found"
	}
	return "failed"
}

func firstClaims(claims map[string][]Fact) map[string]Fact {
	out := map[string]Fact{}
	for field, values := range claims {
		if len(values) > 0 {
			out[field] = values[0]
		}
	}
	return out
}

func unifiedTraceFacts(claims map[string][]Fact) []TraceFact {
	var out []TraceFact
	for _, field := range unifiedFields {
		for _, f := range claims[field] {
			fact := TraceFact{Field: field, Value: f.Value, SourceURL: f.Source.URL, SourceTitle: f.Source.Title, Precision: f.Precision,
				Decision: "ai_found", Reason: "accepted_ai_found", Confidence: f.Confidence}
			if f.IsVerified() {
				fact.Decision, fact.Reason = "verified", "accepted_verified"
			} else if slices.ContainsFunc(claims[field], func(other Fact) bool { return other.Value != f.Value }) {
				fact.Reason = "conflicting_ai_found_facts"
			}
			out = append(out, sanitizeTraceFact(fact))
		}
	}
	return out
}

// joinUnifiedJob adds the requests, their cost and the counters of the job.
func (m *Map) joinUnifiedJob(run TraceRun) TraceRun {
	if run.JobID != "" {
		if job, ok := m.UnifiedJobTrace(run.JobID); ok {
			run.Calls, run.Diagnostics = job.Calls, job.Diagnostics
		}
	}
	return run
}

// A building of Petersburg may be searched under the id of its house card.
func (m *Map) unifiedIDs(city, id string) []string {
	ids := []string{id}
	if city == "spb" {
		if f, ok := m.Feature(city, id); ok && f.house != nil && f.house.ID() != id {
			ids = append(ids, f.house.ID())
		}
	}
	return ids
}

// unifiedHistory rebuilds runs from the job journal for searches made before
// this history was written, or whose trace is gone. Only what the journal
// holds is shown; the order and time of the steps stay unknown.
func (m *Map) unifiedHistory(city, id string, stored []TraceSummary, jobIDs map[string]bool) []TraceRun {
	u := m.unified
	if u == nil {
		return nil
	}
	var out []TraceRun
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, key := range m.unifiedIDs(city, id) {
		key = city + "/" + key
		if j, ok := u.db.Jobs[key]; ok && !jobIDs[j.ID] {
			mode := "manual"
			if j.Automatic {
				mode = "auto"
			}
			started := j.At
			if len(j.Calls) > 0 {
				started = j.Calls[0].ReservedAt
			}
			run := rebuiltRun(city, id, j.ID, mode, j.Status, j.Stage, started, j.At, j.Missing, j.Claims)
			run.JobID, run.Calls, run.Diagnostics = j.ID, slices.Clone(j.Calls), j.Diagnostics
			if len(j.Calls) == 0 {
				run.DurationMS = nil
			}
			out = append(out, run)
		}
		f, ok := u.db.Free[key]
		if ok && !slices.ContainsFunc(stored, func(s TraceSummary) bool { return s.UnifiedMode == "free" }) {
			run := rebuiltRun(city, id, hashUnified("free\x00" + key + "\x00" + f.Identity)[:32], "free", f.Status, f.Stage, f.At, f.At, f.Missing, f.Claims)
			run.DurationMS = nil
			out = append(out, run)
		}
	}
	return out
}

func rebuiltRun(city, id, runID, mode, status, stage string, started, at time.Time, missing []string, claims map[string][]Fact) TraceRun {
	run := TraceRun{TraceSummary: TraceSummary{ResearchScope: "building", ResearchAlgorithm: "unified", UnifiedMode: mode, Reconstructed: true,
		RunID: runID, FeatureID: id, City: city, Status: unifiedTraceStatus(status), Stage: stage, StartedAt: started},
		Events: []TraceEvent{}, Photos: []TracePhoto{}, Errors: []TraceError{}, PhotoStatus: "not_tried",
		RequestedFields: safeTraceFields(missing), Facts: unifiedTraceFacts(claims), SavedFacts: safeSavedFacts(firstClaims(claims))}
	if run.Facts == nil {
		run.Facts = []TraceFact{}
	}
	if stage == "identify" {
		run.Stage = "identification"
	}
	switch run.Status {
	case "queued", "researching":
		return run
	case "failed":
		run.Stage = "failed"
		code := "research_failed"
		if status == "unknown" {
			code = "interrupted_unknown"
		}
		run.Errors = append(run.Errors, TraceError{Stage: "research", Code: code, At: at})
	default:
		run.Stage = "done"
	}
	duration := max(0, at.Sub(started).Milliseconds())
	run.FinishedAt, run.DurationMS = &at, &duration
	return run
}

func (m *Map) storedTraces(city, id string) ([]TraceSummary, map[string]bool) {
	s := m.research.traces
	ids := m.unifiedIDs(city, id)
	s.mu.Lock()
	defer s.mu.Unlock()
	out, jobs := []TraceSummary{}, map[string]bool{}
	for _, run := range s.runs {
		if run.City == city && slices.Contains(ids, run.FeatureID) {
			run.FeatureID = id
			out = append(out, run.TraceSummary)
			jobs[run.JobID] = true
		}
	}
	return out, jobs
}

func (m *Map) withUnifiedHistory(city, id string, offset, limit int) TracePage {
	runs, jobs := m.storedTraces(city, id)
	for _, run := range m.unifiedHistory(city, id, runs, jobs) {
		runs = append(runs, run.TraceSummary)
	}
	slices.SortFunc(runs, func(a, b TraceSummary) int {
		if d := b.StartedAt.Compare(a.StartedAt); d != 0 {
			return d
		}
		return strings.Compare(a.RunID, b.RunID)
	})
	total := len(runs)
	start := min(max(0, offset), total)
	end := min(total, start+min(max(1, limit), 100))
	page := TracePage{Runs: runs[start:end], Total: total}
	if end < total {
		page.NextOffset = &end
	}
	return page
}

func (m *Map) unifiedHistoryRun(city, id, runID string) (TraceRun, bool) {
	for _, other := range m.unifiedIDs(city, id)[1:] {
		if run, ok := m.research.traces.get(city, other, runID); ok {
			run.FeatureID = id
			return m.joinUnifiedJob(run), true
		}
	}
	stored, jobs := m.storedTraces(city, id)
	for _, run := range m.unifiedHistory(city, id, stored, jobs) {
		if run.RunID != runID {
			continue
		}
		if card, ok := m.Feature(city, id); ok {
			run.TargetName, run.TargetAddress = safeTraceText(card.Properties.Name, 160), safeTraceText(card.Properties.Address, 200)
		}
		return run, true
	}
	return TraceRun{}, false
}

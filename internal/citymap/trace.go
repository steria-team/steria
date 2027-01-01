package citymap

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const traceRetention = 90 * 24 * time.Hour
const maxTraces = 500
const maxTracesPerFeature = 20
const maxTraceBytes = 96 << 10
const maxTraceRetrievals = 4
const maxTraceResults = 12

type TraceSummary struct {
	ResearchScope     string `json:"research_scope,omitempty"`
	ResearchAccuracy  string `json:"research_accuracy,omitempty"`
	ResearchAlgorithm string `json:"research_algorithm,omitempty"`
	// UnifiedMode says what started a run of the common search: the free read
	// of known sources, the automatic one on opening a card, or the button.
	UnifiedMode      string     `json:"unified_mode,omitempty"`
	Reconstructed    bool       `json:"reconstructed,omitempty"`
	RunID            string     `json:"run_id"`
	FeatureID        string     `json:"feature_id"`
	City             string     `json:"city"`
	Status           string     `json:"status"`
	Stage            string     `json:"stage"`
	AlgorithmVersion int        `json:"algorithm_version"`
	StartedAt        time.Time  `json:"started_at"`
	FinishedAt       *time.Time `json:"finished_at,omitempty"`
	DurationMS       *int64     `json:"duration_ms,omitempty"`
	PhotoOnly        bool       `json:"photo_only,omitempty"`
	Refresh          bool       `json:"refresh,omitempty"`
}
type TraceEvent struct {
	Stage     string    `json:"stage"`
	Status    string    `json:"status"`
	At        time.Time `json:"at"`
	ElapsedMS int64     `json:"elapsed_ms"`
}
type TraceFact struct {
	Field        string `json:"field"`
	Value        string `json:"value"`
	SourceURL    string `json:"source_url,omitempty"`
	Decision     string `json:"decision"`
	Reason       string `json:"reason"`
	StrictReason string `json:"strict_reason,omitempty"`
	Confidence   string `json:"confidence,omitempty"`
	// Precision names how the value was read; Excerpt is the short literal
	// record it was read from, for the owner to compare with the page.
	Precision   string `json:"precision,omitempty"`
	Excerpt     string `json:"excerpt,omitempty"`
	SourceTitle string `json:"source_title,omitempty"`
}
type TracePhoto struct {
	Page      string `json:"page,omitempty"`
	License   string `json:"license,omitempty"`
	Decision  string `json:"decision"`
	Reason    string `json:"reason"`
	DistanceM *int   `json:"distance_m,omitempty"`
}
type TraceError struct {
	Stage        string    `json:"stage"`
	Code         string    `json:"code"`
	At           time.Time `json:"at"`
	HTTPStatus   int       `json:"http_status,omitempty"`
	ProviderCode string    `json:"provider_code,omitempty"`
	Operation    string    `json:"operation,omitempty"`
	RefusalCause string    `json:"refusal_cause,omitempty"`
}
type TraceRetrievalResult struct {
	URL          string `json:"url,omitempty"`
	Title        string `json:"title,omitempty"`
	SourceOrigin string `json:"source_origin,omitempty"`
	URLRedacted  bool   `json:"url_redacted,omitempty"`
	Decision     string `json:"decision"`
	Reason       string `json:"reason"`
	DurationMS   int64  `json:"duration_ms,omitempty"`
	// Fields lists what the opened page gave, empty if nothing was accepted.
	Fields []string `json:"fields,omitempty"`
	// Searched is the short search text in which a year was looked for, when
	// the page itself may not be opened (MoscowMap).
	Searched []string `json:"searched,omitempty"`
}
type TraceRetrieval struct {
	Kind          string                 `json:"kind,omitempty"`
	Language      string                 `json:"language"`
	Query         string                 `json:"query"`
	DurationMS    int64                  `json:"duration_ms"`
	Status        string                 `json:"status"`
	Reason        string                 `json:"reason,omitempty"`
	HTTPStatus    int                    `json:"http_status,omitempty"`
	ProviderCode  string                 `json:"provider_code,omitempty"`
	SearchXMLCode int                    `json:"search_xml_code,omitempty"`
	Results       []TraceRetrievalResult `json:"results"`
}
type TraceRun struct {
	ExtractionModel string `json:"extraction_model,omitempty"`
	TraceSummary
	JobID           string              `json:"job_id,omitempty"`
	TargetName      string              `json:"target_name,omitempty"`
	TargetAddress   string              `json:"target_address,omitempty"`
	RequestedFields []string            `json:"requested_fields,omitempty"`
	Calls           []UnifiedCall       `json:"calls,omitempty"`
	Diagnostics     *UnifiedDiagnostics `json:"diagnostics,omitempty"`
	Events          []TraceEvent        `json:"events"`
	RawAIAnswer     string              `json:"raw_ai_answer,omitempty"`
	RawTruncated    bool                `json:"raw_truncated,omitempty"`
	RawStatus       string              `json:"raw_status,omitempty"`
	Facts           []TraceFact         `json:"facts"`
	Photos          []TracePhoto        `json:"photos"`
	Errors          []TraceError        `json:"errors"`
	SavedSiteFacts  map[string]Fact     `json:"saved_site_facts,omitempty"`
	SavedFacts      map[string]Fact     `json:"saved_facts"`
	PhotoStatus     string              `json:"photo_status"`
	Retrieval       []TraceRetrieval    `json:"retrieval,omitempty"`
}
type TracePage struct {
	Runs       []TraceSummary `json:"runs"`
	Total      int            `json:"total"`
	NextOffset *int           `json:"next_offset,omitempty"`
}
type traceStore struct {
	mu   sync.Mutex
	dir  string
	now  func() time.Time
	runs map[string]TraceRun
}
type TraceRecorder struct {
	store *traceStore
	id    string
}

func validRunID(id string) bool {
	if len(id) != 32 {
		return false
	}
	b, e := hex.DecodeString(id)
	return e == nil && len(b) == 16 && strings.ToLower(id) == id
}
func openTraceStore(dir string, now func() time.Time, records map[string]record) (*traceStore, error) {
	directory := filepath.Join(dir, "research-traces")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	s := &traceStore{dir: directory, now: now, runs: map[string]TraceRun{}}
	files, err := os.ReadDir(directory)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || !validRunID(id) || f.IsDir() || f.Type()&os.ModeSymlink != 0 {
			continue
		}
		file, err := os.Open(filepath.Join(directory, f.Name()))
		if err != nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(file, maxTraceBytes+1))
		file.Close()
		var run TraceRun
		if err != nil || len(raw) > maxTraceBytes || json.Unmarshal(raw, &run) != nil || run.RunID != id || !validID.MatchString(run.FeatureID) || !validTraceCity(run.City) || !validTraceStage(run.Stage) || !validTraceStatus(run.Status) || run.StartedAt.IsZero() {
			continue
		}
		// Only our sanitized versioned schema is read. Invalid files are not
		// exposed, deleted or silently interpreted as provider responses.
		if run.RawAIAnswer != "" {
			rawText, redacted, status := sanitizeRawAnswer(run.RawAIAnswer)
			run.RawAIAnswer, run.RawStatus = rawText, status
			run.RawTruncated = run.RawTruncated || redacted
		}
		if run.ResearchAccuracy != "strict" && run.ResearchAccuracy != "balanced" && run.ResearchAccuracy != "expanded" {
			run.ResearchAccuracy = ""
		}
		if run.ResearchAlgorithm != "managed" && run.ResearchAlgorithm != "classic" && run.ResearchAlgorithm != "unified" {
			run.ResearchAlgorithm = ""
		}
		run.UnifiedMode = safeUnifiedMode(run.UnifiedMode)
		run.TargetName = safeTraceText(run.TargetName, 160)
		run.TargetAddress = safeTraceText(run.TargetAddress, 200)
		run.RequestedFields = safeTraceFields(run.RequestedFields)
		// Costs and counters belong to the job journal and are joined on read.
		run.Calls, run.Diagnostics, run.Reconstructed = nil, nil, false
		if !validRunID(run.JobID) {
			run.JobID = ""
		}
		run.Events = run.Events[:min(24, len(run.Events))]
		for i, e := range run.Events {
			if !validTraceStage(e.Stage) {
				e.Stage = "research"
			}
			switch e.Status {
			case "started", "completed", "failed", "skipped":
			default:
				e.Status = "started"
			}
			run.Events[i] = e
		}
		run.Facts = run.Facts[:min(16, len(run.Facts))]
		run.Photos = run.Photos[:min(16, len(run.Photos))]
		run.Errors = run.Errors[:min(16, len(run.Errors))]
		for i, f := range run.Facts {
			run.Facts[i] = sanitizeTraceFact(f)
		}
		for i, p := range run.Photos {
			p.Page = safeTraceURL(p.Page)
			p.License = safeTraceText(p.License, 80)
			p.Decision = safePhotoDecision(p.Decision)
			p.Reason = safeTraceReason(p.Reason)
			run.Photos[i] = p
		}
		for i, e := range run.Errors {
			run.Errors[i] = sanitizeTraceError(e)
		}
		if run.ExtractionModel != "aliceai-llm-flash" {
			run.ExtractionModel = ""
		}
		run.SavedFacts = safeSavedFacts(run.SavedFacts)
		run.SavedSiteFacts = safeSavedFacts(normalizeSiteFacts(run.SavedSiteFacts))
		if run.ResearchScope != "site" && run.ResearchScope != "building" {
			run.ResearchScope = ""
		}
		run.Retrieval = run.Retrieval[:min(maxTraceRetrievals, len(run.Retrieval))]
		for i, q := range run.Retrieval {
			run.Retrieval[i] = sanitizeStoredRetrieval(q)
		}
		s.runs[id] = run
	}
	// An interrupted request may already have consumed paid work. Mark it
	// failed for review; never re-run it on startup.
	for id, run := range s.runs {
		if run.Status == "queued" || run.Status == "researching" {
			now := s.now().UTC()
			k := key(run.City, run.FeatureID)
			if run.ResearchScope == "site" {
				k = siteKey(run.City, run.FeatureID)
			}
			rec := records[k]
			// Only this exact run's terminal card commit is evidence of its result.
			// An older run or a reservation is never inferred from newer card facts.
			if rec.TraceRunID == id && rec.TraceCommitted && !rec.TraceFinishedAt.IsZero() &&
				(rec.Stage == "done" || rec.Stage == "failed") {
				status := rec.Status
				if rec.Stage == "failed" {
					status = "failed"
					stage := rec.TraceErrorStage
					if !validTraceStage(stage) {
						stage = run.Stage
					}
					code := safeTraceReason(rec.Reason)
					already := false
					for _, e := range run.Errors {
						if e.Code == code && e.Stage == stage {
							already = true
							break
						}
					}
					if !already && len(run.Errors) < 16 {
						run.Errors = append(run.Errors, TraceError{Stage: stage, Code: code, At: rec.TraceFinishedAt})
					}
				}
				finishTrace(&run, rec.TraceFinishedAt, status, rec.Info, photoStatusFor(rec))
			} else {
				if len(run.Errors) < 16 {
					run.Errors = append(run.Errors, TraceError{Stage: run.Stage, Code: "interrupted_unknown", At: now})
				}
				saved := run.SavedFacts
				if run.ResearchScope == "site" {
					saved = run.SavedSiteFacts
				}
				finishTrace(&run, now, "failed", saved, run.PhotoStatus)
			}
			if err := s.save(run); err == nil {
				s.runs[id] = run
			} else {
				return nil, err
			}
		}
	}
	s.prune()
	return s, nil
}
func (s *traceStore) save(run TraceRun) error {
	raw, err := json.Marshal(run)
	if err != nil {
		return err
	}
	if len(raw) > maxTraceBytes {
		return errors.New("trace too large")
	}
	tmp, err := os.CreateTemp(s.dir, ".trace-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(s.dir, run.RunID+".json")); err != nil {
		return err
	}
	dir, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// prune runs under the store lock (startup is single threaded). Active runs
// are never removed. File-per-run bounds both writes and owner list size.
func (s *traceStore) prune() {
	var done []TraceSummary
	for _, run := range s.runs {
		if run.Status != "queued" && run.Status != "researching" {
			done = append(done, run.TraceSummary)
		}
	}
	slices.SortFunc(done, func(a, b TraceSummary) int {
		if d := b.StartedAt.Compare(a.StartedAt); d != 0 {
			return d
		}
		return strings.Compare(a.RunID, b.RunID)
	})
	count := map[string]int{}
	for i, run := range done {
		key := run.City + "/" + run.FeatureID
		count[key]++
		if i >= maxTraces || count[key] > maxTracesPerFeature || s.now().Sub(run.StartedAt) > traceRetention {
			if err := os.Remove(filepath.Join(s.dir, run.RunID+".json")); err == nil || os.IsNotExist(err) {
				delete(s.runs, run.RunID)
			}
		}
	}
}
func (s *traceStore) begin(req ResearchRequest, version int, initialFacts map[string]Fact, initialPhotoStatus string) *TraceRecorder {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil
	}
	id := hex.EncodeToString(raw[:])
	now := s.now().UTC()
	algorithm := "classic"
	if req.Managed {
		algorithm = "managed"
	}
	if req.UnifiedMode != "" {
		algorithm = "unified"
	}
	run := TraceRun{TraceSummary: TraceSummary{ResearchScope: req.Scope, ResearchAccuracy: req.Accuracy, ResearchAlgorithm: algorithm, UnifiedMode: safeUnifiedMode(req.UnifiedMode), RunID: id, FeatureID: req.ID, City: req.City, Status: "queued", Stage: "queued", AlgorithmVersion: version, StartedAt: now, PhotoOnly: req.PhotoOnly, Refresh: req.Refresh},
		Events: []TraceEvent{{Stage: "queued", Status: "started", At: now}}, Facts: []TraceFact{}, Photos: []TracePhoto{}, Errors: []TraceError{}, SavedFacts: safeSavedFacts(initialFacts), PhotoStatus: initialPhotoStatus}
	run.TargetName, run.TargetAddress = safeTraceText(req.Name, 160), safeTraceText(req.Address, 200)
	run.RequestedFields = safeTraceFields(req.UnifiedFields)
	if req.Scope == "site" {
		run.SavedSiteFacts = safeSavedFacts(normalizeSiteFacts(initialFacts))
		run.SavedFacts = nil
	}
	if err := s.save(run); err != nil {
		return nil
	}
	s.runs[id] = run
	s.prune()
	return &TraceRecorder{store: s, id: id}
}
func (r *TraceRecorder) ID() string {
	if r == nil {
		return ""
	}
	return r.id
}
func (r *TraceRecorder) update(fn func(*TraceRun)) {
	if r == nil {
		return
	}
	s := r.store
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[r.id]
	if !ok {
		return
	}
	if run.Status != "queued" && run.Status != "researching" {
		return
	}
	fn(&run)
	if err := s.save(run); err != nil {
		fmt.Fprintln(os.Stderr, "research trace could not be persisted")
		return
	}
	s.runs[r.id] = run
}
func validTraceStatus(status string) bool {
	switch status {
	case "queued", "researching", "known", "partial", "not_found", "failed":
		return true
	}
	return false
}
func validTraceStage(stage string) bool {
	switch stage {
	case "queued", "identification", "free_sources", "research", "searching_web", "reading_sources", "extracting", "checking_sources", "photos", "saving", "done", "failed":
		return true
	}
	return false
}
func (r *TraceRecorder) Stage(stage string) {
	if !validTraceStage(stage) || stage == "done" || stage == "failed" {
		return
	}
	r.update(func(run *TraceRun) {
		if run.Stage == stage {
			return
		}
		now := r.store.now().UTC()
		run.Status = "researching"
		run.Stage = stage
		if len(run.Events) < 24 {
			run.Events = append(run.Events, TraceEvent{Stage: stage, Status: "started", At: now, ElapsedMS: max(0, now.Sub(run.StartedAt).Milliseconds())})
		}
	})
}

// Skip records actual work deliberately not executed (cache reuse or
// photo-only request), without changing the active stage.
func (r *TraceRecorder) Skip(stage string) {
	if !validTraceStage(stage) {
		return
	}
	r.update(func(run *TraceRun) {
		now := r.store.now().UTC()
		if len(run.Events) < 24 {
			run.Events = append(run.Events, TraceEvent{Stage: stage, Status: "skipped", At: now, ElapsedMS: max(0, now.Sub(run.StartedAt).Milliseconds())})
		}
	})
}
func validTraceCity(city string) bool {
	return city == "spb" || city == "samui" || city == "msk" || city == "bangkok" || city == NYCCityID
}

// Persisted records already have their source paths removed. Revalidate
// an origin label rather than trying to recover the omitted original URL.
func sanitizeStoredRetrieval(q TraceRetrieval) TraceRetrieval {
	old := slices.Clone(q.Results[:min(maxTraceResults, len(q.Results))])
	q = sanitizeRetrieval(q)
	for i, stored := range old {
		if stored.URL == "" && stored.URLRedacted {
			q.Results[i].URLRedacted = true
			q.Results[i].SourceOrigin = safeStoredTraceOrigin(stored.SourceOrigin)
		}
	}
	return q
}

func sanitizeRetrieval(q TraceRetrieval) TraceRetrieval {
	if q.Language != "en" && q.Language != "th" && q.Language != "ru" {
		q.Language = "unknown"
	}
	q.Query = safeTraceText(q.Query, 400)
	if q.Kind != "known_sources" {
		q.Kind = ""
	}
	q.DurationMS = max(0, min(q.DurationMS, 120000))
	if q.Status != "completed" && q.Status != "failed" {
		q.Status = "failed"
	}
	if q.Reason != "" {
		q.Reason = safeTraceReason(q.Reason)
	}
	if q.HTTPStatus < 100 || q.HTTPStatus > 599 {
		q.HTTPStatus = 0
	}
	if q.SearchXMLCode < 1 || q.SearchXMLCode > 99999 || q.HTTPStatus != 200 {
		q.SearchXMLCode = 0
	}
	switch q.ProviderCode {
	case "", "invalid_argument", "invalid_request_error", "invalid_prompt", "permission_denied", "unauthenticated", "resource_exhausted", "rate_limit_exceeded", "insufficient_quota", "content_filter", "content_policy_violation", "image_content_policy_violation", "cancelled", "unknown", "deadline_exceeded", "not_found", "already_exists", "failed_precondition", "aborted", "out_of_range", "unimplemented", "internal", "unavailable", "data_loss", "server_error":
	default:
		q.ProviderCode = ""
	}
	q.Results = q.Results[:min(maxTraceResults, len(q.Results))]
	for i, result := range q.Results {
		raw := result.URL
		result.URL = safeTraceURL(raw)
		// Always derive these fields from the original candidate URL; never
		// admit caller-supplied labels or origins into the durable trace.
		result.SourceOrigin = ""
		result.URLRedacted = raw != "" && result.URL == ""
		if result.URLRedacted {
			result.SourceOrigin = safeRedactedTraceOrigin(raw)
		}
		switch result.Decision {
		case "selected", "discovery_only", "rejected":
		default:
			result.Decision = "rejected"
		}
		result.Reason = safeTraceReason(result.Reason)
		result.Title = safeTraceText(result.Title, 160)
		result.Fields = safeTraceFields(result.Fields)
		result.Searched = append([]string(nil), result.Searched[:min(6, len(result.Searched))]...)
		for i, text := range result.Searched {
			result.Searched[i] = safeTraceText(text, 600)
		}
		result.DurationMS = max(0, min(result.DurationMS, 120000))
		q.Results[i] = result
	}
	return q
}
func (r *TraceRecorder) Retrieval(q TraceRetrieval) {
	r.update(func(run *TraceRun) {
		if len(run.Retrieval) < maxTraceRetrievals {
			run.Retrieval = append(run.Retrieval, sanitizeRetrieval(q))
		}
	})
}
func (r *TraceRecorder) ExtractionStarted() {
	r.update(func(run *TraceRun) { run.ExtractionModel = "aliceai-llm-flash" })
}
func (r *TraceRecorder) RawAnswer(answer string) {
	// The only input is the provider's output text. Never pass request
	// prompts, HTTP envelopes, reasoning text or headers here.
	r.update(func(run *TraceRun) { run.RawAIAnswer, run.RawTruncated, run.RawStatus = sanitizeRawAnswer(answer) })
}
func (r *TraceRecorder) Facts(facts []TraceFact) {
	r.update(func(run *TraceRun) {
		for _, f := range facts[:min(len(facts), 16)] {
			if len(run.Facts) >= 16 {
				break
			}
			run.Facts = append(run.Facts, sanitizeTraceFact(f))
		}
	})
}
func (r *TraceRecorder) Photos(photos []TracePhoto) {
	r.update(func(run *TraceRun) {
		for _, p := range photos[:min(len(photos), 16)] {
			if len(run.Photos) >= 16 {
				break
			}
			p.Page = safeTraceURL(p.Page)
			p.License = safeTraceText(p.License, 80)
			p.Decision = safePhotoDecision(p.Decision)
			p.Reason = safeTraceReason(p.Reason)
			run.Photos = append(run.Photos, p)
		}
	})
}
func (r *TraceRecorder) Error(stage, code string) {
	r.ProviderError(TraceError{Stage: stage, Code: code})
}
func (r *TraceRecorder) ProviderError(d TraceError) {
	d = sanitizeTraceError(d)
	r.update(func(run *TraceRun) {
		if len(run.Errors) < 16 {
			d.At = r.store.now().UTC()
			run.Errors = append(run.Errors, d)
		}
	})
}
func finishTrace(run *TraceRun, now time.Time, status string, saved map[string]Fact, photoStatus string) {
	switch status {
	case "known", "partial", "not_found", "failed":
	default:
		status = "failed"
	}
	run.Status = status
	run.Stage = "done"
	eventStatus := "completed"
	if status == "failed" {
		run.Stage = "failed"
		eventStatus = "failed"
	}
	duration := max(0, now.Sub(run.StartedAt).Milliseconds())
	run.FinishedAt = &now
	run.DurationMS = &duration
	run.Events = append(run.Events, TraceEvent{Stage: run.Stage, Status: eventStatus, At: now, ElapsedMS: duration})
	if run.ResearchScope == "site" {
		run.SavedSiteFacts = safeSavedFacts(normalizeSiteFacts(saved))
		run.SavedFacts = nil
		run.PhotoStatus = "not_tried"
	} else {
		run.SavedFacts = safeSavedFacts(saved)
		run.PhotoStatus = photoStatus
	}
}
func (r *TraceRecorder) Finish(status string, saved map[string]Fact, photoStatus string) {
	if r == nil {
		return
	}
	r.update(func(run *TraceRun) { finishTrace(run, r.store.now().UTC(), status, saved, photoStatus) })
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	r.store.prune()
}
func (s *traceStore) list(city, id string, offset, limit int) TracePage {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []TraceSummary{}
	for _, r := range s.runs {
		if r.City == city && r.FeatureID == id {
			out = append(out, r.TraceSummary)
		}
	}
	slices.SortFunc(out, func(a, b TraceSummary) int {
		if d := b.StartedAt.Compare(a.StartedAt); d != 0 {
			return d
		}
		return strings.Compare(a.RunID, b.RunID)
	})
	total := len(out)
	start := min(max(0, offset), total)
	end := min(total, start+min(max(1, limit), 100))
	page := TracePage{Runs: out[start:end], Total: total}
	if end < total {
		page.NextOffset = &end
	}
	return page
}
func (s *traceStore) get(city, id, runID string) (TraceRun, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[runID]
	if !ok || run.City != city || run.FeatureID != id {
		return TraceRun{}, false
	}
	// Clone mutable slices and maps before handing them to JSON encoding.
	run.Events = slices.Clone(run.Events)
	run.Facts = slices.Clone(run.Facts)
	run.Photos = slices.Clone(run.Photos)
	run.Errors = slices.Clone(run.Errors)
	run.SavedFacts = maps.Clone(run.SavedFacts)
	run.SavedSiteFacts = maps.Clone(run.SavedSiteFacts)
	run.Retrieval = slices.Clone(run.Retrieval)
	for i := range run.Retrieval {
		run.Retrieval[i].Results = slices.Clone(run.Retrieval[i].Results)
	}
	return run, true
}
func (m *Map) TraceAvailable() bool { return m.research != nil && m.research.traces != nil }
func (m *Map) TraceList(city, id string, offset, limit int) (TracePage, bool) {
	if _, ok := m.Feature(city, id); !ok || !m.TraceAvailable() {
		return TracePage{}, false
	}
	return m.withUnifiedHistory(CityID(city), id, offset, limit), true
}
func (m *Map) TraceDetail(city, id, runID string) (TraceRun, bool) {
	if !validRunID(runID) || !m.TraceAvailable() {
		return TraceRun{}, false
	}
	if run, ok := m.research.traces.get(CityID(city), id, runID); ok {
		return m.joinUnifiedJob(run), true
	}
	return m.unifiedHistoryRun(CityID(city), id, runID)
}

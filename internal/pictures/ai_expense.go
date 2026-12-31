package pictures

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

// The persistent store accounts for provider HTTP dispatches, not successful
// drawings or application attempts. Each begin event is fsynced before a
// request may be sent. A started request lacking a terminal event remains
// unknown after restart. The older job/pilot ledgers are guards or estimates
// and must never be added to this journal's totals.
var ErrAIExpenseUnavailable = errors.New("AI expense journal unavailable")
var ErrAIExpenseUnknown = errors.New("AI expense outcome unknown")
var errAIExpenseLockBusy = errors.New("AI expense journal lock busy")

const aiExpenseTariffVersion = "2026-12-31-RUB-VAT"
const aiExpenseMaxCalls = 50000
const aiExpenseMaxBytes int64 = 128 << 20

type AIExpenseCall struct {
	ID                   string     `json:"id"`
	Operation            string     `json:"operation"`
	Workflow             string     `json:"workflow"`
	UnifiedJobID         string     `json:"unified_job_id,omitempty"`
	ExperimentID         string     `json:"experiment_id,omitempty"`
	TariffVersion        string     `json:"tariff_version"`
	StartedAt            time.Time  `json:"started_at"`
	FinishedAt           *time.Time `json:"finished_at,omitempty"`
	Outcome              string     `json:"outcome"`
	Result               string     `json:"result"`
	HTTPStatus           int        `json:"http_status,omitempty"`
	PriceStatus          string     `json:"price_status"`
	ReservedMilliRub     *int64     `json:"reserved_milli_rub,omitempty"`
	EstimatedMilliRub    *int64     `json:"estimated_milli_rub,omitempty"`
	ActualMilliRub       *int64     `json:"actual_milli_rub"`
	InputTokens          *int64     `json:"input_tokens,omitempty"`
	OutputTokens         *int64     `json:"output_tokens,omitempty"`
	CachedTokens         *int64     `json:"cached_tokens,omitempty"`
	ToolTokens           *int64     `json:"tool_tokens,omitempty"`
	ObservedWebToolCalls *int64     `json:"observed_web_tool_calls,omitempty"`
}

type AIExpenseOperationSummary struct {
	Operation               string `json:"operation"`
	CallCount               int    `json:"call_count"`
	ReservedMilliRub        int64  `json:"reserved_milli_rub"`
	EstimatedMilliRub       int64  `json:"estimated_milli_rub"`
	UnknownExposureMilliRub int64  `json:"unknown_exposure_milli_rub"`
	UnpricedCallCount       int    `json:"unpriced_call_count"`
}

type AIExpenseSummary struct {
	Day                     string                      `json:"day"`
	Currency                string                      `json:"currency"`
	CoverageStartedAt       time.Time                   `json:"coverage_started_at"`
	HistoricalComplete      bool                        `json:"historical_complete"`
	CallCount               int                         `json:"call_count"`
	ReservedMilliRub        int64                       `json:"reserved_milli_rub"`
	EstimatedMilliRub       int64                       `json:"estimated_milli_rub"`
	ActualMilliRub          *int64                      `json:"actual_milli_rub"`
	UnknownExposureMilliRub int64                       `json:"unknown_exposure_milli_rub"`
	UnpricedCallCount       int                         `json:"unpriced_call_count"`
	ByOperation             []AIExpenseOperationSummary `json:"by_operation"`
	Calls                   []AIExpenseCall             `json:"calls"`
	NextOffset              *int                        `json:"next_offset"`
}

// Each line is an immutable event. Store only explicit safe enums, opaque
// call IDs, timestamps, counters and price estimates, not prompts, inputs,
// responses, sources, provider account identifiers or personal data.
type aiExpenseEvent struct {
	Kind      string         `json:"kind"`
	Version   int            `json:"version,omitempty"`
	StartedAt *time.Time     `json:"coverage_started_at,omitempty"`
	Call      *AIExpenseCall `json:"call,omitempty"`
}

type AIExpenseLedger struct {
	mu      sync.Mutex
	file    *os.File
	lock    *os.File
	started time.Time
	now     func() time.Time
	calls   map[string]AIExpenseCall
	order   []string
	size    int64
	broken  bool
	closed  bool
}

type aiExpenseWorkflowKey struct{}

func withAIExpenseWorkflow(ctx context.Context, workflow string) context.Context {
	if !validAIExpenseWorkflow(workflow) {
		workflow = "unspecified"
	}
	return context.WithValue(ctx, aiExpenseWorkflowKey{}, workflow)
}

func aiExpenseWorkflow(ctx context.Context) string {
	if v, ok := ctx.Value(aiExpenseWorkflowKey{}).(string); ok && validAIExpenseWorkflow(v) {
		return v
	}
	return "unspecified"
}

func validAIExpenseWorkflow(s string) bool {
	switch s {
	case "drawing_classic", "drawing_beta", "drawing_approximate", "drawing_night_approximate", "drawing_night_geometry", "purpose", "biography", "city_purpose", "city_research", "managed_research", "moscow_pilot", "msk_photo_experiment", "msk_photo_experiment_v2", mskSmartWorkflow, mskPDFWorkflow, "photo_discovery", "unified_research", "unspecified":
		return true
	}
	return false
}

func validAIExpenseOperation(s string) bool {
	switch s {
	case "drawing_image", "vision_study", "text_review", "web_research", "photo_search", "web_search", mskSmartOperation, "flash_extract":
		return true
	}
	return false
}

func validAIExpenseResult(s string) bool {
	switch s {
	case "pending", "response_received", "invalid_response", "provider_rejected", "body_incomplete", "network_unknown", "interrupted_unknown", "provider_incomplete", "provider_filtered", "empty_answer":
		return true
	}
	return false
}

func validAIExpenseCount(v *int64) bool {
	return v == nil || (*v >= 0 && *v <= 1000000000)
}

func validAIExpenseCall(c AIExpenseCall) bool {
	id, e := hex.DecodeString(c.ID)
	if e != nil || len(id) != 16 || c.StartedAt.IsZero() || !validAIExpenseOperation(c.Operation) || !validAIExpenseWorkflow(c.Workflow) || c.TariffVersion == "" || len(c.TariffVersion) > 40 || !validAIExpenseResult(c.Result) {
		return false
	}
	if c.UnifiedJobID != "" {
		jobID, err := hex.DecodeString(c.UnifiedJobID)
		if err != nil || len(jobID) != 16 || c.Workflow != "unified_research" {
			return false
		}
	}
	if c.Workflow == mskSmartWorkflow || c.Workflow == mskPDFWorkflow || c.Operation == mskSmartOperation || c.ExperimentID != "" {
		if c.UnifiedJobID != "" || c.ReservedMilliRub == nil {
			return false
		}
		switch c.Workflow {
		case mskSmartWorkflow:
			if c.Operation != mskSmartOperation || !validMskSmartID(c.ExperimentID) || *c.ReservedMilliRub != mskSmartReserve {
				return false
			}
		case mskPDFWorkflow:
			if c.Operation != "web_search" || !validMskPDFID(c.ExperimentID) || *c.ReservedMilliRub != mskPDFReserve {
				return false
			}
		default:
			return false
		}
	}
	if c.ActualMilliRub != nil { // no authoritative per-request billing response exists yet
		return false
	}
	for _, v := range []*int64{c.ReservedMilliRub, c.EstimatedMilliRub, c.InputTokens, c.OutputTokens, c.CachedTokens, c.ToolTokens, c.ObservedWebToolCalls} {
		if !validAIExpenseCount(v) {
			return false
		}
	}
	switch c.Outcome {
	case "reserved":
		return c.FinishedAt == nil && c.EstimatedMilliRub == nil && c.HTTPStatus == 0 && c.PriceStatus == "reserved" && c.Result == "pending"
	case "observed", "rejected", "unknown":
		if c.FinishedAt == nil || c.FinishedAt.Before(c.StartedAt) || c.Result == "pending" || c.HTTPStatus < 0 || c.HTTPStatus > 599 || c.HTTPStatus > 0 && c.HTTPStatus < 100 {
			return false
		}
		return (c.PriceStatus == "estimated" || c.PriceStatus == "partial") && c.EstimatedMilliRub != nil || c.PriceStatus == "unknown" && c.EstimatedMilliRub == nil
	}
	return false
}

func OpenAIExpenseLedger(dir string) (*AIExpenseLedger, error) {
	if dir == "" {
		return nil, ErrAIExpenseUnavailable
	}
	lock, err := lockAIExpenses(filepath.Join(dir, "ai-expenses-v1.lock"))
	if err != nil {
		return nil, err
	}
	l := &AIExpenseLedger{lock: lock, now: time.Now, calls: map[string]AIExpenseCall{}}
	success := false
	defer func() {
		if !success {
			l.Close()
		}
	}()
	path := filepath.Join(dir, "ai-expenses-v1.jsonl")
	l.file, err = os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0600)
	if errors.Is(err, os.ErrNotExist) {
		l.file, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR|os.O_APPEND, 0600)
		if err != nil {
			return nil, ErrAIExpenseUnavailable
		}
		l.started = l.now().UTC()
		if err = l.append(aiExpenseEvent{Kind: "header", Version: 1, StartedAt: &l.started}); err != nil {
			return nil, err
		}
		parent, e := os.Open(dir)
		if e != nil {
			return nil, ErrAIExpenseUnavailable
		}
		e = parent.Sync()
		parent.Close()
		if e != nil {
			return nil, ErrAIExpenseUnavailable
		}
	} else {
		if err != nil || l.reload() != nil {
			return nil, ErrAIExpenseUnavailable
		}
	}
	// Persist the recovery outcome before any new dispatch. Do not retry
	// anything merely because the old process did not record an answer.
	for _, id := range l.order {
		c := l.calls[id]
		if c.Outcome == "reserved" {
			at := l.now().UTC()
			if at.Before(c.StartedAt) {
				at = c.StartedAt
			}
			c.Outcome, c.Result, c.PriceStatus, c.FinishedAt = "unknown", "interrupted_unknown", "unknown", &at
			if err = l.append(aiExpenseEvent{Kind: "finish", Call: &c}); err != nil {
				return nil, err
			}
			l.calls[id] = c
		}
	}
	success = true
	return l, nil
}

func (l *AIExpenseLedger) reload() error {
	info, err := l.file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > aiExpenseMaxBytes {
		return ErrAIExpenseUnavailable
	}
	l.size = info.Size()
	var end [1]byte
	if _, err = l.file.ReadAt(end[:], l.size-1); err != nil || end[0] != '\n' {
		// An incomplete or corrupt WAL tail is never silently discarded.
		return ErrAIExpenseUnavailable
	}
	if _, err = l.file.Seek(0, io.SeekStart); err != nil {
		return ErrAIExpenseUnavailable
	}
	reader := bufio.NewScanner(l.file)
	reader.Buffer(make([]byte, 4096), 8192)
	first := true
	for reader.Scan() {
		var event aiExpenseEvent
		if json.Unmarshal(reader.Bytes(), &event) != nil {
			return ErrAIExpenseUnavailable
		}
		if first {
			first = false
			if event.Kind != "header" || event.Version != 1 || event.StartedAt == nil || event.StartedAt.IsZero() || event.Call != nil {
				return ErrAIExpenseUnavailable
			}
			l.started = event.StartedAt.UTC()
			continue
		}
		if event.Call == nil || !validAIExpenseCall(*event.Call) || event.Call.StartedAt.Before(l.started) {
			return ErrAIExpenseUnavailable
		}
		c := *event.Call
		old, exists := l.calls[c.ID]
		switch event.Kind {
		case "begin":
			if exists || c.Outcome != "reserved" || len(l.order) >= aiExpenseMaxCalls {
				return ErrAIExpenseUnavailable
			}
			if c.ExperimentID != "" {
				for _, previous := range l.calls {
					if previous.ExperimentID == c.ExperimentID {
						return ErrAIExpenseUnavailable
					}
				}
			}
			l.order = append(l.order, c.ID)
		case "finish":
			if !exists || old.Outcome != "reserved" || c.Outcome == "reserved" || old.Operation != c.Operation || old.Workflow != c.Workflow || old.UnifiedJobID != c.UnifiedJobID || old.ExperimentID != c.ExperimentID || old.TariffVersion != c.TariffVersion || !old.StartedAt.Equal(c.StartedAt) || !sameExpenseNumber(old.ReservedMilliRub, c.ReservedMilliRub) {
				return ErrAIExpenseUnavailable
			}
		default:
			return ErrAIExpenseUnavailable
		}
		l.calls[c.ID] = c
	}
	if first || reader.Err() != nil {
		return ErrAIExpenseUnavailable
	}
	return nil
}

func copyExpenseNumber(n *int64) *int64 {
	if n == nil {
		return nil
	}
	value := *n
	return &value
}

func cloneAIExpenseCall(c AIExpenseCall) AIExpenseCall {
	c.ReservedMilliRub = copyExpenseNumber(c.ReservedMilliRub)
	c.EstimatedMilliRub = copyExpenseNumber(c.EstimatedMilliRub)
	c.ActualMilliRub = copyExpenseNumber(c.ActualMilliRub)
	c.InputTokens = copyExpenseNumber(c.InputTokens)
	c.OutputTokens = copyExpenseNumber(c.OutputTokens)
	c.CachedTokens = copyExpenseNumber(c.CachedTokens)
	c.ToolTokens = copyExpenseNumber(c.ToolTokens)
	c.ObservedWebToolCalls = copyExpenseNumber(c.ObservedWebToolCalls)
	if c.FinishedAt != nil {
		at := *c.FinishedAt
		c.FinishedAt = &at
	}
	return c
}

func sameExpenseNumber(a, b *int64) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func (l *AIExpenseLedger) append(event aiExpenseEvent) error {
	if l == nil || l.file == nil || l.broken || l.closed {
		return ErrAIExpenseUnavailable
	}
	data, err := json.Marshal(event)
	if err == nil {
		data = append(data, '\n')
		if l.size+int64(len(data)) > aiExpenseMaxBytes {
			err = ErrAIExpenseUnavailable
		} else if n, e := l.file.Write(data); e != nil || n != len(data) {
			err = ErrAIExpenseUnavailable
		} else {
			err = l.file.Sync()
		}
	}
	if err != nil {
		l.broken = true
		return ErrAIExpenseUnavailable
	}
	l.size += int64(len(data))
	return nil
}

type aiExpenseSpec struct {
	operation string
	reserved  *int64
}

type aiExpenseFinish func(status int, answer []byte, incomplete bool) error

func (l *AIExpenseLedger) begin(ctx context.Context, spec aiExpenseSpec) (aiExpenseFinish, error) {
	if l == nil || !validAIExpenseOperation(spec.operation) {
		return nil, ErrAIExpenseUnavailable
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if l.broken || l.closed || len(l.order) >= aiExpenseMaxCalls || l.size > aiExpenseMaxBytes-8192 {
		return nil, ErrAIExpenseUnavailable
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, ErrAIExpenseUnavailable
	}
	id := hex.EncodeToString(random[:])
	if _, exists := l.calls[id]; exists {
		return nil, ErrAIExpenseUnavailable
	}
	at := l.now().UTC()
	if at.Before(l.started) {
		return nil, ErrAIExpenseUnavailable
	}
	c := AIExpenseCall{ID: id, Operation: spec.operation, Workflow: aiExpenseWorkflow(ctx), TariffVersion: aiExpenseTariffVersion, StartedAt: at, Outcome: "reserved", Result: "pending", PriceStatus: "reserved", ReservedMilliRub: copyExpenseNumber(spec.reserved)}
	if experiment := mskSmartContextID(ctx); experiment != "" {
		c.ExperimentID = experiment
		for _, previous := range l.calls {
			if previous.ExperimentID == experiment || (previous.Workflow == mskSmartWorkflow || previous.Workflow == mskPDFWorkflow) && previous.Outcome != "observed" {
				return nil, ErrMskSmartLimit
			}
		}
	}
	if jobID := citymap.UnifiedJobID(ctx); jobID != "" {
		c.UnifiedJobID = jobID
		c.Workflow = "unified_research"
	}
	if !validAIExpenseCall(c) {
		return nil, ErrAIExpenseUnavailable
	}
	if err := l.append(aiExpenseEvent{Kind: "begin", Call: &c}); err != nil {
		return nil, err
	}
	l.calls[id] = c
	l.order = append(l.order, id)
	return func(status int, answer []byte, incomplete bool) error {
		l.mu.Lock()
		defer l.mu.Unlock()
		current, ok := l.calls[id]
		if !ok || current.Outcome != "reserved" || l.broken || l.closed {
			return ErrAIExpenseUnknown
		}
		at := l.now().UTC()
		if at.Before(current.StartedAt) {
			at = current.StartedAt
		}
		current = settleAIExpense(current, at, status, answer, incomplete)
		if err := l.append(aiExpenseEvent{Kind: "finish", Call: &current}); err != nil {
			// Network dispatch may already have been billed. Never return
			// a retryable provider rejection when terminal persistence fails.
			return ErrAIExpenseUnknown
		}
		l.calls[id] = current
		return nil
	}, nil
}

func (l *AIExpenseLedger) Ready() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.closed && !l.broken && len(l.order) < aiExpenseMaxCalls && l.size <= aiExpenseMaxBytes-8192
}

func (l *AIExpenseLedger) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.closed = true
	if l.file != nil {
		l.file.Close()
	}
	if l.lock != nil {
		l.lock.Close()
	}
}

func expenseAdd(sum *AIExpenseOperationSummary, c AIExpenseCall) {
	sum.CallCount++
	if c.ReservedMilliRub != nil {
		sum.ReservedMilliRub += *c.ReservedMilliRub
	}
	if c.EstimatedMilliRub != nil {
		sum.EstimatedMilliRub += *c.EstimatedMilliRub
	}
	if c.PriceStatus != "estimated" {
		if c.ReservedMilliRub != nil {
			remaining := *c.ReservedMilliRub
			if c.EstimatedMilliRub != nil {
				remaining = max(0, remaining-*c.EstimatedMilliRub)
			}
			sum.UnknownExposureMilliRub += remaining
		} else {
			sum.UnpricedCallCount++
		}
	}
}

func (l *AIExpenseLedger) Summary(day string, offset, limit int) (AIExpenseSummary, bool) {
	if l == nil || offset < 0 || limit < 1 || limit > 200 {
		return AIExpenseSummary{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.broken || l.closed {
		return AIExpenseSummary{}, false
	}
	if day == "" {
		day = l.now().UTC().Format(time.DateOnly)
	}
	if day != "all" {
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			return AIExpenseSummary{}, false
		}
	}
	out := AIExpenseSummary{Day: day, Currency: "RUB", CoverageStartedAt: l.started, HistoricalComplete: false, ByOperation: []AIExpenseOperationSummary{}, Calls: []AIExpenseCall{}}
	ops := map[string]*AIExpenseOperationSummary{}
	var total AIExpenseOperationSummary
	for i := len(l.order) - 1; i >= 0; i-- {
		c := l.calls[l.order[i]]
		if day != "all" && c.StartedAt.UTC().Format(time.DateOnly) != day {
			continue
		}
		if ops[c.Operation] == nil {
			ops[c.Operation] = &AIExpenseOperationSummary{Operation: c.Operation}
		}
		expenseAdd(ops[c.Operation], c)
		if total.CallCount >= offset && len(out.Calls) < limit {
			out.Calls = append(out.Calls, cloneAIExpenseCall(c))
		}
		expenseAdd(&total, c)
	}
	out.CallCount, out.ReservedMilliRub, out.EstimatedMilliRub = total.CallCount, total.ReservedMilliRub, total.EstimatedMilliRub
	out.UnknownExposureMilliRub, out.UnpricedCallCount = total.UnknownExposureMilliRub, total.UnpricedCallCount
	for _, v := range ops {
		out.ByOperation = append(out.ByOperation, *v)
	}
	sort.Slice(out.ByOperation, func(i, j int) bool { return out.ByOperation[i].Operation < out.ByOperation[j].Operation })
	if offset+len(out.Calls) < out.CallCount {
		next := offset + len(out.Calls)
		out.NextOffset = &next
	}
	return out, true
}

// RequireAIExpenseLedger binds an already opened ledger (or fail-closed nil)
// before serving. The default constructor remains usable for isolated tests.
func (y *Yandex) RequireAIExpenseLedger(l *AIExpenseLedger) {
	y.expenseMu.Lock()
	defer y.expenseMu.Unlock()
	y.expenseRequired = true
	y.expenses = l
	y.expenseDir = ""
	y.expenseClosed = false
	y.expenseRetryDisabled = false
	y.expenseRetryAt = time.Time{}
}

// ConfigureAIExpenseLedger is the production path. An occupied lock during
// rollout is recoverable: future read-only status or an explicitly started
// request can acquire it after the old process stops. Other storage failures
// require operator repair; no silent reset/rotation is performed.
func (y *Yandex) ConfigureAIExpenseLedger(dir string) bool {
	y.expenseMu.Lock()
	y.expenseRequired = true
	y.expenseDir = dir
	y.expenseMu.Unlock()
	return y.expenseLedger().Ready()
}

func (y *Yandex) expenseLedger() *AIExpenseLedger {
	y.expenseMu.Lock()
	defer y.expenseMu.Unlock()
	if y.expenseClosed {
		return nil
	}
	if y.expenses != nil || !y.expenseRequired || y.expenseDir == "" || y.expenseRetryDisabled || time.Now().Before(y.expenseRetryAt) {
		return y.expenses
	}
	l, err := OpenAIExpenseLedger(y.expenseDir)
	if err != nil {
		if errors.Is(err, errAIExpenseLockBusy) {
			y.expenseRetryAt = time.Now().Add(2 * time.Second)
		} else {
			y.expenseRetryDisabled = true
		}
		return nil
	}
	y.expenses = l
	return l
}

func (y *Yandex) beginAIExpense(ctx context.Context, spec aiExpenseSpec) (aiExpenseFinish, error) {
	if l := y.expenseLedger(); l != nil {
		return l.begin(ctx, spec)
	}
	y.expenseMu.Lock()
	required := y.expenseRequired
	y.expenseMu.Unlock()
	if required {
		return nil, ErrAIExpenseUnavailable
	}
	// Existing isolated mock Studio tests use NewYandex without production
	// configuration. The server binds a mandatory journal before workers run.
	return func(int, []byte, bool) error { return nil }, nil
}

func (s *Service) AIExpenses(day string, offset, limit int) (AIExpenseSummary, bool) {
	y, ok := s.studio.(*Yandex)
	if !ok {
		return AIExpenseSummary{}, false
	}
	return y.expenseLedger().Summary(day, offset, limit)
}

func (s *Service) AIExpenseReady() bool {
	y, ok := s.studio.(*Yandex)
	return ok && y.expenseLedger().Ready()
}

func (s *Service) CloseAIExpenses() {
	if y, ok := s.studio.(*Yandex); ok {
		y.expenseMu.Lock()
		y.expenseClosed = true
		l := y.expenses
		y.expenseMu.Unlock()
		l.Close()
	}
}

package pictures

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type aiExpenseTestTransport func(*http.Request) (*http.Response, error)

func (f aiExpenseTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func expenseMockResponse(r *http.Request, code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}
}

func expenseReadLast(t *testing.T, dir string) aiExpenseEvent {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "ai-expenses-v1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var event aiExpenseEvent
	if err = json.Unmarshal([]byte(lines[len(lines)-1]), &event); err != nil {
		t.Fatal(err)
	}
	return event
}

func TestAIExpenseAllProviderDispatches(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	y := NewYandex("fixture-folder", "fixture-secret")
	y.RequireAIExpenseLedger(l)
	wantOps := []string{"drawing_image", "photo_search", "vision_study", "text_review", "web_research", "web_search", "flash_extract"}
	var dispatch int
	const chatReply = `{"choices":[{"message":{"content":"mock result"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000,"completion_tokens":100,"total_tokens":1100,"prompt_tokens_details":{"cached_tokens":100}}}`
	y.client = &http.Client{Transport: aiExpenseTestTransport(func(r *http.Request) (*http.Response, error) {
		event := expenseReadLast(t, dir)
		if event.Kind != "begin" || event.Call == nil || event.Call.Outcome != "reserved" || event.Call.Operation != wantOps[dispatch] {
			t.Fatalf("no durable reservation for actual dispatch: %+v, %d", event, dispatch)
		}
		dispatch++
		switch r.URL.Path {
		case "/v1/images/generations":
			return expenseMockResponse(r, 200, `{"data":[{"b64_json":"eA=="}]}`), nil
		case "/v2/image/search", "/v2/web/search":
			xml := "<yandexsearch><response></response></yandexsearch>"
			if r.URL.Path == "/v2/web/search" {
				xml = "<yandexsearch><response><error code=\"15\">no results</error></response></yandexsearch>"
			}
			out, _ := json.Marshal(map[string]string{"rawData": base64.StdEncoding.EncodeToString([]byte(xml))})
			return expenseMockResponse(r, 200, string(out)), nil
		case "/v1/chat/completions":
			return expenseMockResponse(r, 200, chatReply), nil
		case "/v1/responses":
			return expenseMockResponse(r, 200, `{"status":"completed","usage":{"input_tokens":1000,"output_tokens":100,"total_tokens":1100,"input_tokens_details":{"cached_tokens":100,"tool_tokens":200}},"output":[{"id":"hidden-provider-id","type":"web_search_call"},{"type":"message","content":[{"type":"output_text","text":"mock result"}]}]}`), nil
		default:
			t.Fatal("wrong provider path", r.URL.Path)
			return nil, errors.New("unexpected")
		}
	})}
	// Fix a daytime clock so Search API rate is stable.
	l.now = func() time.Time { return time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC) }
	ctx := withAIExpenseWorkflow(t.Context(), "drawing_beta")
	if _, err = y.Paint(ctx, "private fixture prompt"); err != nil {
		t.Fatal(err)
	}
	if _, err = y.FindPhotos(ctx, "private fixture address"); err != nil {
		t.Fatal(err)
	}
	if _, err = y.Study(ctx, "private fixture prompt", [][]byte{{1}}); err != nil {
		t.Fatal(err)
	}
	if _, err = y.Review(ctx, "private fixture prompt"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = y.Research(withAIExpenseWorkflow(ctx, "biography"), "private fixture prompt"); err != nil {
		t.Fatal(err)
	}
	y.webNext = time.Time{} // prior mocked request already finished; skip throttle delay
	if _, err = y.SearchWeb(withAIExpenseWorkflow(ctx, "moscow_pilot"), "private fixture address"); err != nil {
		t.Fatal(err)
	}
	if _, err = y.ExtractBuilding(withAIExpenseWorkflow(ctx, "managed_research"), "private fixture prompt"); err != nil {
		t.Fatal(err)
	}
	out, ok := l.Summary("all", 0, 100)
	if !ok || dispatch != 7 || out.CallCount != 7 || len(out.Calls) != 7 || len(out.ByOperation) != 7 || out.ActualMilliRub != nil || out.HistoricalComplete {
		t.Fatal(out, dispatch)
	}
	// 2230 + 915 + 215 + 620 + (546 tokens + 915 visible tool) +
	// 488 + 113 (round 112.5 up) milli-RUB. Web research price is partial
	// because hidden internal tool calls cannot be independently counted.
	if out.EstimatedMilliRub != 6042 || out.ReservedMilliRub != 4933 || out.UnpricedCallCount != 1 || out.UnknownExposureMilliRub != 0 {
		t.Fatalf("incorrect separate price and reserve totals: %+v", out)
	}
	seen := map[string]bool{}
	for _, c := range out.Calls {
		if c.Outcome != "observed" || c.ActualMilliRub != nil || seen[c.ID] || c.FinishedAt == nil {
			t.Fatal(c)
		}
		seen[c.ID] = true
		if c.Operation == "web_research" && (c.PriceStatus != "partial" || c.Workflow != "biography" || c.ObservedWebToolCalls == nil || *c.ObservedWebToolCalls != 1) {
			t.Fatal(c)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "ai-expenses-v1.jsonl"))
	for _, secret := range []string{"fixture-secret", "fixture-folder", "private fixture", "mock result", "hidden-provider-id"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private request data stored")
		}
	}
	page, _ := l.Summary("2030-01-01", 1, 2)
	if page.CallCount != 7 || len(page.Calls) != 2 || page.NextOffset == nil || *page.NextOffset != 3 {
		t.Fatal(page)
	}
	empty, _ := l.Summary("2024-01-01", 0, 10)
	if empty.CallCount != 0 || empty.Calls == nil || empty.ByOperation == nil || empty.ActualMilliRub != nil || empty.EstimatedMilliRub != 0 || empty.CoverageStartedAt.IsZero() {
		t.Fatal(empty)
	}
}

func TestAIExpenseFailClosedAndRestart(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := OpenAIExpenseLedger(dir); err == nil {
		other.Close()
		t.Fatal("two writers locked same journal")
	}
	y := NewYandex("fixture", "fixture")
	var dispatch atomic.Int32
	y.client = &http.Client{Transport: aiExpenseTestTransport(func(r *http.Request) (*http.Response, error) {
		dispatch.Add(1)
		event := expenseReadLast(t, dir)
		if event.Kind != "begin" {
			t.Fatal("dispatch not persisted")
		}
		return nil, errors.New("mock transmission lost")
	})}
	y.RequireAIExpenseLedger(nil)
	if _, err = y.Paint(t.Context(), "mock"); !errors.Is(err, ErrAIExpenseUnavailable) || dispatch.Load() != 0 {
		t.Fatal(err, dispatch.Load())
	}
	y.RequireAIExpenseLedger(l)
	j := &job{Studio: y, retryQuota: true}
	if _, err = j.Paint(t.Context(), "mock"); err == nil || dispatch.Load() != 1 {
		t.Fatal(err, dispatch.Load())
	}
	// One mock physical request was lost, then the process stopped after
	// persisting another reservation and before it could report an outcome.
	if _, err = l.begin(t.Context(), aiExpenseSpec{operation: "photo_search", reserved: expenseInt(915)}); err != nil {
		t.Fatal(err)
	}
	l.Close()
	reopened, err := OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	out, ok := reopened.Summary("all", 0, 100)
	if !ok || out.CallCount != 2 || out.UnknownExposureMilliRub != 3145 || out.EstimatedMilliRub != 0 || out.ActualMilliRub != nil || dispatch.Load() != 1 {
		t.Fatal(out, dispatch.Load())
	}
	if out.Calls[0].Outcome != "unknown" || out.Calls[0].Result != "interrupted_unknown" || out.Calls[1].Outcome != "unknown" {
		t.Fatal(out.Calls)
	}
	y.RequireAIExpenseLedger(reopened)
	reopened.file.Close() // force durability failure before transport
	if _, err = y.Paint(t.Context(), "mock"); !errors.Is(err, ErrAIExpenseUnavailable) || dispatch.Load() != 1 || reopened.Ready() {
		t.Fatal(err, dispatch.Load())
	}
}

func TestAIExpenseTerminalStorageFailureNeverRetry(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	y := NewYandex("fixture", "fixture")
	y.RequireAIExpenseLedger(l)
	var dispatch atomic.Int32
	y.client = &http.Client{Transport: aiExpenseTestTransport(func(r *http.Request) (*http.Response, error) {
		dispatch.Add(1)
		if expenseReadLast(t, dir).Kind != "begin" {
			t.Fatal("dispatch not persisted")
		}
		l.file.Close()
		resp := expenseMockResponse(r, 429, `{"error":{"code":"resource_exhausted"}}`)
		resp.Header.Set("Retry-After", "1")
		return resp, nil
	})}
	j := &job{Studio: y, retryQuota: true}
	if _, err = j.Paint(t.Context(), "mock"); !errors.Is(err, ErrAIExpenseUnknown) || dispatch.Load() != 1 {
		t.Fatal(err, dispatch.Load())
	}
	l.Close()
	reopened, err := OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	out, ok := reopened.Summary("all", 0, 100)
	if !ok || out.CallCount != 1 || out.Calls[0].Outcome != "unknown" || out.UnknownExposureMilliRub != 2230 || out.EstimatedMilliRub != 0 {
		t.Fatal(out)
	}
}

func TestAIExpenseEveryExplicitRetryAndMissingUsage(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	y := NewYandex("fixture", "fixture")
	y.RequireAIExpenseLedger(l)
	var dispatch int
	y.client = &http.Client{Transport: aiExpenseTestTransport(func(r *http.Request) (*http.Response, error) {
		dispatch++
		if expenseReadLast(t, dir).Kind != "begin" {
			t.Fatal("dispatch not persisted")
		}
		if dispatch == 1 {
			resp := expenseMockResponse(r, 429, `{"error":{"code":"resource_exhausted"}}`)
			resp.Header.Set("Retry-After", "1")
			return resp, nil
		}
		if dispatch == 2 {
			return expenseMockResponse(r, 200, `{"data":[{"b64_json":"eA=="}]}`), nil
		}
		return expenseMockResponse(r, 200, `{"choices":[{"message":{"content":"mock"},"finish_reason":"stop"}]}`), nil
	})}
	j := &job{Studio: y, retryQuota: true}
	if _, err = j.Paint(t.Context(), "mock"); err != nil || dispatch != 2 {
		t.Fatal(err, dispatch)
	}
	if _, err = y.Review(t.Context(), "mock"); err != nil {
		t.Fatal(err)
	}
	out, ok := l.Summary("all", 0, 100)
	if !ok || out.CallCount != 3 || out.Calls[2].Outcome != "rejected" || out.Calls[1].Outcome != "observed" || out.Calls[0].PriceStatus != "unknown" || out.EstimatedMilliRub != 2230 || out.UnknownExposureMilliRub != 2230 || out.UnpricedCallCount != 1 {
		t.Fatal(out)
	}
}

func TestAIExpenseMissingTailAndNightTariff(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	f, err := os.OpenFile(filepath.Join(dir, "ai-expenses-v1.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString("{"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if l, err = OpenAIExpenseLedger(dir); err == nil {
		l.Close()
		t.Fatal("corrupt journal tail silently reset")
	}
	start := time.Date(2030, 1, 1, 2, 0, 0, 0, time.UTC)
	c := AIExpenseCall{Operation: "web_search", StartedAt: start, ReservedMilliRub: expenseInt(488)}
	result := settleAIExpense(c, start.Add(time.Second), 200, []byte("{}"), false)
	if result.EstimatedMilliRub == nil || *result.EstimatedMilliRub != 366 || result.PriceStatus != "estimated" {
		t.Fatal(result)
	}
	result = settleAIExpense(c, start.Add(4*time.Hour), 200, []byte("{}"), false)
	if result.EstimatedMilliRub == nil || *result.EstimatedMilliRub != 488 {
		t.Fatal(result)
	}
}

func TestAIExpenseResetDoesNotRemoveHistory(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	y := NewYandex("fixture", "fixture")
	y.RequireAIExpenseLedger(l)
	complete, err := l.begin(t.Context(), aiExpenseSpec{operation: "drawing_image", reserved: expenseInt(2230)})
	if err != nil {
		t.Fatal(err)
	}
	if err = complete(200, []byte("{}"), false); err != nil {
		t.Fatal(err)
	}
	s, err := NewService(dir, Cities["spb"], y, 20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Reset(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, "ai-expenses-v1.jsonl")); err != nil {
		t.Fatal(err)
	}
	out, ok := s.AIExpenses("all", 0, 100)
	if !ok || out.CallCount != 1 || out.EstimatedMilliRub != 2230 {
		t.Fatal(out)
	}
}

func TestAIExpenseLockOverlapRecoversReadOnly(t *testing.T) {
	dir := t.TempDir()
	old, err := OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	finish, err := old.begin(t.Context(), aiExpenseSpec{operation: "drawing_image", reserved: expenseInt(2230)})
	if err != nil {
		t.Fatal(err)
	}
	if err = finish(200, []byte("{}"), false); err != nil {
		t.Fatal(err)
	}
	y := NewYandex("fixture", "fixture")
	var dispatch atomic.Int32
	y.client = &http.Client{Transport: aiExpenseTestTransport(func(r *http.Request) (*http.Response, error) {
		dispatch.Add(1)
		if expenseReadLast(t, dir).Kind != "begin" {
			t.Fatal("dispatch not persisted")
		}
		return expenseMockResponse(r, 200, `{"data":[{"b64_json":"eA=="}]}`), nil
	})}
	if y.ConfigureAIExpenseLedger(dir) {
		t.Fatal("new writer admitted while old owns the journal")
	}
	s, err := NewService(dir, Cities["spb"], y, 20)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseAIExpenses()
	if _, ok := s.AIExpenses("all", 0, 10); ok {
		t.Fatal("unavailable journal advertised")
	}
	if _, err = y.Paint(t.Context(), "mock"); !errors.Is(err, ErrAIExpenseUnavailable) || dispatch.Load() != 0 {
		t.Fatal(err, dispatch.Load())
	}
	old.Close()
	y.expenseMu.Lock()
	y.expenseRetryAt = time.Now().Add(-time.Second)
	y.expenseMu.Unlock()
	// A read-only status can restore ownership without a provider call.
	got, ok := s.AIExpenses("all", 0, 10)
	if !ok || got.CallCount != 1 || got.EstimatedMilliRub != 2230 || dispatch.Load() != 0 || !s.AIExpenseReady() {
		t.Fatal(got, dispatch.Load())
	}
	if _, err = y.Paint(t.Context(), "mock"); err != nil || dispatch.Load() != 1 {
		t.Fatal(err, dispatch.Load())
	}
	got, ok = s.AIExpenses("all", 0, 10)
	if !ok || got.CallCount != 2 || got.EstimatedMilliRub != 4460 {
		t.Fatal(got)
	}
}

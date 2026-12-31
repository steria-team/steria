package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

func TestRetryOnlyExplicitShortQuotaRejection(t *testing.T) {
	for _, tc := range []struct {
		err   error
		retry bool
	}{
		{&statusError{code: 429, providerCode: "resource_exhausted", retryAfter: time.Millisecond, operation: "paint"}, true},
		{&statusError{code: 429, providerCode: "rate_limit_exceeded", retryAfter: time.Millisecond}, true},
		{&statusError{code: 429, providerCode: "insufficient_quota", retryAfter: time.Millisecond}, false},
		{&statusError{code: 429, providerCode: "resource_exhausted"}, false},
		{&statusError{code: 429, retryAfter: time.Millisecond}, false},
		{&statusError{code: 429, providerCode: "resource_exhausted", retryAfter: time.Minute}, false},
		{&statusError{code: 503, providerCode: "unavailable", retryAfter: time.Millisecond}, false},
		{&statusError{code: 400, providerCode: "invalid_argument", retryAfter: time.Millisecond}, false},
		{&statusError{code: 400, providerCode: "content_filter", retryAfter: time.Millisecond}, false},
		{context.DeadlineExceeded, false},
		{errors.New("unknown response"), false},
	} {
		j := &job{retryQuota: true, currentStage: Painting}
		calls := 0
		result, err := retryRejected(context.Background(), j, func() (string, error) {
			calls++
			if calls == 1 {
				return "", tc.err
			}
			return "ok", nil
		})
		if tc.retry && (calls != 2 || result != "ok" || err != nil || len(j.diagnostics) != 1 || j.diagnostics[0].httpStatus != 429) {
			t.Fatal(tc, calls, result, err, j.diagnostics)
		}
		if !tc.retry && (calls != 1 || err == nil || len(j.diagnostics) != 0) {
			t.Fatal(tc, calls, result, err, j.diagnostics)
		}
		// Never repeat the retry budget in a later operation.
		retryRejected(context.Background(), j, func() (string, error) { return "", tc.err })
		if tc.retry && !j.retried {
			t.Fatal("retry budget reset")
		}
	}
}

func TestInterruptedPaidJobNeverReplaysOnRestart(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		dir := t.TempDir()
		studio := &fakeStudio{}
		s, err := NewService(dir, Cities["spb"], studio, 10)
		if err != nil {
			t.Fatal(err)
		}
		house := houses.House{Address: "interrupted"}
		id := house.ID()
		s.queue.Tries[id] = 1
		if legacy {
			// Old schema could not tell queued work from paid in-flight work.
			raw, _ := json.Marshal(map[string]any{"edition": Edition, "tries": s.queue.Tries, "orders": map[string]any{}})
			if err := os.WriteFile(s.queueFile(), raw, 0600); err != nil {
				t.Fatal(err)
			}
		} else {
			s.queue.InFlight[id] = Painting
			if err := s.saveQueue(); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.remember(id, &record{Facts: Facts{Confidence: High}, Prompt: "existing"}); err != nil {
			t.Fatal(err)
		}
		s, err = NewService(dir, Cities["spb"], studio, 10)
		if err != nil {
			t.Fatal(err)
		}
		s.Resume(func(found, _, _ string) (houses.House, bool) { return house, found == id })
		if got, _ := s.Look(house); got.Status != Failed || len(studio.calls) != 0 || len(s.queue.Tries) != 0 || len(s.queue.InFlight) != 0 {
			t.Fatal(got, studio.calls, s.queue)
		}
		page := s.Problems(ProblemFilter{})
		if page.Total != 1 || page.Problems[0].Category != "interrupted_unknown" {
			t.Fatal(page)
		}
	}
}

func TestClassicPromptNormalizesBeforeFirstRequest(t *testing.T) {
	prompt := paintPrompt(Cities["spb"], building, "Фасад\u0000 здания; "+strings.Repeat("😀", 300)+"; Каменные окна")
	if !validImagePrompt(prompt) || strings.ContainsRune(prompt, 0) {
		t.Fatal(prompt)
	}
}

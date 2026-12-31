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
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

func TestMskSmartTrialOnePhysicalCallPerID(t *testing.T) {
	dir := t.TempDir()
	l, e := OpenAIExpenseLedger(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	y := NewYandex("fixture-folder", "fixture-key")
	y.RequireAIExpenseLedger(l)
	var calls int
	y.client = &http.Client{Transport: aiExpenseTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		a := expenseReadLast(t, dir)
		if a.Kind != "begin" || a.Call.Operation != mskSmartOperation || a.Call.Workflow != mskSmartWorkflow || a.Call.ExperimentID != mskSmartID(mskSmartIDs[calls-1]) || *a.Call.ReservedMilliRub != 2000 {
			t.Fatal(a)
		}
		trial, e := mskSmartLoad(dir)
		if e != nil || trial.Attempts[calls-1].State != "reserved" || trial.ReservedMilliRub != calls*2000 {
			t.Fatal(trial, e)
		}
		b, e := io.ReadAll(r.Body)
		if e != nil {
			t.Fatal(e)
		}
		var req struct {
			Query     map[string]string
			Metadata  struct{ Fields map[string]string }
			GroupSpec map[string]string
		}
		if json.Unmarshal(b, &req) != nil || req.Metadata.Fields["x-genesis-info-context"] != "on" || req.Query["searchType"] != "SEARCH_TYPE_RU" || req.GroupSpec["groupsOnPage"] != "5" || r.URL.Path != "/v2/web/search" || r.GetBody != nil || strings.Contains(string(b), "mos.ru") || strings.Contains(string(b), ".pdf") {
			t.Fatal("unexpected method")
		}
		first, _, _ := researchRussianQueryAddress(citymap.MoscowSmartDevAddress(mskSmartIDs[calls-1]))
		if req.Query["queryText"] != first+" Москва" {
			t.Fatal("query changed")
		}
		raw, _ := json.Marshal(map[string]any{"docs": []map[string]any{{"Num": 1, "FullUrl": "https://example.org/secretpath", "info_context": "protected fixture text"}, {"Num": 2, "FullUrl": mskSmartOracle[mskSmartIDs[calls-1]][0], "info_context": citymap.MoscowSmartDevAddress(mskSmartIDs[calls-1])}}})
		return expenseMockResponse(r, 200, `{"rawData":"`+base64.StdEncoding.EncodeToString(raw)+`"}`), nil
	})}
	for _, id := range mskSmartIDs {
		y.webNext = time.Time{}
		s, e := mskSmartRun(t.Context(), dir, id, citymap.MoscowSmartDevAddress(id), l.Ready, y.smartDiscovery)
		if e != nil || s.Attempts[len(s.Attempts)-1].State != "complete_unverified" {
			t.Fatal(s, e)
		}
		d := s.Attempts[len(s.Attempts)-1].Diagnostics
		if d.KnownSourceRank != 2 || d.ExactAddressClues != 1 || d.PDFHits != 1 || d.ReturnedHits != 2 || d.ReviewedRouteHits != 1 || d.UnreviewedRouteHits != 1 {
			t.Fatal(d)
		}
		if _, e = mskSmartRun(t.Context(), dir, id, citymap.MoscowSmartDevAddress(id), l.Ready, y.smartDiscovery); !errors.Is(e, ErrMskSmartLimit) {
			t.Fatal(e)
		}
	}
	if calls != 4 {
		t.Fatal(calls)
	}
	s, ok := l.Summary("all", 0, 20)
	if !ok || s.CallCount != 4 || s.ReservedMilliRub != 8000 || s.EstimatedMilliRub != 6000 || s.UnknownExposureMilliRub != 0 || s.ActualMilliRub != nil {
		t.Fatal(s)
	}
	for _, file := range []string{mskSmartFile, "ai-expenses-v1.jsonl"} {
		b, e := os.ReadFile(filepath.Join(dir, file))
		if e != nil {
			t.Fatal(e)
		}
		for _, forbidden := range []string{"https://", "protected fixture", "fixture-folder", "fixture-key", "queryText", "secretpath"} {
			if strings.Contains(string(b), forbidden) {
				t.Fatal("retained provider material", file)
			}
		}
	}
	// Even if the separate guard disappeared, the global WAL rejects duplicate.
	if e = os.Remove(filepath.Join(dir, mskSmartFile)); e != nil {
		t.Fatal(e)
	}
	id := mskSmartIDs[0]
	y.webNext = time.Time{}
	state, e := mskSmartRun(t.Context(), dir, id, citymap.MoscowSmartDevAddress(id), l.Ready, y.smartDiscovery)
	if e != nil || state.Attempts[0].State != "unknown" || calls != 4 {
		t.Fatal(state, e, calls)
	}
	l.Close()
	l, e = OpenAIExpenseLedger(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	s, ok = l.Summary("all", 0, 20)
	if !ok || s.CallCount != 4 {
		t.Fatal(s)
	}
}
func TestMskSmartUnknownStopsAndNoLedgerNoDispatch(t *testing.T) {
	dir := t.TempDir()
	id := mskSmartIDs[0]
	address := citymap.MoscowSmartDevAddress(id)
	n := 0
	discover := func(context.Context, string) (*MskSmartDiagnostics, error) { n++; return nil, ErrAIExpenseUnknown }
	if _, e := mskSmartRun(t.Context(), dir, id, address, func() bool { return false }, discover); !errors.Is(e, ErrMskSmartUnavailable) || n != 0 {
		t.Fatal(e, n)
	}
	if _, e := mskSmartRun(t.Context(), dir, id, "wrong", func() bool { return true }, discover); !errors.Is(e, ErrMskSmartDenied) || n != 0 {
		t.Fatal(e, n)
	}
	s, e := mskSmartRun(t.Context(), dir, id, address, func() bool { return true }, discover)
	if e != nil || s.Attempts[0].State != "unknown" || s.ReservedMilliRub != 2000 || n != 1 {
		t.Fatal(s, e, n)
	}
	for _, other := range mskSmartIDs {
		if _, e = mskSmartRun(t.Context(), dir, other, citymap.MoscowSmartDevAddress(other), func() bool { return true }, discover); !errors.Is(e, ErrMskSmartLimit) || n != 1 {
			t.Fatal(e, n)
		}
	}
	if e = os.WriteFile(filepath.Join(dir, mskSmartFile), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = mskSmartRun(t.Context(), dir, id, address, func() bool { return true }, discover); !errors.Is(e, ErrMskSmartUnavailable) || n != 1 {
		t.Fatal(e, n)
	}
}
func TestMskSmartMeasureScopeAndRank(t *testing.T) {
	id := mskSmartIDs[1]
	for _, raw := range []string{`{}`, `{"docs":null}`, `{"docs":[{"Num":9}]}`, `{"docs":[{},{},{},{},{},{}]}`} {
		if _, e := mskSmartMeasure(id, []byte(raw)); e == nil {
			t.Fatal(raw)
		}
	}
	raw := `{"docs":[{"Num":1,"FullUrl":"https://www.mos.ru/upload/documents/files/7865/AktGIKE.pdf#page=43","info_context":"улица Рождественка, 20/8 с2"},{"Num":2,"FullUrl":"https://www.mos.ru/upload/documents/files/7865/AktGIKE.pdf?secret=foo","info_context":"улица Рождественка, 20/8 с1"},{"Num":3,"FullUrl":"http://127.0.0.1/private","info_context":"улица Рождественка\n20/8 с1"}]}`
	d, e := mskSmartMeasure(id, []byte(raw))
	if e != nil || d.KnownSourceRank != 1 || d.ExactAddressClues != 1 || d.PDFHits != 2 || d.UnsafeHits != 3 {
		t.Fatal(d, e)
	}
	empty, e := mskSmartMeasure(id, []byte(`{"docs":[]}`))
	if e != nil || !empty.valid() {
		t.Fatal(empty, e)
	}
}
func TestMskSmartMock429NeverRetries(t *testing.T) {
	dir := t.TempDir()
	l, e := OpenAIExpenseLedger(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	y := NewYandex("fixture", "fixture")
	y.RequireAIExpenseLedger(l)
	n := 0
	y.client = &http.Client{Transport: aiExpenseTestTransport(func(r *http.Request) (*http.Response, error) { n++; return expenseMockResponse(r, 429, `{}`), nil })}
	id := mskSmartIDs[0]
	s, e := mskSmartRun(t.Context(), dir, id, citymap.MoscowSmartDevAddress(id), l.Ready, y.smartDiscovery)
	if e != nil || s.Attempts[0].State != "unknown" || n != 1 || !time.Now().Before(y.webBlockedUntil) {
		t.Fatal(s, e, n)
	}
	summary, _ := l.Summary("all", 0, 20)
	if summary.EstimatedMilliRub != 0 || summary.UnknownExposureMilliRub != 2000 || summary.CallCount != 1 {
		t.Fatal(summary)
	}
}

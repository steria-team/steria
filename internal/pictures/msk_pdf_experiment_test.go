package pictures

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

func seedSmartV1(t *testing.T, dir string, l *AIExpenseLedger) []byte {
	t.Helper()
	s := MskSmartStatus{Version: 1, MaxMilliRub: mskSmartMax, ReservedMilliRub: mskSmartMax, Attempts: []MskSmartAttempt{}}
	for _, id := range mskSmartIDs {
		opaque := mskSmartID(id)
		ctx := context.WithValue(withAIExpenseWorkflow(t.Context(), mskSmartWorkflow), mskSmartContextKey{}, opaque)
		finish, e := l.begin(ctx, aiExpenseSpec{operation: mskSmartOperation, reserved: expenseInt(mskSmartReserve)})
		if e != nil {
			t.Fatal(e)
		}
		if e = finish(200, []byte(`{"rawData":"fixture"}`), false); e != nil {
			t.Fatal(e)
		}
		s.Attempts = append(s.Attempts, MskSmartAttempt{ID: id, At: time.Now().UTC(), State: "complete_unverified", ExperimentID: opaque, Diagnostics: &MskSmartDiagnostics{}})
	}
	if e := mskSmartSave(dir, s); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(dir, mskSmartFile))
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func pdfXMLFixture(id string) string {
	var address, url bytes.Buffer
	_ = xml.EscapeText(&address, []byte(citymap.MoscowSmartDevAddress(id)))
	_ = xml.EscapeText(&url, []byte(mskSmartOracle[id][0]))
	return fmt.Sprintf(`<yandexsearch><response><results><grouping><group><doc><url>https://example.org/a.pdf</url><passages><passage>fixture irrelevant</passage></passages></doc></group><group><doc><url>%s</url><passages><passage>%s</passage></passages></doc></group></grouping></results></response></yandexsearch>`, url.String(), address.String())
}
func TestMskPDFPairedPlainMethodAndNoRawRetention(t *testing.T) {
	dir := t.TempDir()
	l, e := OpenAIExpenseLedger(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	// Known daytime price.
	l.now = func() time.Time { return time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC) }
	v1 := seedSmartV1(t, dir, l)
	y := NewYandex("fixture-folder", "fixture-key")
	y.RequireAIExpenseLedger(l)
	var calls int
	y.client = &http.Client{Transport: aiExpenseTestTransport(func(r *http.Request) (*http.Response, error) {
		id := mskSmartIDs[calls]
		calls++
		ev := expenseReadLast(t, dir)
		if ev.Kind != "begin" || ev.Call.Operation != "web_search" || ev.Call.Workflow != mskPDFWorkflow || ev.Call.ExperimentID != mskPDFID(id) || *ev.Call.ReservedMilliRub != 1000 {
			t.Fatal(ev)
		}
		state, e := mskPDFLoad(dir)
		if e != nil || state.ReservedMilliRub != calls*1000 || state.Attempts[calls-1].State != "reserved" {
			t.Fatal(state, e)
		}
		b, e := io.ReadAll(r.Body)
		if e != nil {
			t.Fatal(e)
		}
		var request struct {
			Query          map[string]string
			GroupSpec      map[string]string
			ResponseFormat string
		}
		if json.Unmarshal(b, &request) != nil || r.URL.Path != "/v2/web/search" || r.GetBody != nil || request.Query["searchType"] != "SEARCH_TYPE_RU" || request.ResponseFormat != "FORMAT_XML" || request.GroupSpec["groupsOnPage"] != "5" || strings.Contains(string(b), "metadata") || strings.Contains(string(b), "info_context") || strings.Contains(string(b), "https://") || strings.Contains(string(b), "/upload/") {
			t.Fatal("not one plain search")
		}
		first, _, _ := researchRussianQueryAddress(citymap.MoscowSmartDevAddress(id))
		if request.Query["queryText"] != first+" Москва site:mos.ru mime:pdf" {
			t.Fatal("query changed")
		}
		return expenseMockResponse(r, 200, `{"rawData":"`+base64.StdEncoding.EncodeToString([]byte(pdfXMLFixture(id)))+`"}`), nil
	})}
	for _, id := range mskSmartIDs {
		y.webNext = time.Time{}
		s, e := mskPDFRun(t.Context(), dir, id, citymap.MoscowSmartDevAddress(id), l.mskPDFReady, y.pdfDiscovery)
		if e != nil || s.Version != 2 || s.Attempts[len(s.Attempts)-1].State != "complete_unverified" {
			t.Fatal(s, e)
		}
		d := s.Attempts[len(s.Attempts)-1].Diagnostics
		if d.ReturnedHits != 2 || d.KnownSourceRank != 2 || d.PDFHits != 2 || d.OfficialPDFHits != 1 || d.SnippetHits != 2 || d.ExactAddressClues != 1 || d.ReviewedRouteHits != 1 || d.UnreviewedRouteHits != 1 {
			t.Fatal(d)
		}
		if _, e = mskPDFRun(t.Context(), dir, id, citymap.MoscowSmartDevAddress(id), l.mskPDFReady, y.pdfDiscovery); !errors.Is(e, ErrMskSmartLimit) {
			t.Fatal(e)
		}
	}
	if calls != 4 {
		t.Fatal(calls)
	}
	s, ok := l.Summary("all", 0, 20)
	if !ok || s.CallCount != 8 || s.ReservedMilliRub != 12000 || s.EstimatedMilliRub != 7952 || s.UnknownExposureMilliRub != 0 || s.ActualMilliRub != nil {
		t.Fatal(s)
	}
	b, e := os.ReadFile(filepath.Join(dir, mskSmartFile))
	if e != nil || !bytes.Equal(b, v1) {
		t.Fatal("prior experiment changed")
	}
	for _, file := range []string{mskPDFFile, "ai-expenses-v1.jsonl"} {
		b, e := os.ReadFile(filepath.Join(dir, file))
		if e != nil {
			t.Fatal(e)
		}
		for _, v := range []string{"fixture-key", "fixture-folder", "https://", "fixture irrelevant", "queryText", "/upload/"} {
			if strings.Contains(string(b), v) {
				t.Fatal("provider content retained", file)
			}
		}
	}
	if e = os.Remove(filepath.Join(dir, mskPDFFile)); e != nil {
		t.Fatal(e)
	}
	id := mskSmartIDs[0]
	y.webNext = time.Time{}
	s2, e := mskPDFRun(t.Context(), dir, id, citymap.MoscowSmartDevAddress(id), l.mskPDFReady, y.pdfDiscovery)
	if e != nil || s2.Attempts[0].State != "unknown" || calls != 4 {
		t.Fatal(s2, e, calls)
	}
	l.Close()
	l, e = OpenAIExpenseLedger(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	s, ok = l.Summary("all", 0, 20)
	if !ok || s.CallCount != 8 {
		t.Fatal(s)
	}
}
func TestMskPDFRequiresTerminalPhaseAndStopsUnknown(t *testing.T) {
	dir := t.TempDir()
	l, e := OpenAIExpenseLedger(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	id := mskSmartIDs[0]
	n := 0
	fake := func(context.Context, string) (*MskSmartDiagnostics, error) { n++; return nil, ErrAIExpenseUnknown }
	if _, e = mskPDFRun(t.Context(), dir, id, citymap.MoscowSmartDevAddress(id), func() bool { return true }, fake); !errors.Is(e, ErrMskSmartLimit) || n != 0 {
		t.Fatal(e, n)
	}
	seedSmartV1(t, dir, l)
	if _, e = mskPDFRun(t.Context(), dir, id, "wrong address", l.mskPDFReady, fake); !errors.Is(e, ErrMskSmartDenied) || n != 0 {
		t.Fatal(e, n)
	}
	if _, e = mskPDFRun(t.Context(), dir, id, citymap.MoscowSmartDevAddress(id), func() bool { return false }, fake); !errors.Is(e, ErrMskSmartUnavailable) || n != 0 {
		t.Fatal(e, n)
	}
	y := NewYandex("fixture", "fixture")
	y.RequireAIExpenseLedger(l)
	y.client = &http.Client{Transport: aiExpenseTestTransport(func(r *http.Request) (*http.Response, error) { n++; return expenseMockResponse(r, 429, `{}`), nil })}
	s, e := mskPDFRun(t.Context(), dir, id, citymap.MoscowSmartDevAddress(id), l.mskPDFReady, y.pdfDiscovery)
	if e != nil || s.ReservedMilliRub != 1000 || s.Attempts[0].State != "unknown" || n != 1 {
		t.Fatal(s, e, n)
	}
	for _, other := range mskSmartIDs {
		if _, e = mskPDFRun(t.Context(), dir, other, citymap.MoscowSmartDevAddress(other), l.mskPDFReady, y.pdfDiscovery); !errors.Is(e, ErrMskSmartLimit) || n != 1 {
			t.Fatal(e, n)
		}
	}
	if l.mskPDFReady() {
		t.Fatal("non-observed WAL call allows phase")
	}
	sum, _ := l.Summary("all", 0, 20)
	if sum.CallCount != 5 || sum.UnknownExposureMilliRub != 1000 {
		t.Fatal(sum)
	}
}
func TestMskPDFMeasureNoResultsAndMalformed(t *testing.T) {
	id := mskSmartIDs[0]
	d, e := mskPDFMeasure(id, []byte(`<yandexsearch><response><error code="15">nothing found</error></response></yandexsearch>`))
	if e != nil || d.ReturnedHits != 0 {
		t.Fatal(d, e)
	}
	for _, raw := range []string{`<noresponse/>`, `<yandexsearch/>`, `<yandexsearch><response/></yandexsearch>`, `{"docs":[]}`, `<yandexsearch><response><error code="32">quota</error></response></yandexsearch>`} {
		if _, e = mskPDFMeasure(id, []byte(raw)); e == nil {
			t.Fatal(raw)
		}
	}
}

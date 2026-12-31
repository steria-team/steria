package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

type unifiedFixtureSearch struct {
	docs           []webSearchResult
	facts          []proposedFact
	calls, extract int
}

func (s *unifiedFixtureSearch) SearchWeb(context.Context, string) ([]webSearchResult, error) {
	s.calls++
	return s.docs, nil
}
func (s *unifiedFixtureSearch) ExtractBuilding(_ context.Context, p string) (string, error) {
	s.extract++
	if strings.Contains(p, "UNAPPROVED_SNIPPET") {
		return "", errors.New("snippet leak")
	}
	b, _ := json.Marshal(map[string]any{"facts": s.facts})
	return string(b), nil
}
func TestUnifiedOnlyOpenedPublicSourceExactLiteralAndMask(t *testing.T) {
	const u = "https://museum.example/building"
	quote := "Москва, улица Тверская, 10 к1. Год постройки: 1972."
	req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "strict", UnifiedFields: []string{"years"}}
	cases := []struct {
		name, source, quoted, value string
		kind                        string
		want                        bool
	}{
		{"exact", quote, quote, "1972", "direct_page", true},
		{"wrong-corpus", "Москва, улица Тверская, 10 к2. Год постройки: 1972.", "Москва, улица Тверская, 10 к2. Год постройки: 1972.", "1972", "direct_page", false},
		{"wrong-city", "Петербург, улица Тверская, 10 к1. Год постройки: 1972.", "Петербург, улица Тверская, 10 к1. Год постройки: 1972.", "1972", "direct_page", false},
		{"opening", "Москва, улица Тверская, 10 к1. Открыт в 1972.", "Москва, улица Тверская, 10 к1. Открыт в 1972.", "1972", "direct_page", false},
		{"invented", quote, quote, "1973", "direct_page", false},
		{"snippets-are-not-a-source", quote, quote, "1972", "yandex_search_snippet", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "years", Value: c.value, URL: u, Excerpt: c.quoted}, {Field: "architect", Value: "Unrequested", URL: u, Excerpt: c.quoted}}})
			res, e := verifyUnifiedFacts(req, string(b), []generalEvidence{{URL: u, Kind: c.kind, Passages: []string{c.source}}})
			if e != nil || (len(res.Claims["years"]) > 0) != c.want || len(res.Claims["architect"]) > 0 {
				t.Fatal(res, e)
			}
			if c.want && res.Claims["years"][0].Confidence != "ai_found" {
				t.Fatal(res)
			}
		})
	}
	fake := &unifiedFixtureSearch{docs: []webSearchResult{{URL: "https://unapproved.example/thing", Passages: [3]string{"UNAPPROVED_SNIPPET"}}, {URL: u, Title: "Дом Москва, улица Тверская, 10 к1"}}, facts: []proposedFact{{Field: "years", Value: "1972", URL: u, Excerpt: quote}}}
	reads := 0
	r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"museum.example": true}, wait: func(context.Context) error { return nil }, read: func(_ context.Context, target string) (string, error) {
		reads++
		if target != u {
			t.Fatal(target)
		}
		return "<article>" + quote + "</article>", nil
	}}
	got, e := r.unifiedBuilding(t.Context(), req, func(string) {})
	if e != nil || reads != 1 || fake.extract != 1 || len(got.Claims["years"]) != 1 {
		t.Fatal(got, e, reads, fake.extract)
	}
	fake.calls = 0
	fake.extract = 0
	r.read = func(context.Context, string) (string, error) { return "", errRetrievalPolicy }
	got, e = r.unifiedBuilding(t.Context(), req, func(string) {})
	if e != nil || fake.extract != 0 || len(got.Claims) != 0 {
		t.Fatal(got, e)
	}
	r.read = func(context.Context, string) (string, error) { return "", errRetrievalUnavailable }
	got, e = r.unifiedBuilding(t.Context(), req, func(string) {})
	if !errors.Is(e, errRetrievalUnavailable) || fake.extract != 0 || len(got.Claims) != 0 {
		t.Fatal("source outage must not be reported as no match", got, e)
	}
	if !unifiedRobotsContentDenied("User-agent: *\nContent-Signal: search=yes, ai-input=no\n") || unifiedRobotsContentDenied("# Example ai-input=no\nUser-agent: *\nDisallow: /private") {
		t.Fatal("content signals")
	}
	if len(unifiedPageWindows(req, `<meta name="robots" content="noai"><article>`+quote+`</article>`)) != 0 {
		t.Fatal("AI prohibition ignored")
	}
}

// The fake HTTP transport checks that every physical dispatch has a durable
// reservation already on disk. Nothing invokes any real provider.
func TestUnifiedPhysicalProviderMeterBeforeDispatch(t *testing.T) {
	dir := t.TempDir()
	geo := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Pavilion","address":"23 Shore Road","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}}]}`
	if e := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(geo), 0600); e != nil {
		t.Fatal(e)
	}
	m, e := citymap.Load(dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	y := NewYandex("folder", "mock-key")
	expense, err := OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer expense.Close()
	expense.now = func() time.Time { return time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC) }
	y.RequireAIExpenseLedger(expense)
	var requests atomic.Int32
	y.client = &http.Client{Transport: retrievalTransport(func(r *http.Request) (*http.Response, error) {
		n := requests.Add(1)
		event := expenseReadLast(t, dir)
		if event.Kind != "begin" || event.Call == nil || event.Call.Workflow != "unified_research" {
			t.Error("common expense record missing before dispatch")
		}
		b, e := os.ReadFile(filepath.Join(dir, "unified-research-v1.json"))
		if e != nil {
			t.Fatal(e)
		}
		// Inspect decoded structure without depending on private journal types.
		var raw map[string]any
		if json.Unmarshal(b, &raw) != nil {
			t.Fatal("journal missing")
		}
		j := raw["jobs"].(map[string]any)["samui/samui-osm-way-1"].(map[string]any)
		calls := j["calls"].([]any)
		if event.Call == nil || event.Call.UnifiedJobID != j["id"].(string) {
			t.Error("provider journal missing exact admission correlation")
		}
		if len(calls) != int(n) || calls[len(calls)-1].(map[string]any)["outcome"] != "reserved" {
			t.Error("dispatch without durable reservation")
		}
		body := ""
		if strings.HasSuffix(r.URL.Path, "/web/search") {
			body = searchEnvelope(`<yandexsearch><response><error code="15">No results</error></response></yandexsearch>`)
		} else if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			body = `{"choices":[{"message":{"content":"{\"facts\":[]}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20}}`
		} else {
			t.Fatal(r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
	})}
	provider := func(ctx context.Context, req citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
		ctx = withAIExpenseWorkflow(ctx, "unified_research")
		if _, e := y.SearchWeb(ctx, "one"); e != nil {
			return citymap.ResearchResult{}, e
		}
		_, e := y.ExtractBuilding(ctx, "two")
		return citymap.ResearchResult{}, e
	}
	if e = m.EnableUnifiedResearch(dir, 5, 100, 600000, true, provider); e != nil {
		t.Fatal(e)
	}
	if _, code, e := m.UnifiedStart("samui", "samui-osm-way-1", "user", false, nil, nil); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		d, _ := m.UnifiedRead("samui", "samui-osm-way-1", "user", false, nil, nil)
		if d.Status == "not_found" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(fmt.Sprintf("%+v", d))
		}
		time.Sleep(time.Millisecond)
	}
	usage, ok := m.UnifiedUsage("", 0, 100)
	if !ok || requests.Load() != 2 || usage.CallCount != 2 || usage.JobReservedMilliRub != 3000 || usage.ObservedEstimatedMilliRub != 502 || usage.UnknownCallExposureMilliRub != 0 {
		t.Fatal(usage, requests.Load())
	}
	common, ready := expense.Summary("all", 0, 100)
	if !ready || common.CallCount != 2 || common.Calls[0].UnifiedJobID == "" || common.Calls[0].UnifiedJobID != common.Calls[1].UnifiedJobID || common.EstimatedMilliRub != 502 || common.ReservedMilliRub != 1788 || common.ActualMilliRub != nil {
		t.Fatal("unified guard must not double count physical provider dispatch", common)
	}
}

func TestUnifiedMeterUnavailableBeforeDispatch(t *testing.T) {
	dir := t.TempDir()
	geo := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Pavilion","address":"23 Shore Road","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}}]}`
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(geo), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	y := NewYandex("folder", "mock-key")
	y.RequireAIExpenseLedger(nil)
	var dispatch atomic.Int32
	y.client = &http.Client{Transport: retrievalTransport(func(r *http.Request) (*http.Response, error) {
		dispatch.Add(1)
		return nil, errors.New("network should be blocked")
	})}
	provider := func(ctx context.Context, req citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
		_, e := y.SearchWeb(ctx, "mock exact building")
		return citymap.ResearchResult{}, e
	}
	if err = m.EnableUnifiedResearch(dir, 5, 100, 600000, true, provider); err != nil {
		t.Fatal(err)
	}
	id := "samui-osm-way-1"
	if _, code, err := m.UnifiedStart("samui", id, "user", false, nil, nil); code != 202 || err != nil {
		t.Fatal(code, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		d, _ := m.UnifiedRead("samui", id, "user", false, nil, nil)
		if d.Status == "failed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	usage, ok := m.UnifiedUsage("", 0, 100)
	if !ok || dispatch.Load() != 0 || usage.JobReservedMilliRub != 3000 || usage.CallCount != 1 || usage.Calls[0].Outcome != "not_dispatched" || usage.UnknownCallExposureMilliRub != 0 || usage.ObservedEstimatedMilliRub != 0 {
		t.Fatal("global accounting block was not a physical paid call", usage, dispatch.Load())
	}
}

func TestUnifiedNYCStreetAndBoroughIdentity(t *testing.T) {
	const source = "https://museum.example/exact"
	req := citymap.ResearchRequest{City: "nyc", ID: "nyc-oti-778052", Address: "350 5 ave", Name: "Empire State Building", Scope: "building", Accuracy: "strict", UnifiedFields: []string{"years"}}
	for _, tc := range []struct {
		header string
		want   bool
	}{
		{"350 Fifth Avenue, Manhattan, New York", true},
		{"New York, 350 5th Avenue, Manhattan", true},
		{"350 Fifth Avenue, Brooklyn, New York", false},
		{"351 Fifth Avenue, Manhattan, New York", false},
		{"350 Fifth Avenue, New York", false},
	} {
		t.Run(tc.header, func(t *testing.T) {
			quote := tc.header + ". Empire State Building. Year built: 1931."
			response, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "years", Value: "1931", URL: source, Excerpt: quote}}})
			out, e := verifyUnifiedFacts(req, string(response), []generalEvidence{{URL: source, Kind: "direct_page", Passages: []string{quote}}})
			if e != nil || (len(out.Claims["years"]) > 0) != tc.want {
				t.Fatal(out, e)
			}
		})
	}
}

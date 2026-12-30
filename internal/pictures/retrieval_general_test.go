package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

func TestGeneralSearchXMLRankedPassages(t *testing.T) {
	xml := `<yandexsearch><response><results><grouping>
 <group><doc><url>https://first.example/house</url><title>Дом, <hlword>Москва</hlword>, Тверская улица 10 к1</title><passages>
 <passage>В <hlword>Москве</hlword> на Тверской улице</passage><passage>Год постройки: 1972</passage><passage>secret@example.org</passage>
 </passages></doc></group><group><doc><url>https://second.example/house</url><title>Another house</title>
 <passages><passage><script>do not collect</script>Unsafe</passage></passages></doc></group>
 </grouping></results></response></yandexsearch>`
	y := NewYandex("folder", "test-key")
	y.searchURL = "https://search.example"
	y.client = retrievalHTTP(t, retrievalHTTPStep{method: "POST", url: searchEndpoint, status: 200, body: strings.NewReader(searchEnvelope(xml))})
	got, e := y.SearchWeb(t.Context(), `"Тверская улица 10 к1" Москва`)
	if e != nil || len(got) != 2 || got[0].URL != "https://first.example/house" || got[0].Title != "Дом, Москва, Тверская улица 10 к1" || got[0].Passages[0] != "В Москве на Тверской улице" || got[0].Passages[1] != "Год постройки: 1972" || got[0].Passages[2] != "" || got[1].Passages[0] != "" {
		t.Fatalf("%+v %v", got, e)
	}
}

func TestGeneralManagedQueriesLocalized(t *testing.T) {
	for _, tc := range []struct {
		city, name, address string
		n                   int
		local               string
	}{
		{"msk", "Дом архитектора", "улица Тверская, 10 к1", 2, "Москва"},
		{"samui", "Island Archive", "25 Coral Road", 3, "Koh Samui"},
		{"bangkok", "General Post Office", "1160 Charoen Krung Road", 3, "Bangkok"},
		{"spb", "Дом архитектора", "Невский проспект, 10", 2, "Санкт-Петербург"},
	} {
		req := citymap.ResearchRequest{City: tc.city, Name: tc.name, Address: tc.address, Scope: "building", Accuracy: "expanded"}
		q := generalRetrievalQueries(req)
		if len(q) != tc.n || !strings.Contains(q[0].Text, tc.local) || strings.Contains(q[0].Text, "site:") {
			t.Fatalf("%+v", q)
		}
		if tc.city == "msk" || tc.city == "spb" {
			if strings.Contains(q[0].Text, `"`+tc.address+`"`) || !strings.Contains(q[0].Text, "10") || !strings.Contains(q[1].Text, "10") {
				t.Fatalf("Russian query should retain structured address, not literal full quoted string: %+v", q)
			}
		} else if !strings.Contains(q[0].Text, `"`+tc.address+`"`) {
			t.Fatal(q)
		}
	}
	if q := generalRetrievalQueries(citymap.ResearchRequest{City: "msk", Scope: "building", Accuracy: "expanded"}); len(q) != 0 {
		t.Fatal(q)
	}
}

func testGeneralResearch(t *testing.T, req citymap.ResearchRequest, docs []webSearchResult, proposed []proposedFact) (map[string]citymap.Fact, int, int, error) {
	t.Helper()
	fake := &managedFake{docs: docs}
	extractCalls := 0
	r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"ru.wikipedia.org": true}, wait: func(context.Context) error { return nil }, read: func(context.Context, string) (string, error) { t.Fatal("unapproved page read"); return "", nil }}
	d, e := r.research(t.Context(), req, func(string) {}, func(_ context.Context, p string) (string, error) {
		extractCalls++
		if len(p) > 8000 {
			t.Fatal("prompt exceeds cap")
		}
		if strings.Contains(p, "booking.com") {
			t.Fatal("restricted source")
		}
		b, _ := json.Marshal(map[string]any{"facts": proposed})
		return string(b), nil
	})
	return d, fake.calls, extractCalls, e
}

func TestGeneralSearchMoscowExactNumberAndLiteralEvidence(t *testing.T) {
	const u = "https://property.example/house10"
	req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "balanced"}
	good := "Москва, улица Тверская, 10 к1. Год постройки: 1972."
	for _, tc := range []struct {
		name, src, quote, val string
		want, extracted       bool
	}{
		{"exact-number", good, good, "1972", true, true},
		{"wrong-corpus", "Москва, улица Тверская, 10 к2. Год постройки: 1972.", "Москва, улица Тверская, 10 к2. Год постройки: 1972.", "1972", false, false},
		{"wrong-number", "Москва, улица Тверская, 100 к1. Год постройки: 1972.", "Москва, улица Тверская, 100 к1. Год постройки: 1972.", "1972", false, false},
		{"building-suffix", "Москва, улица Тверская, 10 к1 с2. Год постройки: 1972.", "Москва, улица Тверская, 10 к1 с2. Год постройки: 1972.", "1972", false, false},
		{"invented-date", good, good, "1980", false, true},
		{"nonliteral-quote", good, "Москва, улица Тверская, 10 к1. Год постройки: 1980.", "1980", false, true},
		{"restoration", "Москва, улица Тверская, 10 к1. Реставрация завершена в 1972.", "Москва, улица Тверская, 10 к1. Реставрация завершена в 1972.", "1972", false, true},
		{"neighbor", "Москва, рядом с улица Тверская, 10 к1. Год постройки: 1972.", "Москва, рядом с улица Тверская, 10 к1. Год постройки: 1972.", "1972", false, false},
		{"stale-property", "Москва, улица Тверская, 10 к1. Бывший офис, год постройки: 1972.", "Москва, улица Тверская, 10 к1. Бывший офис, год постройки: 1972.", "1972", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, calls, ex, e := testGeneralResearch(t, req, []webSearchResult{{URL: u, Passages: [3]string{tc.src}}}, []proposedFact{{Field: "years", Value: tc.val, URL: u, Excerpt: tc.quote}})
			if e != nil || calls != 2 || (ex > 0) != tc.extracted || (d["years"].Value != "") != tc.want {
				t.Fatalf("facts=%+v search=%d extract=%d err=%v", d, calls, ex, e)
			}
			if tc.want && (d["years"].IsVerified() || d["years"].Confidence != "ai_found" || d["years"].Precision != "search_snippet" || d["years"].Source.Match != "yandex_search_snippet") {
				t.Fatal(d)
			}
		})
	}
}

func TestGeneralExpandedTitleAnchorNeverSynthesizesQuote(t *testing.T) {
	const u = "https://property.example/house10"
	goodTitle := "Дом в Москве, улица Тверская, 10 к1"
	const snippet = "Год постройки: 1972."
	for _, tc := range []struct {
		name, accuracy, title, passage, quote string
		want                                  bool
	}{
		{"balanced-no-title", "balanced", goodTitle, snippet, snippet, false},
		{"expanded-title", "expanded", goodTitle, snippet, snippet, true},
		{"wrong-corpus", "expanded", "Дом в Москве, улица Тверская, 10 к2", snippet, snippet, false},
		{"tenant-title", "expanded", "Ресторан в доме, Москва, улица Тверская, 10 к1", snippet, snippet, false},
		{"listing-title", "expanded", "Дом, Москва, улица Тверская, 10 к1. Купить квартиру", snippet, snippet, false},
		{"other-building-passage", "expanded", goodTitle, "Дом 15. " + snippet, snippet, false},
		{"invented-concatenation", "expanded", goodTitle, snippet, goodTitle + " " + snippet, false},
		{"opening-not-construction", "expanded", goodTitle, "Открыт в 1972.", "Открыт в 1972.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: tc.accuracy}
			d, _, _, e := testGeneralResearch(t, req, []webSearchResult{{URL: u, Title: tc.title, Passages: [3]string{tc.passage}}}, []proposedFact{{Field: "years", Value: "1972", URL: u, Excerpt: tc.quote}})
			if e != nil || (d["years"].Value != "") != tc.want {
				t.Fatalf("%+v %v", d, e)
			}
			if tc.want && (d["years"].Precision != "search_snippet_title" || d["years"].IsVerified()) {
				t.Fatal(d)
			}
		})
	}
}

func TestGeneralSearchSamuiScopeAndStaleName(t *testing.T) {
	const u = "https://property.example/site"
	for _, tc := range []struct {
		name, accuracy, scope, item, source, field, val string
		want                                            bool
	}{
		{"named-site", "balanced", "site", "Island Temple", "Island Temple is a Buddhist temple in Koh Samui.", "purpose", "Buddhist temple", true},
		{"site-construction", "expanded", "site", "Island Temple", "Island Temple is a Buddhist temple in Koh Samui, constructed in 1980.", "years", "1980", false},
		{"named-building-balanced", "balanced", "building", "Island Hotel", "Island Hotel is a hotel in Koh Samui.", "purpose", "hotel", false},
		{"named-building-expanded", "expanded", "building", "Island Hotel", "Island Hotel is a hotel in Koh Samui.", "purpose", "hotel", true},
		{"stale-site", "expanded", "site", "Island Hotel", "Island Hotel is formerly known as Coral Resort in Koh Samui.", "name", "Island Hotel", false},
		{"annex", "expanded", "building", "Island Hotel", "Island Hotel Annex is a hotel in Koh Samui.", "purpose", "hotel", false},
		{"prefix", "expanded", "building", "Island Hotel", "Grand Island Hotel is a hotel in Koh Samui.", "purpose", "hotel", false},
		{"phase", "expanded", "building", "SALA Samui Resort", "SALA Samui Resort beachfront phase is a hotel in Koh Samui.", "purpose", "hotel", false},
		{"airport", "expanded", "building", "Samui International Airport", "Samui International Airport is an airport in Koh Samui and was opened in 1989.", "years", "1989", false},
		{"wrong-city", "expanded", "site", "Island Temple", "Island Temple is a Buddhist temple in Phuket near Koh Samui.", "purpose", "Buddhist temple", false},
		{"generic-temple", "expanded", "site", "Chinese Temple", "Chinese Temple is a Buddhist temple in Koh Samui.", "purpose", "Buddhist temple", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := citymap.ResearchRequest{City: "samui", Name: tc.item, Scope: tc.scope, Accuracy: tc.accuracy}
			d, _, _, e := testGeneralResearch(t, req, []webSearchResult{{URL: u, Passages: [3]string{tc.source}}}, []proposedFact{{Field: tc.field, Value: tc.val, URL: u, Excerpt: tc.source}})
			if e != nil || (d[tc.field].Value != "") != tc.want {
				t.Fatalf("%+v %v", d, e)
			}
			if tc.want && d[tc.field].IsVerified() {
				t.Fatal(d)
			}
		})
	}
}

func TestGeneralSearchConflictAndRestrictedSources(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "balanced"}
	claims := map[string][]citymap.Fact{}
	req.AcceptedClaims = &claims
	var docs []webSearchResult
	var props []proposedFact
	for i, y := range []string{"1972", "1974"} {
		u := fmt.Sprintf("https://property%d.example/house", i)
		quote := "Москва, улица Тверская, 10 к1. Год постройки: " + y + "."
		docs = append(docs, webSearchResult{URL: u, Passages: [3]string{quote}})
		props = append(props, proposedFact{Field: "years", Value: y, URL: u, Excerpt: quote})
	}
	restricted := "https://booking.com/hotel/ru/house.html"
	docs = append(docs, webSearchResult{URL: restricted, Passages: [3]string{props[0].Excerpt}})
	props = append(props, proposedFact{Field: "years", Value: "1972", URL: restricted, Excerpt: props[0].Excerpt})
	d, _, _, e := testGeneralResearch(t, req, docs, props)
	if e != nil || len(d) != 0 || len(claims["years"]) != 2 {
		t.Fatalf("%+v %+v %v", d, claims, e)
	}
}

type generalSequenceSearch struct{ calls int }

func (s *generalSequenceSearch) SearchWeb(_ context.Context, q string) ([]webSearchResult, error) {
	s.calls++
	if s.calls == 1 {
		return []webSearchResult{{URL: "https://property.example/house", Passages: [3]string{"Москва, улица Тверская, 10 к1. Год постройки: 1972."}}}, nil
	}
	if s.calls == 2 {
		return nil, &statusError{operation: "research", code: http.StatusTooManyRequests, providerCode: "resource_exhausted"}
	}
	panic("search continued after 429")
}
func (s *generalSequenceSearch) ExtractBuilding(context.Context, string) (string, error) {
	panic("extract after 429")
}
func TestGeneralSearchStopsAfterQuotaErrorEvenWithPriorCandidate(t *testing.T) {
	s := &generalSequenceSearch{}
	r := &managedRetrieval{search: s, sourceHosts: map[string]bool{"ru.wikipedia.org": true}, wait: func(context.Context) error { return nil }, read: func(context.Context, string) (string, error) { t.Fatal("unauthorized read"); return "", nil }}
	req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "expanded"}
	d, e := r.research(t.Context(), req, func(string) {}, func(context.Context, string) (string, error) { t.Fatal("extraction after 429"); return "", nil })
	var status *statusError
	if !errors.As(e, &status) || status.code != 429 || s.calls != 2 || len(d) != 0 {
		t.Fatalf("%+v %v %d", d, e, s.calls)
	}
}

func TestGeneralSearchNoSourceNoExtraction(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "expanded"}
	d, calls, extract, e := testGeneralResearch(t, req, []webSearchResult{{URL: "https://property.example/house"}}, nil)
	if e != nil || len(d) != 0 || calls != 2 || extract != 0 {
		t.Fatalf("%+v %v %d %d", d, e, calls, extract)
	}
}

func TestGeneralReviewedDirectSourcePrecedenceAndMissingFieldFallback(t *testing.T) {
	const wiki = "https://ru.wikipedia.org/wiki/Пример"
	const snippet = "https://property.example/house"
	for _, tc := range []struct {
		directQuote, expected string
		verified              bool
	}{
		{"Москва, улица Тверская, 10 к1. Год постройки: 1972.", "1972", true},
		{"Москва, улица Тверская, 10 к1. Открыто в 1972.", "1974", false},
	} {
		t.Run(tc.directQuote, func(t *testing.T) {
			quote := "Москва, улица Тверская, 10 к1. Год постройки: 1974."
			fake := &managedFake{docs: []webSearchResult{{URL: wiki}, {URL: snippet, Passages: [3]string{quote}}}}
			r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"ru.wikipedia.org": true}, wait: func(context.Context) error { return nil }, read: func(_ context.Context, u string) (string, error) {
				if u != wiki {
					t.Fatal("unapproved read", u)
				}
				return tc.directQuote, nil
			}}
			claims := map[string][]citymap.Fact{}
			req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "expanded", AcceptedClaims: &claims}
			d, e := r.research(t.Context(), req, func(string) {}, func(_ context.Context, p string) (string, error) {
				if !strings.Contains(p, "direct_page") || !strings.Contains(p, "yandex_search_snippet") {
					t.Fatal("both source kinds required", p)
				}
				raw, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "years", Value: "1972", URL: wiki, Excerpt: tc.directQuote}, {Field: "years", Value: "1974", URL: snippet, Excerpt: quote}}})
				return string(raw), nil
			})
			if e != nil || d["years"].Value != tc.expected || d["years"].IsVerified() != tc.verified {
				t.Fatalf("%+v %+v %v", d, claims, e)
			}
			n := 1
			if tc.verified {
				n = 2
			}
			if len(claims["years"]) != n {
				t.Fatalf("%+v", claims)
			}
		})
	}
}

func TestGeneralSamuiPartialSiteAddressNotBuildingHistory(t *testing.T) {
	const u = "https://site.example/temple"
	for _, tc := range []struct {
		scope, quote, field, value string
		want                       bool
	}{
		{"site", "Island Temple is a Buddhist temple in Koh Samui, 124/11 Moo 3.", "purpose", "Buddhist temple", true},
		{"site", "Island Temple is a Buddhist temple in Koh Samui, 124/12 Moo 3.", "purpose", "Buddhist temple", false},
		{"building", "Island Temple is a Buddhist temple in Koh Samui, 124/11 Moo 3, built in 1980.", "years", "1980", false},
	} {
		req := citymap.ResearchRequest{City: "samui", Name: "Island Temple", Address: "124/11 Moo 3", Scope: tc.scope, Accuracy: "expanded"}
		d, _, _, e := testGeneralResearch(t, req, []webSearchResult{{URL: u, Passages: [3]string{tc.quote}}}, []proposedFact{{Field: tc.field, Value: tc.value, URL: u, Excerpt: tc.quote}})
		if e != nil || (d[tc.field].Value != "") != tc.want {
			t.Fatalf("%+v %v", d, e)
		}
	}
}

func TestGeneralRefusalPersistsTypedTraceAndNeverRetries(t *testing.T) {
	dir := t.TempDir()
	const id = "samui-osm-way-1"
	const snapshot = `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Island Temple","source":"OpenStreetMap"}}]}`
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(snapshot), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	journal := t.TempDir()
	// The fake search allows exactly the same selected evidence shape as the
	// real provider, but no network/provider requests are made.
	url := "https://property.example/" + strings.Repeat("long-public-property-slug-", 3)
	fake := &managedFake{docs: []webSearchResult{{URL: url, Passages: [3]string{"Island Temple is a Buddhist temple in Koh Samui."}}}}
	r := &managedRetrieval{search: fake, wait: func(context.Context) error { return nil }, read: func(context.Context, string) (string, error) {
		t.Error("unapproved page fetched")
		return "", errors.New("unexpected page")
	}}
	var extracts atomic.Int32
	extracts.Store(0)
	fn := func(ctx context.Context, req citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
		req.Accuracy, req.Scope = "expanded", "site"
		facts, e := r.research(ctx, req, stage, func(context.Context, string) (string, error) {
			extracts.Add(1)
			return "", chatRefusal("finish_reason_content_filter")
		})
		return citymap.ResearchResult{Facts: facts}, e
	}
	if err := m.EnableFullResearch(journal, 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	if _, code, err := m.Start(t.Context(), "samui", id, "u"); code != 202 || err != nil {
		t.Fatal(code, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		p, _ := m.TraceList("samui", id, 0, 10)
		if p.Total == 1 && p.Runs[0].Status == "failed" {
			runID := p.Runs[0].RunID
			run, ok := m.TraceDetail("samui", id, runID)
			var refused bool
			for _, e := range run.Errors {
				if e.Stage == "extracting" && e.Code == "refused" && e.RefusalCause == "finish_reason_content_filter" && e.HTTPStatus == 200 && e.Operation == "chat" && e.ProviderCode == "content_filter" {
					refused = true
				}
			}
			if !ok || !refused || extracts.Load() != 1 || len(run.SavedFacts) != 0 || len(run.SavedSiteFacts) != 0 || len(run.Retrieval) == 0 {
				t.Fatal(run, extracts.Load())
			}
			got := run.Retrieval[0].Results[0]
			if got.URL != "" || got.SourceOrigin != "https://property.example" || !got.URLRedacted || got.Decision != "selected" {
				t.Fatal(got)
			}
			raw, err := os.ReadFile(filepath.Join(journal, "research-traces", runID+".json"))
			if err != nil || strings.Contains(string(raw), "long-public-property-slug") || strings.Contains(string(raw), "Buddhist temple") {
				t.Fatal("private/unaccepted evidence persisted", err)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(p)
		}
		time.Sleep(time.Millisecond)
	}
}

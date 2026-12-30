package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

func TestManagedYandexXMLContract(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/v2/web/search":
			if r.Method != "POST" || r.Header.Get("Authorization") != "Api-Key test-key" {
				t.Error("wrong auth/method")
			}
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("bad JSON")
			}
			q := body["query"].(map[string]any)
			if q["searchType"] != "SEARCH_TYPE_COM" || body["responseFormat"] != "FORMAT_XML" || body["folderId"] != "folder" || q["queryText"] != "Bonny Hotel Koh Samui" {
				t.Error(body)
			}
			xml := `<yandexsearch><response><results><grouping><group><doc><url>https://hotel.example/</url><title>Hotel</title><passages><passage>PRIVATE SNIPPET</passage></passages></doc></group></grouping></results></response></yandexsearch>`
			if calls.Load() == 2 {
				xml = `<yandexsearch><response><error code="15">No results</error></response></yandexsearch>`
			}
			json.NewEncoder(w).Encode(map[string]any{"rawData": []byte(xml)})
		case "/v1/chat/completions":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["max_completion_tokens"] != float64(1500) || body["tools"] != nil || body["model"] != "gpt://folder/aliceai-llm-flash" {
				t.Error(body)
			}
			io.WriteString(w, `{"choices":[{"message":{"content":"{}"},"finish_reason":"stop"}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	y := NewYandex("folder", "test-key")
	y.searchURL = srv.URL + "/v2"
	y.url = srv.URL + "/v1"
	y.client = srv.Client()
	out, e := y.SearchWeb(context.Background(), "Bonny Hotel Koh Samui")
	if e != nil || len(out) != 1 || out[0].URL != "https://hotel.example/" {
		t.Fatal(out, e)
	}
	out, e = y.SearchWeb(context.Background(), "Bonny Hotel Koh Samui")
	if e != nil || len(out) != 0 {
		t.Fatal(out, e)
	}
	if _, e = y.ExtractBuilding(context.Background(), "extract"); e != nil {
		t.Fatal(e)
	}
	if calls.Load() != 3 {
		t.Fatal(calls.Load())
	}
}

type managedFake struct {
	docs  []webSearchResult
	calls int
	err   error
}

func (f *managedFake) SearchWeb(context.Context, string) ([]webSearchResult, error) {
	f.calls++
	return f.docs, f.err
}
func (f *managedFake) ExtractBuilding(context.Context, string) (string, error) {
	return "", errors.New("unexpected")
}
func TestManagedPrecisionAndCap(t *testing.T) {
	const source = "https://hotel.example/"
	const source2 = "https://other.example/"
	const name = "Bonny Hotel"
	quote := "Bonny-Hotel is a Hotel in Koh Samui."
	raw := "Bonny Hotel official site. " + quote + " Guestrooms at Bonny Hotel in Koh Samui are available."
	for _, tc := range []struct {
		mode, value, excerpt string
		want, verified       bool
	}{
		{"strict", "Hotel", quote, false, false},
		{"balanced", "Hotel", quote, true, false},
		{"expanded", "Гостиница", "Guestrooms at Bonny Hotel in Koh Samui are available.", true, false},
		{"balanced", "Гостиница", "Guestrooms at Bonny Hotel in Koh Samui are available.", false, false},
		{"strict", "Hotel", "Bonny Hotel official site. Bonny-Hotel is a Hotel in Koh Samui.", true, true},
		{"expanded", "Hotel", "Bonny Hotel Annex is a Hotel in Koh Samui.", false, false},
		{"expanded", "Hotel", "Hotels near Bonny Hotel in Koh Samui.", false, false},
	} {
		t.Run(tc.mode+tc.excerpt, func(t *testing.T) {
			fake := &managedFake{docs: []webSearchResult{{URL: "https://www.booking.com/hotel/th/bonny.html"}, {URL: "https://invalid.example/"}, {URL: source}, {URL: source2}}}
			reads, extracts := 0, 0
			r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"hotel.example": true, "other.example": true}, wait: func(context.Context) error { return nil }, read: func(_ context.Context, u string) (string, error) {
				reads++
				if u != source && u != source2 {
					t.Fatal("disallowed fetch", u)
				}
				return raw + " Bonny Hotel Annex is a Hotel in Koh Samui. Hotels near Bonny Hotel in Koh Samui.", nil
			}}
			d, e := r.research(context.Background(), citymap.ResearchRequest{City: "samui", Name: name, Accuracy: tc.mode}, func(string) {}, func(_ context.Context, prompt string) (string, error) {
				extracts++
				if strings.Contains(prompt, "booking.com") || strings.Contains(prompt, "invalid.example") {
					t.Fatal("unapproved source in extraction")
				}
				b, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "purpose", Value: tc.value, URL: source, Excerpt: tc.excerpt}}})
				return string(b), nil
			})
			if e != nil || (d["purpose"].Value != "") != tc.want || tc.want && d["purpose"].IsVerified() != tc.verified || fake.calls != 1 || reads != 2 || extracts != 1 {
				t.Fatal(d, e, fake.calls, reads, extracts)
			}
		})
	}
}

func TestManagedBoundsNoPaidFallbackOrUnauthorizedRead(t *testing.T) {
	for _, fail := range []bool{false, true} {
		fake := &managedFake{docs: []webSearchResult{{URL: "https://www.booking.com/hotel/th/bonny.html"}, {URL: "https://unapproved.example/"}, {URL: "https://127.0.0.1/secret"}, {URL: "https://hotel.example/?token=abc"}}}
		if fail {
			fake.err = errors.New("unavailable")
		}
		r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"hotel.example": true}, wait: func(context.Context) error { return nil }, read: func(context.Context, string) (string, error) { t.Fatal("unauthorized read"); return "", nil }}
		got, e := r.research(context.Background(), citymap.ResearchRequest{City: "samui", Name: "Bonny Hotel"}, func(string) {}, func(context.Context, string) (string, error) { t.Fatal("unexpected extraction"); return "", nil })
		want := 3
		if fail {
			want = 1
		}
		if len(got) != 0 || fake.calls != want || fail != (e != nil) {
			t.Fatal(got, e, fake.calls)
		}
	}
}
func TestManagedRobotsAndSafeURL(t *testing.T) {
	for _, tc := range []struct {
		text, path string
		want       bool
	}{
		{"User-agent: *\nDisallow:", "/hotel", true},
		{"User-agent: *\nDisallow: /private", "/private/room", false},
		{"User-agent: *\nDisallow: /private\nAllow: /private/room", "/private/room", true},
		{"User-agent: *\nDisallow: /*?secret", "/", true},
		{"User-agent: *\nCrawl-delay: 5\nDisallow:", "/", false},
		{"User-agent: other\nDisallow:", "/", false},
	} {
		if got := robotsAllows(tc.text, tc.path); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	for _, u := range []string{"http://hotel.example/", "https://127.0.0.1/", "https://private.local/", "https://hotels.example:8443/", "https://hotels.example/abc?secret=1", "https://user@hotel.example/", "https://hotel.example/%70rivate"} {
		if _, ok := safeRetrievalURL(u); ok {
			t.Fatal(u)
		}
	}
	r := &managedRetrieval{}
	now := time.Now()
	if e := r.waitSearch(context.Background()); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if e := r.waitSearch(ctx); !errors.Is(e, context.DeadlineExceeded) || time.Since(now) > time.Second {
		t.Fatal(e)
	}
}

type retrievalTransport func(*http.Request) (*http.Response, error)

func (f retrievalTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestManagedSourcePolicyNoRedirectOrRestrictedFetch(t *testing.T) {
	for _, mode := range []string{"ok", "denied", "missing", "redirect"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: retrievalTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Hostname() != "hotel.example" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
					t.Fatal(req.URL, req.Header)
				}
				response := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader("User-agent: *\nDisallow:")), Request: req}
				if req.URL.Path == "/robots.txt" {
					if mode == "denied" {
						response.Body = io.NopCloser(strings.NewReader("User-agent: *\nDisallow: /hotel"))
					}
					if mode == "missing" {
						response.StatusCode = 404
					}
				} else if mode == "redirect" {
					response.StatusCode = 302
					response.Header.Set("Location", "https://127.0.0.1/private")
				} else {
					response.Body = io.NopCloser(strings.NewReader("Public Hotel Koh Samui"))
				}
				return response, nil
			})}
			r := &managedRetrieval{sourceHosts: map[string]bool{"hotel.example": true, "booking.com": true}}
			if _, e := r.readAuthorized(context.Background(), "https://booking.com/hotel/x", client); !errors.Is(e, errRetrievalNotAllowed) || calls != 0 {
				t.Fatal(e, calls)
			}
			got, e := r.readAuthorized(context.Background(), "https://hotel.example/hotel", client)
			want := 2
			if mode == "denied" || mode == "missing" {
				want = 1
			}
			if calls != want || ((e == nil) != (mode == "ok")) || mode == "ok" && got != "Public Hotel Koh Samui" {
				t.Fatal(mode, calls, got, e)
			}
		})
	}
}

func TestWikipediaRobotsMainspaceAndLocalizedURLs(t *testing.T) {
	robots := "User-agent: *\nDisallow: /w/\nDisallow: /wiki/Special:*\nDisallow: /wiki/%E0%B8%9E%E0%B8%B4%E0%B9%80%E0%B8%A8%E0%B8%A9:*\nDisallow: /*?*\nDisallow: /wiki/Private*\nAllow: /wiki/Private_Public$\n"
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"/wiki/Koh_Samui", true}, {"/wiki/%E0%B8%81%E0%B8%B2%E0%B8%B0%E0%B8%AA%E0%B8%A1%E0%B8%B8%E0%B8%A2", true}, {"/w/index.php", false}, {"/wiki/Special:Search", false}, {"/wiki/Private", false}, {"/wiki/Private_Public", true}, {"/wiki/Private_Public_extra", false},
	} {
		if got := robotsAllows(robots, tc.path); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	if !robotsAllows("User-agent: *\nDisallow: /\nUser-agent: SteriaBuildingResearchBot\nAllow: /wiki/", "/wiki/Koh_Samui") {
		t.Fatal("specific group not selected")
	}
	for _, u := range []string{"https://en.wikipedia.org/wiki/Koh_Samui", "https://th.wikipedia.org/wiki/%E0%B9%80%E0%B8%81%E0%B8%B2%E0%B8%B0%E0%B8%AA%E0%B8%A1%E0%B8%B8%E0%B8%A2"} {
		if _, ok := safeRetrievalURL(u); !ok {
			t.Fatal(u)
		}
	}
	for _, u := range []string{"https://EN.WIKIPEDIA.ORG/w/index.php", "https://th.wikipedia.org/wiki/Special:Search", "https://en.wikipedia.org/wiki/File%3AFoo", "https://en.wikipedia.org/wiki/Article%2Fsub", "https://en.wikipedia.org/wiki/Foo?x=1"} {
		if _, ok := safeRetrievalURL(u); ok {
			t.Fatal(u)
		}
	}
}

func TestRobotsLeadingUTF8BOM(t *testing.T) {
	const policy = "\uFEFF# robots fixture\nUser-agent: OtherBot\nDisallow: /\n\nUser-agent: *\nDisallow: /w/\nDisallow: /wiki/Special:*\nDisallow: /*?*\n"
	for _, tc := range []struct {
		path string
		want bool
	}{{"/wiki/Wat_Lamai", true}, {"/wiki/Special:Search", false}, {"/w/index.php", false}} {
		if got := robotsAllows(policy, tc.path); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	// A BOM is permitted only at the beginning of the file, not embedded in
	// a directive or after a preceding line. Malformed content fails closed.
	if robotsAllows("# comment\n\uFEFFUser-agent: *\nDisallow:", "/wiki/Wat_Lamai") {
		t.Fatal("embedded BOM accepted")
	}
}

type targetedWikiFake struct{ queries []string }

func (f *targetedWikiFake) SearchWeb(_ context.Context, q string) ([]webSearchResult, error) {
	f.queries = append(f.queries, q)
	if q == `"Wat Lamai" site:en.wikipedia.org` {
		return []webSearchResult{{URL: "https://unapproved.example/Wat_Lamai"}, {URL: "https://en.wikipedia.org/wiki/Wat_Lamai"}}, nil
	}
	return []webSearchResult{{URL: "https://unapproved.example/Wat_Lamai"}, {URL: "https://www.booking.com/hotel/th/near-wat-lamai.html"}}, nil
}
func (f *targetedWikiFake) ExtractBuilding(context.Context, string) (string, error) {
	return "", errors.New("unexpected extract")
}

func TestManagedTargetsReviewedWikiWithinExistingBudget(t *testing.T) {
	req := citymap.ResearchRequest{City: "samui", Name: "Wat Lamai", Accuracy: "strict", RetrievalIdentity: &citymap.RetrievalIdentity{Name: "Wat Lamai", Aliases: []string{"วัดละไม"}, Scope: "site"}}
	fake := &targetedWikiFake{}
	const article = "https://en.wikipedia.org/wiki/Wat_Lamai"
	const quote = "Wat Lamai is a temple in Koh Samui."
	reads, extracts := 0, 0
	r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"en.wikipedia.org": true, "th.wikipedia.org": true}, wait: func(context.Context) error { return nil }, read: func(_ context.Context, url string) (string, error) {
		reads++
		if url != article {
			t.Fatal("unexpected source", url)
		}
		return quote, nil
	}}
	got, err := r.research(context.Background(), req, func(string) {}, func(_ context.Context, prompt string) (string, error) {
		extracts++
		if !strings.Contains(prompt, article) || strings.Contains(prompt, "unapproved.example") {
			t.Fatal(prompt)
		}
		b, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "purpose", Value: "temple", URL: article, Excerpt: quote}}})
		return string(b), nil
	})
	if err != nil || len(fake.queries) != 3 || reads != 1 || extracts != 1 || got["purpose"].Value != "temple" {
		t.Fatal(got, err, fake.queries, reads, extracts)
	}
	if !strings.Contains(fake.queries[0], `"Wat Lamai" Koh Samui`) || !strings.HasSuffix(fake.queries[0], "site:en.wikipedia.org") ||
		!strings.Contains(fake.queries[1], `"วัดละไม" เกาะสมุย`) || !strings.HasSuffix(fake.queries[1], "site:th.wikipedia.org") {
		t.Fatal(fake.queries)
	}
	// Unreviewed or disabled hosts are never selected into the query plan.
	onlyThai := retrievalQueries(req, map[string]bool{"th.wikipedia.org": true, "en.wikipedia.org": false})
	for _, q := range onlyThai {
		if !strings.HasSuffix(q.Text, "site:th.wikipedia.org") {
			t.Fatal(q)
		}
	}
	if len(retrievalQueries(req, nil)) != 0 {
		t.Fatal("empty allowlist should not spend")
	}
}

func TestManagedReviewedBilingualTempleDefinition(t *testing.T) {
	const article = "https://en.wikipedia.org/wiki/Wat_Example"
	const valid = "Wat Example (Thai: วัดตัวอย่าง, literally meaning example) is a Buddhist temple in Ko Samui."
	req := citymap.ResearchRequest{City: "samui", Name: "วัดตัวอย่าง", Scope: "site", Accuracy: "strict", RetrievalIdentity: &citymap.RetrievalIdentity{Name: "วัดตัวอย่าง", Aliases: []string{"Wat Example"}, Scope: "site"}}
	for _, tc := range []struct {
		name, text, value, field, url string
		edit                          func(*citymap.ResearchRequest)
		want                          bool
	}{
		{"exact bilingual definition", valid, "buddhist temple", "purpose", article, nil, true},
		{"literal generic category", valid, "temple", "purpose", article, nil, true},
		{"untrusted alias", valid, "temple", "purpose", article, func(r *citymap.ResearchRequest) { r.RetrievalIdentity.Aliases = []string{"Other Wat"} }, false},
		{"building scope", valid, "temple", "purpose", article, func(r *citymap.ResearchRequest) { r.Scope = "building"; r.RetrievalIdentity.Scope = "building" }, false},
		{"wrong Thai name", strings.Replace(valid, "วัดตัวอย่าง", "วัดผิด", 1), "temple", "purpose", article, nil, false},
		{"annex", "Wat Example Annex (Thai: วัดตัวอย่าง) is a Buddhist temple in Ko Samui.", "temple", "purpose", article, nil, false},
		{"nearby", "Building near Wat Example (Thai: วัดตัวอย่าง) is a Buddhist temple in Ko Samui.", "temple", "purpose", article, nil, false},
		{"different predicate", "Wat Example (Thai: วัดตัวอย่าง) is beside a Buddhist temple in Ko Samui.", "temple", "purpose", article, nil, false},
		{"different city", "Wat Example (Thai: วัดตัวอย่าง) is a Buddhist temple in Phuket.", "temple", "purpose", article, nil, false},
		{"name prefix collision", "Wat Example (Thai: วัดตัวอย่างใหม่) is a Buddhist temple in Ko Samui.", "temple", "purpose", article, nil, false},
		{"not reviewed wiki", valid, "temple", "purpose", "https://example.com/temple", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := req
			copyID := *req.RetrievalIdentity
			q.RetrievalIdentity = &copyID
			if tc.edit != nil {
				tc.edit(&q)
			}
			f := proposedFact{Field: tc.field, Value: tc.value, URL: tc.url, Excerpt: tc.text}
			if got := managedQuoteIdentity(q, f); got != tc.want {
				t.Fatalf("identity %v want %v", got, tc.want)
			}
		})
	}
	fake := &managedFake{docs: []webSearchResult{{URL: article}}}
	r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"en.wikipedia.org": true}, wait: func(context.Context) error { return nil }, read: func(context.Context, string) (string, error) { return valid, nil }}
	got, e := r.research(context.Background(), req, func(string) {}, func(context.Context, string) (string, error) {
		b, _ := json.Marshal(map[string]any{"facts": []proposedFact{
			{Field: "purpose", Value: "buddhist temple", URL: article, Excerpt: valid},
			{Field: "years", Value: "1932", URL: article, Excerpt: valid},
		}})
		return string(b), nil
	})
	if e != nil || !got["purpose"].IsVerified() || got["purpose"].Value != "buddhist temple" || got["years"].Value != "" || fake.calls > 3 {
		t.Fatal(got, e, fake.calls)
	}
}

func TestManagedWatSilaNguDistinctLanguageQueriesAndRecovery(t *testing.T) {
	const article = "https://en.wikipedia.org/wiki/Wat_Sila_Ngu"
	const quote = "Wat Sila Ngu (Thai: วัดศิลางู, literally meaning snake stone temple) is a Buddhist temple in Ko Samui."
	req := citymap.ResearchRequest{
		City: "samui", Name: "วัดศิลางู", Scope: "site", Accuracy: "strict",
		RetrievalIdentity: &citymap.RetrievalIdentity{
			Name: "วัดศิลางู", Scope: "site", Aliases: []string{"Wat Sila Ngu"}, Locality: "มะเร็ต, 84320",
		},
	}
	want := []string{`"Wat Sila Ngu" Koh Samui site:en.wikipedia.org`, `"วัดศิลางู" เกาะสมุย มะเร็ต, 84320 site:th.wikipedia.org`, `"Wat Sila Ngu" site:en.wikipedia.org`}
	for _, code := range []int{1, 400, 503} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := int(calls.Add(1)) - 1
				var body struct{ Query struct{ QueryText string } }
				if json.NewDecoder(r.Body).Decode(&body) != nil || i >= len(want) || body.Query.QueryText != want[i] {
					t.Errorf("unexpected search %d: %v", i, body)
				}
				var xml string
				switch i {
				case 0:
					xml = `<yandexsearch><response><error code="15">No results</error></response></yandexsearch>`
				case 1:
					if code == 1 {
						xml = `<yandexsearch><response><error code="1">SECRET body</error></response></yandexsearch>`
					} else {
						w.WriteHeader(code)
						io.WriteString(w, `{"code":"invalid_argument","message":"SECRET body"}`)
						return
					}
				default:
					xml = `<yandexsearch><response><results><grouping><group><doc><url>` + article + `</url></doc></group></grouping></results></response></yandexsearch>`
				}
				json.NewEncoder(w).Encode(map[string]any{"rawData": []byte(xml)})
			}))
			defer srv.Close()
			y := NewYandex("folder", "test-key")
			y.searchURL = srv.URL
			y.client = srv.Client()
			reads, extracts := 0, 0
			retriever := &managedRetrieval{search: y, sourceHosts: map[string]bool{"en.wikipedia.org": true, "th.wikipedia.org": true}, wait: func(context.Context) error { return nil }, read: func(_ context.Context, u string) (string, error) {
				reads++
				if u != article {
					t.Fatal(u)
				}
				return quote, nil
			}}
			got, e := retriever.research(context.Background(), req, func(string) {}, func(_ context.Context, prompt string) (string, error) {
				extracts++
				if !strings.Contains(prompt, article) || strings.Contains(prompt, "SECRET") {
					t.Fatal(prompt)
				}
				b, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "purpose", Value: "Buddhist temple", URL: article, Excerpt: quote}}})
				return string(b), nil
			})
			if e != nil || calls.Load() != 3 || reads != 1 || extracts != 1 || !got["purpose"].IsVerified() {
				t.Fatal(got, e, calls.Load(), reads, extracts)
			}
		})
	}
}

func TestManagedSearchFatalCodesNeverContinue(t *testing.T) {
	for _, tc := range []struct {
		err          error
		http, xml    int
		reason, code string
	}{
		{&searchXMLFailure{31}, 200, 31, "provider_auth", ""},
		{&searchXMLFailure{32}, 200, 32, "rate_limited", ""},
		{&searchXMLFailure{42}, 200, 42, "provider_auth", ""},
		{&searchXMLFailure{55}, 200, 55, "rate_limited", ""},
		{&searchXMLFailure{100}, 200, 100, "refused", ""},
		{&searchXMLFailure{37}, 200, 37, "provider_request", ""},
		{&searchXMLFailure{999}, 200, 999, "provider_request", ""},
		{&statusError{code: 401, providerCode: "unauthenticated"}, 401, 0, "provider_auth", "unauthenticated"},
		{&statusError{code: 429, providerCode: "resource_exhausted"}, 429, 0, "rate_limited", "resource_exhausted"},
		{&statusError{code: 400, providerCode: "content_filter"}, 400, 0, "refused", "content_filter"},
		{&statusError{code: 400}, 400, 0, "provider_request", ""},
		{&statusError{code: 500, providerCode: "failed_precondition"}, 500, 0, "provider_request", "failed_precondition"},
	} {
		f := &managedFake{err: tc.err}
		r := &managedRetrieval{search: f, sourceHosts: map[string]bool{"en.wikipedia.org": true, "th.wikipedia.org": true}, wait: func(context.Context) error { return nil }}
		got, e := r.research(context.Background(), citymap.ResearchRequest{City: "samui", Name: "Wat Sila Ngu"}, func(string) {}, func(context.Context, string) (string, error) { t.Fatal("unexpected extraction"); return "", nil })
		if len(got) != 0 || e == nil || f.calls != 1 {
			t.Fatal(tc.err, got, e, f.calls)
		}
		var tr citymap.TraceRetrieval
		if searchFailure(tc.err, &tr) || tr.HTTPStatus != tc.http || tr.SearchXMLCode != tc.xml || tr.ProviderCode != tc.code || tr.Reason != tc.reason {
			t.Fatal(tc.err, tr)
		}
	}
}

func TestManagedSearchRecoverableAllFailedNotNoMatch(t *testing.T) {
	f := &managedFake{err: &searchXMLFailure{1}}
	r := &managedRetrieval{search: f, sourceHosts: map[string]bool{"en.wikipedia.org": true, "th.wikipedia.org": true}, wait: func(context.Context) error { return nil }}
	got, e := r.research(context.Background(), citymap.ResearchRequest{City: "samui", Name: "Wat Sila Ngu"}, func(string) {}, func(context.Context, string) (string, error) { t.Fatal("unexpected extraction"); return "", nil })
	if len(got) != 0 || e == nil || f.calls != 3 {
		t.Fatal(got, e, f.calls)
	}
	var tr citymap.TraceRetrieval
	if !searchFailure(e, &tr) || tr.SearchXMLCode != 1 || tr.HTTPStatus != 200 || tr.Reason != "invalid_prompt" {
		t.Fatal(tr)
	}
}

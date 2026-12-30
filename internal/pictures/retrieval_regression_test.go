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
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/citymap"
)

// Each step is consumed exactly once. Both provider and source requests end
// here, including an unexpected redirect, fallback or replay.
type retrievalHTTPStep struct {
	method, url string
	status      int
	mime        string
	body        io.Reader
	header      http.Header
	err         error
	inspect     func(*http.Request)
}

func retrievalHTTP(t *testing.T, steps ...retrievalHTTPStep) *http.Client {
	t.Helper()
	count := 0
	t.Cleanup(func() {
		if count != len(steps) {
			t.Errorf("made %d requests, want %d", count, len(steps))
		}
	})
	return &http.Client{Transport: retrievalTransport(func(req *http.Request) (*http.Response, error) {
		t.Helper()
		count++
		if count > len(steps) {
			t.Fatalf("unexpected request #%d: %s %s", count, req.Method, req.URL)
		}
		s := steps[count-1]
		if req.Method != s.method || req.URL.String() != s.url {
			t.Fatalf("request #%d = %s %s, want %s %s", count, req.Method, req.URL, s.method, s.url)
		}
		if s.inspect != nil {
			s.inspect(req)
		}
		if s.err != nil {
			return nil, s.err
		}
		header := s.header.Clone()
		if header == nil {
			header = make(http.Header)
		}
		if s.mime != "" {
			header.Set("Content-Type", s.mime)
		}
		res := &http.Response{StatusCode: s.status, Header: header, Request: req, Body: http.NoBody}
		if s.body != nil {
			res.Body = io.NopCloser(s.body)
		}
		return res, nil
	})}
}

const searchEndpoint = "https://search.example/web/search"

func searchEnvelope(xml string) string {
	b, _ := json.Marshal(map[string][]byte{"rawData": []byte(xml)})
	return string(b)
}

func TestRetrievalSearchFailureStopsPaidWorkflow(t *testing.T) {
	const diagnostic = "private provider detail"
	for _, tc := range []struct {
		name                  string
		status                int
		body                  io.Reader
		header                http.Header
		transportErr, wantErr error
		wantCode              string
		wantXMLCode           int
	}{
		{name: "quota with retry-after", status: 429, header: http.Header{"Retry-After": {"1"}}, body: strings.NewReader(`{"error":{"code":"RESOURCE_EXHAUSTED","message":"private provider detail"}}`), wantCode: "resource_exhausted"},
		{name: "redirect", status: 307, header: http.Header{"Location": {"https://other.example/search"}}},
		{name: "unknown outcome", transportErr: errors.New(diagnostic)},
		{name: "broken body", status: 200, body: iotest.ErrReader(io.ErrUnexpectedEOF), wantErr: errProviderTruncated},
		{name: "response too large", status: 200, body: strings.NewReader(strings.Repeat(" ", retrievalMaxSearchAnswer+1)), wantErr: errProviderTruncated},
		{name: "invalid base64", status: 200, body: strings.NewReader(`{"rawData":"!"}`), wantErr: errProviderInvalidSchema},
		{name: "incomplete XML", status: 200, body: strings.NewReader(searchEnvelope("<yandexsearch>")), wantErr: errProviderInvalidSchema},
		{name: "XML provider error", status: 200, body: strings.NewReader(searchEnvelope(`<yandexsearch><response><error code="42">private provider detail</error></response></yandexsearch>`)), wantXMLCode: 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			y := NewYandex("folder", "test-key")
			y.searchURL = "https://search.example"
			step := retrievalHTTPStep{method: "POST", url: searchEndpoint, status: tc.status, body: tc.body, header: tc.header, err: tc.transportErr}
			steps := []retrievalHTTPStep{step}
			if tc.transportErr != nil {
				// A lost response permits only the remaining distinct, preplanned queries.
				variants := []string{
					`"Island Archive" Koh Samui site:archive.example`,
					`"Island Archive" เกาะสมุย site:archive.example`,
					`"Island Archive" site:archive.example`,
				}
				steps = make([]retrievalHTTPStep, len(variants))
				for i, want := range variants {
					steps[i] = step
					steps[i].inspect = func(req *http.Request) {
						var body struct{ Query struct{ QueryText string } }
						if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
							t.Fatal(err)
						}
						if got := body.Query.QueryText; got != want {
							t.Fatalf("search POST %d: got %q, want %q", i+1, got, want)
						}
					}
				}
			}
			y.client = retrievalHTTP(t, steps...)
			r := managedRetrieval{search: y, sourceHosts: map[string]bool{"archive.example": true}, wait: func(context.Context) error { return nil }}
			facts, err := r.research(t.Context(), citymap.ResearchRequest{City: "samui", Name: "Island Archive"}, func(string) {}, y.ExtractBuilding)
			if err == nil || len(facts) != 0 || strings.Contains(err.Error(), diagnostic) {
				t.Fatalf("facts = %v, err = %v", facts, err)
			}
			if tc.wantXMLCode != 0 {
				var failure *searchXMLFailure
				if !errors.As(err, &failure) || failure.code != tc.wantXMLCode {
					t.Fatalf("err = %v, want search XML code %d", err, tc.wantXMLCode)
				}
				return
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			var status *statusError
			if !errors.As(err, &status) || status.code != tc.status || status.operation != "research" || status.providerCode != tc.wantCode {
				t.Fatalf("unexpected provider failure: %#v", err)
			}
		})
	}
}

func TestRetrievalAuthorizedReadBoundaries(t *testing.T) {
	const host = "https://archive.example"
	const allow = "User-agent: *\nAllow: /\n"
	// The byte limit falls inside a four-byte character, after two continuation bytes.
	prefix := strings.Repeat("a", retrievalMaxPage-3)
	for _, tc := range []struct {
		name, robots, robotsType, pageType string
		page                               io.Reader
		want                               string
		wantErr                            error
	}{
		{name: "oversized policy tail might deny", robots: allow + strings.Repeat("#", 64<<10), robotsType: "text/plain", wantErr: errRetrievalPolicy},
		{name: "HTML policy", robots: allow, robotsType: "text/html", wantErr: errRetrievalPolicy},
		{name: "binary article", robots: allow, robotsType: "text/plain", pageType: "image/png", page: strings.NewReader("not evidence"), wantErr: errRetrievalPolicy},
		{name: "interrupted article", robots: allow, robotsType: "text/plain", pageType: "text/html", page: iotest.ErrReader(io.ErrUnexpectedEOF), wantErr: errRetrievalUnavailable},
		{name: "invalid article encoding", robots: allow, robotsType: "text/plain", pageType: "text/plain", page: strings.NewReader("article\xff"), wantErr: errRetrievalUnavailable},
		{name: "partial UTF-8 at limit", robots: allow, robotsType: "text/plain", pageType: "text/plain", page: strings.NewReader(prefix + "🏛tail"), want: prefix},
		{name: "unclosed active markup at limit", robots: allow, robotsType: "text/plain", pageType: "text/html", page: strings.NewReader("Archive<SCRIPT>" + strings.Repeat("x", retrievalMaxPage) + "</SCRIPT>"), want: "Archive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := []retrievalHTTPStep{{method: "GET", url: host + "/robots.txt", status: 200, mime: tc.robotsType, body: strings.NewReader(tc.robots)}}
			if tc.page != nil {
				steps = append(steps, retrievalHTTPStep{method: "GET", url: host + "/article", status: 200, mime: tc.pageType, body: tc.page})
			}
			r := managedRetrieval{sourceHosts: map[string]bool{"archive.example": true}}
			got, err := r.readAuthorized(t.Context(), host+"/article", retrievalHTTP(t, steps...))
			if !errors.Is(err, tc.wantErr) || got != tc.want {
				t.Fatalf("read = %d bytes, %v; want %d bytes, %v", len(got), err, len(tc.want), tc.wantErr)
			}
		})
	}
}

func TestRetrievalSearchDocumentLimit(t *testing.T) {
	var xml strings.Builder
	xml.WriteString("<yandexsearch><response><results><grouping>")
	var want []webSearchResult
	for i := 0; i < 7; i++ {
		u := fmt.Sprintf("https://archive.example/page/%d", i)
		fmt.Fprintf(&xml, "<group><doc><url>%s</url></doc></group>", u)
		if i < 5 {
			want = append(want, webSearchResult{URL: u})
		}
	}
	xml.WriteString("</grouping></results></response></yandexsearch>")
	y := NewYandex("folder", "test-key")
	y.searchURL = "https://search.example"
	y.client = retrievalHTTP(t, retrievalHTTPStep{method: "POST", url: searchEndpoint, status: 200, body: strings.NewReader(searchEnvelope(xml.String()))})
	if got, err := y.SearchWeb(t.Context(), strings.Repeat("ก", 400)); err != nil || !slices.Equal(got, want) {
		t.Fatalf("results = %v, %v; want %v", got, err, want)
	}
	for _, invalid := range []string{"", strings.Repeat("ก", 401)} {
		if got, err := y.SearchWeb(t.Context(), invalid); !errors.Is(err, errInvalidPrompt) || len(got) != 0 {
			t.Fatalf("invalid query returned %v, %v", got, err)
		}
	}
}

func TestRetrievalImportedAddressEvidence(t *testing.T) {
	// Exercise the same public map fields that seed an unnamed building search.
	const snapshot = `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-24",
	"geometry":{"type":"Polygon","coordinates":[[[100,9.5],[100.001,9.5],[100.001,9.501],[100,9.501],[100,9.5]]]},
	"properties":{"address":"25 Coral Road","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/24"}}]}`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(snapshot), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	d, ok := m.Detail("samui", "samui-osm-way-24")
	if !ok || d.Name != "" || d.Address != "25 Coral Road" {
		t.Fatalf("unexpected imported building: %+v", d)
	}
	req := citymap.ResearchRequest{City: d.City, ID: d.ID, Name: d.Name, Address: d.Address, Managed: true, Accuracy: "strict", SkipPhoto: true}

	const host = "https://archive.example"
	const article = host + "/public"
	const quote = "The building at 25 Coral Road in Koh Samui was built in 1926."
	const neighbor = "The library at 125 Coral Road in Koh Samui was designed by Coral Studio."
	// A private contact in an earlier matching window must not reach the extractor.
	const privateNote = "resident name withheld"
	page := "25 Coral Road: " + privateNote + " " + strings.Repeat("ก", 460) + " " + quote + " " + neighbor
	answer, err := json.Marshal(map[string][]proposedFact{"facts": {
		{Field: "years", Value: "1926", URL: article, Excerpt: quote},
		{Field: "architect", Value: "Coral Studio", URL: article, Excerpt: neighbor},
		{Field: "style", Value: "modern", URL: article, Excerpt: "The building at 25 Coral Road in Koh Samui is modern."},
		{Field: "name", Value: "Coral", URL: host + "/ignored", Excerpt: quote},
	}})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": string(answer)}}}})
	if err != nil {
		t.Fatal(err)
	}
	const docs = "<doc><url>" + host + "/closed</url></doc><doc><url>" + host + "/closed</url></doc><doc><url>" + host + "/offline</url></doc><doc><url>" + article + "</url></doc><doc><url>" + host + "/ignored</url></doc>"
	searchBody := searchEnvelope("<yandexsearch><response><results><grouping><group>" + docs + "</group></grouping></results></response></yandexsearch>")
	checkQuery := func(r *http.Request) {
		var body struct{ Query struct{ QueryText string } }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Query.QueryText != `"25 Coral Road" Koh Samui site:archive.example` {
			t.Fatalf("query = %q, %v", body.Query.QueryText, err)
		}
	}
	robots := func() retrievalHTTPStep {
		return retrievalHTTPStep{method: "GET", url: host + "/robots.txt", status: 200, mime: "text/plain", body: strings.NewReader("User-agent: *\nDisallow: /closed")}
	}
	for _, tc := range []struct {
		name, chat string
		wantErr    error
	}{
		{"literal cited evidence", string(chat), nil},
		{"explicit refusal", `{"choices":[{"message":{"refusal":"declined"}}]}`, errProviderFiltered},
		{"malformed extraction", `{"choices":[{"message":{"content":"not JSON"},"finish_reason":"stop"}]}`, errInvalidAnswer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			searchStep := retrievalHTTPStep{method: "POST", url: searchEndpoint, status: 200, body: strings.NewReader(searchBody), inspect: checkQuery}
			client := retrievalHTTP(t, searchStep, robots(), robots(),
				retrievalHTTPStep{method: "GET", url: host + "/offline", err: io.ErrUnexpectedEOF}, robots(),
				retrievalHTTPStep{method: "GET", url: article, status: 200, mime: "text/html", body: strings.NewReader(page)},
				retrievalHTTPStep{method: "POST", url: "https://model.example/chat/completions", status: 200, body: strings.NewReader(tc.chat), inspect: func(r *http.Request) {
					var body struct{ Messages []struct{ Content string } }
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 1 {
						t.Fatalf("extraction messages = %v, %v", body.Messages, err)
					}
					prompt := body.Messages[0].Content
					if !strings.Contains(prompt, article) || !strings.Contains(prompt, strings.ToLower(quote)) || strings.Contains(prompt, privateNote) || strings.Contains(prompt, host+"/ignored") {
						t.Fatal("extraction did not receive only the selected public evidence")
					}
				}})
			y := NewYandex("folder", "test-key")
			y.client, y.url, y.searchURL = client, "https://model.example", "https://search.example"
			s, err := NewService(t.TempDir(), Cities["spb"], y, 3)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.EnableManagedRetrieval([]string{"  ARCHIVE.EXAMPLE ", ""}); err != nil {
				t.Fatal(err)
			}
			s.managed.wait = func(context.Context) error { return nil }
			s.managed.read = func(ctx context.Context, u string) (string, error) { return s.managed.readAuthorized(ctx, u, client) }
			result, err := s.ResearchMapFeature(t.Context(), req, func(string) {})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("research err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if len(result.Facts) != 0 {
					t.Fatalf("failed extraction returned facts: %v", result.Facts)
				}
				return
			}
			f := result.Facts["years"]
			if len(result.Facts) != 1 || f.Value != "1926" || f.Source.URL != article || f.Confidence != "verified" || f.Evidence != "exact_excerpt" {
				t.Fatalf("facts for imported address = %+v", result.Facts)
			}
		})
	}
}

func TestRetrievalSourceConfiguration(t *testing.T) {
	s := &Service{studio: NewYandex("folder", "test-key")}
	if err := s.EnableManagedRetrieval([]string{"archive.example"}); err != nil {
		t.Fatal(err)
	}
	for _, hosts := range [][]string{nil, {" "}, {"new.example", "bad.example/path"}, {"booking.com"}} {
		if err := s.EnableManagedRetrieval(hosts); err == nil {
			t.Fatalf("accepted host list %q", hosts)
		}
		if !s.ManagedRetrievalEnabled() || len(s.managed.sourceHosts) != 1 || !s.managed.sourceHosts["archive.example"] {
			t.Fatal("invalid configuration replaced the last good allowlist")
		}
	}
	if err := (&Service{studio: &fakeStudio{}}).EnableManagedRetrieval([]string{"archive.example"}); err == nil {
		t.Fatal("accepted studio without web search")
	}
}

func TestRetrievalWaitPreservesBudgetOnCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := managedRetrieval{}
		start := time.Now()
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if err := r.waitSearch(canceled); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled start: %v", err)
		}
		if err := r.waitSearch(t.Context()); err != nil || time.Since(start) != 0 {
			t.Fatalf("first start after cancellation: %v, elapsed %v", err, time.Since(start))
		}
		if err := r.waitSearch(t.Context()); err != nil || time.Since(start) != time.Second {
			t.Fatalf("second start: %v, elapsed %v", err, time.Since(start))
		}
	})
}

func TestRetrievalImportedQueryHints(t *testing.T) {
	hosts := map[string]bool{"archive.example": true, "en.wikipedia.org": true, "th.wikipedia.org": true}
	id := citymap.RetrievalIdentity{Scope: "site", Name: "Island\u200bArchive", Address: "25 Coral Road", Locality: "Maret", Aliases: []string{"หอจดหมายเหตุ"}}
	want := []retrievalQuery{{"en", `"Island Archive" Koh Samui Maret 25 Coral Road site:en.wikipedia.org`}, {"th", `"หอจดหมายเหตุ" เกาะสมุย site:th.wikipedia.org`}, {"en", `"Island Archive" site:archive.example`}}
	if got := retrievalQueries(citymap.ResearchRequest{RetrievalIdentity: &id}, hosts); !slices.Equal(got, want) {
		t.Fatalf("queries for imported site = %+v", got)
	}
	id.Scope = "nearby"
	if got := retrievalQueries(citymap.ResearchRequest{RetrievalIdentity: &id}, hosts); len(got) != 0 {
		t.Fatalf("used nearby identity: %+v", got)
	}
	id.Scope = "building"
	id.Name = strings.Repeat("ก", 101)
	q := retrievalQueries(citymap.ResearchRequest{RetrievalIdentity: &id}, hosts)
	if len(q) == 0 || !strings.HasPrefix(q[0].Text, `"`+strings.Repeat("ก", 100)+`"`) || !utf8.ValidString(q[0].Text) {
		t.Fatalf("truncated imported name: %v", q)
	}
}

func TestRetrievalRobotsPolicyBeforeArticle(t *testing.T) {
	// A localized path and its percent-encoded spelling must select the
	// same robots rule. Equal-length Allow wins across matching groups.
	const path = "/wiki/%E0%B8%81"
	const host = "https://th.wikipedia.org"
	const agent = "User-agent: SteriaBuildingResearchBot\n"
	for _, tc := range []struct {
		name, rules string
		allow       bool
	}{
		{"localized deny", agent + "Disallow: /wiki/ก", false},
		{"equal allow across groups", agent + "Disallow: /wiki/ก\n" + agent + "Allow: /wiki/%e0%b8%81", true},
		{"sitemap and accepted delay", "Sitemap: https://archive.example/index\n" + agent + "Crawl-delay: 1\nAllow: /", true},
		{"bad directive", agent + "Allow /", false},
		{"rule before any agent", "Allow: /\n" + agent + "Allow: /", false},
		{"empty agent", "User-agent: \nAllow: /", false},
		{"bad rule escape", agent + "Allow: /wiki/%xz", false},
		{"relative rule", agent + "Allow: wiki", false},
		{"unsupported request rate", agent + "Request-rate: 1/60", false},
		{"unknown applicable restriction", agent + "Visit-time: 0900-1000", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := []retrievalHTTPStep{{method: "GET", url: host + "/robots.txt", status: 200, mime: "text/plain", body: strings.NewReader(tc.rules)}}
			if tc.allow {
				steps = append(steps, retrievalHTTPStep{method: "GET", url: host + path, status: 200, mime: "text/plain", body: strings.NewReader("article")})
			}
			r := managedRetrieval{sourceHosts: map[string]bool{"th.wikipedia.org": true}}
			got, err := r.readAuthorized(t.Context(), host+path, retrievalHTTP(t, steps...))
			if tc.allow {
				if err != nil || got != "article" {
					t.Fatalf("allowed read = %q, %v", got, err)
				}
			} else if got != "" || !errors.Is(err, errRetrievalPolicy) {
				t.Fatalf("denied read = %q, %v", got, err)
			}
		})
	}
}

func TestRetrievalEvidenceWindows(t *testing.T) {
	req := citymap.ResearchRequest{City: "samui", Name: "Island Archive"}
	// The location must occur in the retained quote. An unrelated mention of
	// Samui in the footer cannot establish that this building is on the island.
	gap := strings.Repeat("🏝", 251)
	for _, page := range []string{
		"Island Archive in Phuket.",
		"Koh Samui features another archive.",
		"Island Archive." + gap + " Koh Samui",
		"Koh Samui. Island Archive. Resident name withheld.",
	} {
		if got := sourceEvidence(req, page); got != "" {
			t.Fatalf("unexpected evidence: %q", got)
		}
	}
	page := "prefix " + gap + " Island Archive in Koh Samui, first. " + gap +
		" Island Archive in Koh Samui, second. " + gap + " Island Archive in Koh Samui, third. " + gap +
		" Island Archive in Koh Samui, fourth."
	got := sourceEvidence(req, page)
	if !utf8.ValidString(got) || strings.Count(got, "island archive") != 3 || !strings.Contains(got, "third.") || strings.Contains(got, "fourth.") || strings.Contains(got, "prefix") {
		t.Fatalf("unexpected bounded evidence (%d bytes, valid UTF-8 = %v)", len(got), utf8.ValidString(got))
	}
}

func TestRetrievalCancellationBeforeNetwork(t *testing.T) {
	y := NewYandex("folder", "test-key")
	y.client = retrievalHTTP(t)
	for _, beforeWait := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		if beforeWait {
			cancel()
		}
		r := managedRetrieval{sourceHosts: map[string]bool{"archive.example": true}, search: y, wait: func(ctx context.Context) error {
			if beforeWait {
				t.Fatal("canceled search entered the limiter")
			}
			cancel()
			return ctx.Err()
		}}
		facts, err := r.research(ctx, citymap.ResearchRequest{City: "samui", Name: "Island Archive"}, func(string) {}, y.ExtractBuilding)
		cancel()
		if len(facts) != 0 || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled search returned %v, %v", facts, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := retrievalHTTP(t, retrievalHTTPStep{method: "GET", url: "https://archive.example/robots.txt", status: 200, mime: "text/plain", body: strings.NewReader("User-agent: *\nAllow: /"), inspect: func(*http.Request) { cancel() }})
	r := managedRetrieval{sourceHosts: map[string]bool{"archive.example": true}, wait: func(ctx context.Context) error { return ctx.Err() }}
	page, err := r.readAuthorized(ctx, "https://archive.example/article", client)
	if page != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("article read after cancellation = %q, %v", page, err)
	}
}

func TestRetrievalExpandedNamePreservesProvenance(t *testing.T) {
	const url = "https://directory.example/listing"
	const mirror = "https://archive.example/listing"
	const quote = "Island Hotel 4 floors no elevator is in Koh Samui."
	name := proposedFact{Field: "name", Value: "Island Hotel", URL: url, Excerpt: quote}
	notice := name
	notice.Value = "Island Hotel 4 floors no elevator"
	other := name
	other.MatchedName = "Different Hotel"
	for _, tc := range []struct {
		name       string
		proposals  []proposedFact
		confidence string
	}{
		{"listing notices stay uncertain", []proposedFact{notice, notice}, "ai_found"},
		{"verified literal name takes priority", []proposedFact{notice, name}, "verified"},
		{"normalization cannot undo an identity rejection", []proposedFact{other, notice}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			search := &managedFake{docs: []webSearchResult{{URL: url}, {URL: mirror}}}
			r := managedRetrieval{search: search, sourceHosts: map[string]bool{"directory.example": true, "archive.example": true}, wait: func(context.Context) error { return nil }, read: func(context.Context, string) (string, error) { return quote, nil }}
			reply, err := json.Marshal(map[string][]proposedFact{"facts": tc.proposals})
			if err != nil {
				t.Fatal(err)
			}
			facts, err := r.research(t.Context(), citymap.ResearchRequest{City: "samui", Name: "Island Hotel", Accuracy: "expanded"}, func(string) {}, func(context.Context, string) (string, error) { return string(reply), nil })
			if err != nil {
				t.Fatal(err)
			}
			f, ok := facts["name"]
			if ok != (tc.confidence != "") || ok && (f.Value != "Island Hotel" || f.Source.URL != url || f.Confidence != tc.confidence) {
				t.Fatalf("canonical name = %+v, present = %v; want confidence %q", f, ok, tc.confidence)
			}
		})
	}
}

func TestRetrievalBilingualEvidenceNeedsExplicitTranslation(t *testing.T) {
	const thai = "วัดตัวอย่าง"
	const alias = "Coral Temple"
	req := citymap.ResearchRequest{City: "samui", Name: thai, Scope: "site", RetrievalIdentity: &citymap.RetrievalIdentity{Scope: "site", Name: thai, Aliases: []string{"Wat", thai, alias}}}
	for _, tc := range []struct {
		name, subject, value string
		want                 bool
	}{
		{"pronunciation gloss", alias + " (Thai: " + thai + ", pronounced wat tua yang)", "temple", true},
		{"missing parenthesis", alias + " Thai: " + thai + ", pronounced wat tua yang", "temple", false},
		{"nested parenthesis", alias + " (Thai: " + thai + " (new name))", "temple", false},
		{"wrong language", alias + " (Lao: " + thai + ", pronounced wat tua yang)", "temple", false},
		{"competing alias", alias + " (Thai: " + thai + ", Coral Annex)", "temple", false},
		{"unattested denomination", alias + " (Thai: " + thai + ")", "buddhist temple", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := proposedFact{Field: "purpose", Value: tc.value, URL: "https://en.wikipedia.org/wiki/Coral_Temple", Excerpt: tc.subject + " is a temple in Ko Samui."}
			if got := managedQuoteIdentity(req, f); got != tc.want {
				t.Fatalf("accepted %q for %q = %v, want %v", f.Value, f.Excerpt, got, tc.want)
			}
		})
	}
}

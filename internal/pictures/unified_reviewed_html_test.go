package pictures

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

// Minimal structural fixture based on the public Russian Wikipedia Манеж
// page reviewed 31 Dec 2026; SHA256 e3f3b612192ee98c17fa24607f981ff72484ff762f44e56b37fb2f818c6d104f.
// Visible source prose is synthetic; actual printfooter marker is retained.
const wikiRestrictedFooter = `<div class="printfooter" data-nosnippet="">RESTRICTED TEXT <a href="/wiki/Hidden">secret</a></div>`

func TestReviewedHTMLSubtreeBeforeDOM(t *testing.T) {
	raw := `<meta name="robots" content="index,follow"><main><p>visible text</p>` + wikiRestrictedFooter + `<p>last visible</p></main>`
	if unifiedPageAllowed(raw) {
		t.Fatal("old whole-page false rejection fixture")
	}
	page, root, ok := reviewedHTML(raw)
	if !ok || root == nil || strings.Contains(page, "RESTRICTED TEXT") || strings.Contains(page, "secret") || strings.Contains(page, "data-nosnippet") || !strings.Contains(page, "visible text") || !strings.Contains(page, "last visible") || !strings.Contains(page, reviewedGap) {
		t.Fatal(ok, page)
	}
	for _, p := range []string{
		`<meta name="robots" content="noai"><p>visible</p>`,
		`<meta name="ROBOTS" content="no&#115;nippet">` + raw,
		`<meta name="googlebot" content="max-snippet: 20">` + raw,
		`<meta name="robots" content="none">` + raw,
		`<div data-nosnippet><meta name="robots" content="noindex">hidden</div>` + raw,
		`<div data-nosnippet>подпишитесь, чтобы продолжить чтение</div>` + raw,
		`<div data-nosnippet><b>hidden</div>visible`,
		`<div data-nosnippet><b>hidden</b>`,
		`<div data-nosnippet/>hidden`,
		`<span data-nosnippet data-nosnippet="false">hidden</span>`,
		`<meta name="robots" content="index" content="nosnippet">` + raw,
		`<div data-noai="">hidden</div>`,
		`<div data-nosnippet><svg><circle/></svg></div>`,
	} {
		if safe, _, yes := reviewedHTML(p); yes {
			t.Fatalf("unsafe document allowed input %q output %s", p, safe)
		}
	}
}
func TestReviewedHTMLDoesNotJoinRestrictedRecord(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Address: "Тверская улица, 10 к1", UnifiedFields: []string{"architect"}}
	u := "https://ru.wikipedia.org/wiki/Exact_building"
	page := `<meta name="robots" content="index,follow"><table class="infobox"><caption>Жилой дом</caption><tr><th>Адрес</th><td>Москва, ул. Тверская, 10 к1</td></tr><tr><th>Архитектор</th><td>И. И. Ива<span data-nosnippet>NOT</span>нов</td></tr></table>`
	safe, _, ok := reviewedHTML(page)
	if !ok || len(unifiedMoscowRecordClaims(req, u, safe)) != 0 || len(unifiedPageWindows(req, safe)) != 0 {
		t.Fatal(ok, safe)
	}
}
func umScopedPage(body string) string {
	return umRank22Page + `<main><div id="intro"><h1 class="` + umIntroTitleClass + `">Дом беседующих змей. Усадьба Латышевых — Бахрушиных — Бардыгиных</h1><div class="` + umIntroDescriptionClass + `">` + body + `</div></div></main>`
}
func scopedTestClaims(t *testing.T, req citymap.ResearchRequest, u, page string) map[string][]citymap.Fact {
	t.Helper()
	safe, root, ok := reviewedHTML(page)
	if !ok {
		return nil
	}
	var structured map[string][]citymap.Fact
	if strings.Contains(u, "um.mos.ru") {
		structured = unifiedUMMoscowClaims(req, u, safe)
	} else {
		structured = reviewedWikiStructured(req, u, root)
	}
	return scopedMoscowClaims(req, u, safe, root, structured)
}
func TestUnifiedUMScopeExactIdentityOnly(t *testing.T) {
	// Synthetic body statements, intentionally not asserted to be facts of
	// real DEV22; its real source contributed only two style observations.
	// The source's reviewed DOM intro shape was checked 31 Dec 2026,
	// SHA256 1b660db3e52c303a5dd02e8887e3c47d62e05d3f0a1f9fa09587fffe29a8f6d3.
	req := umRank22Req()
	req.UnifiedFields = []string{"architect", "purpose", "original_purpose", "style"}
	body := `<p>Архитектор здания — И. И. Иванов.</p><p>Первоначально здание построено как жилой дом.</p><p>Сегодня здание используется как музей. Это важное место.</p><p>Здание выполнено в стиле классицизм.</p>`
	page := umScopedPage(body)
	got := scopedTestClaims(t, req, umRank22URL, page)
	if len(got) != 3 || got["architect"][0].Value != "И. И. Иванов" || got["purpose"][0].Value != "музей" || got["original_purpose"][0].Value != "жилой дом" || len(got["style"]) != 0 {
		t.Fatal(got)
	}
	for _, facts := range got {
		for _, f := range facts {
			if f.Confidence != "ai_found" || f.Precision != "source_expanded_literal" || f.Source.License != "CC BY 3.0" || f.Source.URL != umRank22URL {
				t.Fatal(f)
			}
		}
	}
	for _, p := range []string{
		strings.Replace(page, "строение 1", "строение 2", 1),
		strings.Replace(page, "37.649927232123", "37.649999999999", 1),
		strings.Replace(page, `<h1 class="`+umIntroTitleClass+`">Дом беседующих змей.`, `<h1 class="`+umIntroTitleClass+`">Соседний дом.`, 1),
		umScopedPage(body + `<p>улица Тверская, 10 с2.</p>`),
		umScopedPage(body + `<p>Соседний флигель построен позднее.</p>`),
		umScopedPage(body + `<p>Строение 2 имело другое назначение.</p>`),
		umScopedPage(`<p>Архитектор здания — И. И. Ива<span data-nosnippet>not</span>нов.</p>`),
		umScopedPage(`<p>Архитектор здания — <a href="/houses/another/">И. Иванов</a>.</p>`),
		umScopedPage(`<p hidden>Архитектор здания — И. И. Иванов.</p>`),
		umRank22Page + `<article><p>Архитектор здания — И. И. Иванов.</p></article>`,
	} {
		if c := scopedTestClaims(t, req, umRank22URL, p); len(c) != 0 {
			t.Fatal("wrong scope promoted", c)
		}
	}
	conflict := umScopedPage(`<p>Архитектор здания — И. И. Иванов.</p><p>Архитектор здания — П. П. Петров.</p>`)
	if c := scopedTestClaims(t, req, umRank22URL, conflict); len(c) != 0 {
		t.Fatal(c)
	}
	req.UnifiedFields = []string{"years", "architect"}
	p := umScopedPage(`<p>В 1911 году архитектором была выполнена реконструкция.</p><p>Здание открыто в 1900 году.</p><p>Здание было построено в 1904 году.</p>`)
	c := scopedTestClaims(t, req, umRank22URL, p)
	// Already structured broad period is known; never overwrite with a body date.
	if len(c) != 0 {
		t.Fatal(c)
	}
}
func wikiScopedPage(table, paragraphs string) string {
	return `<meta name="robots" content="index,follow"><main class="mw-body" id="content"><header><h1 id="firstHeading">Жилой дом</h1></header><div id="mw-content-text"><div class="mw-content-ltr mw-parser-output"><section id="mwAQ">` + table + paragraphs + `</section><section><p>Архитектор здания — П. П. Петров.</p></section></div></div></main>` + wikiRestrictedFooter
}
func TestUnifiedWikiScopedLeadAndNoModel(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Address: "Тверская улица, 10 к1", UnifiedFields: []string{"years"}}
	u := "https://ru.wikipedia.org/wiki/Exact_building"
	table := `<table class="infobox"><caption>Жилой дом</caption><tr><th>Адрес</th><td>Москва, ул. Тверская, 10 к1</td></tr></table>`
	page := wikiScopedPage(table, `<p>Здание было построено в 1910 году. Это самостоятельное здание.</p>`)
	c := scopedTestClaims(t, req, u, page)
	if len(c) != 1 || c["years"][0].Value != "1910" || c["years"][0].Confidence != "ai_found" || c["years"][0].Precision != "source_expanded_literal" {
		t.Fatal(c)
	}
	wrong := strings.Replace(table, "10 к1", "10 к2", 1)
	for _, p := range []string{
		wikiScopedPage(strings.Replace(table, "Москва, ул. Тверская, 10 к1", "<span hidden>Москва, ул. Тверская, 10 к1</span>", 1), `<p>Здание было построено в 1910 году.</p>`),
		wikiScopedPage(`<div hidden>`+table+`</div>`, `<p>Здание было построено в 1910 году.</p>`),
		wikiScopedPage(wrong, `<p>Здание было построено в 1910 году.</p>`) + table,
		wikiScopedPage(table, `<p>Здание было построено в 1910 году.</p><p>улица Спиридоновка, 10.</p>`),
		wikiScopedPage(table, `<p>Здание было <span data-nosnippet>не</span>построено в 1910 году.</p>`),
		wikiScopedPage(table, `<p>Здание было перестроено в 1910 году.</p>`),
		strings.Replace(page, "<caption>Жилой дом</caption>", "<caption>Другой жилой дом</caption>", 1),
	} {
		if c := scopedTestClaims(t, req, u, p); len(c) != 0 {
			t.Fatal(c)
		}
	}
	fake := &unifiedFixtureSearch{docs: []webSearchResult{{URL: u}}}
	r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"ru.wikipedia.org": true}, wait: func(context.Context) error { return nil }, read: func(context.Context, string) (string, error) { return page, nil }}
	got, e := r.unifiedBuilding(t.Context(), req, func(string) {})
	if e != nil || len(got.Claims["years"]) != 1 || fake.extract != 0 || got.UnifiedDiagnostics.PolicyDenied != 0 || got.UnifiedDiagnostics.StructuredClaims != 1 {
		t.Fatal(got, e, fake.extract)
	}
}
func TestUnifiedMultipleRobotsHeadersAndFiniteSnippet(t *testing.T) {
	for _, tag := range []string{"nosnippet", "googlebot: none", "max-snippet: 20", "max-snippet=0", "noai", "noindex"} {
		n := 0
		r := &managedRetrieval{sourceHosts: map[string]bool{"ru.wikipedia.org": true}, unifiedPolicy: true}
		c := &http.Client{Transport: aiExpenseTestTransport(func(req *http.Request) (*http.Response, error) {
			n++
			if n == 1 {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader("User-agent: *\nAllow: /\n"))}, nil
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/html"}, "X-Robots-Tag": []string{"index,follow", tag}}, Body: io.NopCloser(strings.NewReader("<p>data</p>"))}, nil
		})}
		_, e := r.readAuthorized(t.Context(), "https://ru.wikipedia.org/wiki/Exact_building", c)
		if !errors.Is(e, errRetrievalPolicy) || sourceReadReason(e) != "page_header" || n != 2 {
			t.Fatal(tag, e, n)
		}
	}
}
func TestReviewedPublicHTMLLocalFixture(t *testing.T) {
	// Optional local-only verification against a previously permitted public
	// page snapshot; CI uses minimal structural fixtures above, never network.
	for _, name := range []string{"STERIA_WIKI_PUBLIC_HTML_FIXTURE", "STERIA_UM_PUBLIC_HTML_FIXTURE"} {
		p := os.Getenv(name)
		if p == "" {
			continue
		}
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		safe, _, ok := reviewedHTML(string(b))
		if !ok {
			t.Fatal(name, "reviewed source still fails closed")
		}
		if name == "STERIA_WIKI_PUBLIC_HTML_FIXTURE" && (!strings.Contains(safe, reviewedGap) || strings.Contains(safe, "data-nosnippet")) {
			t.Fatal("restricted footer not excluded")
		}
		if name == "STERIA_UM_PUBLIC_HTML_FIXTURE" && len(unifiedUMMoscowClaims(umRank22Req(), umRank22URL, safe)["style"]) != 1 {
			t.Fatal("existing real UM fields lost")
		}
	}
}

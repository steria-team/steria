package pictures

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

const moscowMapCorner = "https://www.moscowmap.ru/streets/ipatyevsky-pereulok/dom-9-1-str-1.html"

func moscowMapAnswer(extra string) string {
	return `<yandexsearch><response><results><grouping><group><doc><url>` + moscowMapCorner + `</url>
 <title><hlword>Ипатьевский</hlword> <hlword>переулок</hlword> д. 9/1 строение 1 на карте Москвы: год...</title>` + extra + `</doc></group></grouping></results></response></yandexsearch>`
}

func searchMoscowMapAnswer(t *testing.T, xml string) webSearchResult {
	t.Helper()
	y := NewYandex("folder", "test-key")
	y.searchURL = "https://search.example"
	y.client = retrievalHTTP(t, retrievalHTTPStep{method: "POST", url: searchEndpoint, status: 200, body: strings.NewReader(searchEnvelope(xml))})
	got, e := y.SearchWeb(t.Context(), "Ипатьевский переулок 9")
	if e != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, e)
	}
	return got[0]
}

// The paid run of 1 January 2027 found the page and lost its description.
func TestMoscowMapYearFromTheAnswerFields(t *testing.T) {
	const about = "Ипатьевский переулок, дом 9/1 строение 1: кирпичное <hlword>здание</hlword> 1966 <hlword>года</hlword>, 3 этажа, метро «Китай-город» — 210 метров."
	req := citymap.ResearchRequest{City: "msk", Address: "Ипатьевский переулок, 9/1 с1", Scope: "building", UnifiedFields: []string{"years"}}
	for _, c := range []struct{ name, extra, want string }{
		{"headline", "<headline>" + about + "</headline><passages><passage>Рядом: Никольская улица, дом 1900 года.</passage></passages>", "1966"},
		{"extended text", "<properties><extended-text>" + about + "</extended-text></properties>", "1966"},
		{"passage", "<passages><passage>Схема проезда</passage><passage>" + about + "</passage></passages>", "1966"},
		{"soft hyphen", "<headline>" + strings.Replace(about, "кирпичное", "кир\u00adпичное", 1) + "</headline>", "1966"},
		{"uncut title", "<headline>Ипатьевский переулок д. 9/1 строение 1 на карте Москвы: индекс 103132, год постройки 1966</headline>", "1966"},
		{"another house", "<headline>" + strings.Replace(about, "9/1", "7/1", 1) + "</headline>", ""},
		{"fields disagree", "<headline>" + about + "</headline><passages><passage>" + strings.Replace(about, "1966", "1950", 1) + "</passage></passages>", ""},
		{"no address", "<headline>Кирпичное здание 1966 года.</headline>", ""},
		{"only a title", "", ""},
	} {
		d := searchMoscowMapAnswer(t, moscowMapAnswer(c.extra))
		got, reason := moscowMapTitleClaims(req, d, nil)
		value := ""
		if len(got["years"]) == 1 {
			value = got["years"][0].Value
		}
		if value != c.want {
			t.Errorf("%s: %q, want %q (%s)", c.name, value, c.want, reason)
		}
		if s := moscowMapSearched(d); len(s) == 0 || c.extra != "" && !strings.HasPrefix(s[0], "Описание: ") && !strings.HasPrefix(s[0], "Фрагмент: ") {
			t.Errorf("%s: the journal has no text: %q", c.name, s)
		}
	}
	// Other sites keep the old rule: nothing but the title and the passages.
	other := searchMoscowMapAnswer(t, strings.Replace(moscowMapAnswer("<headline>"+about+"</headline>"), "www.moscowmap.ru", "other.example", 1))
	if other.About != [2]string{} {
		t.Fatalf("%+v", other)
	}
	if s := moscowMapSearched(searchMoscowMapAnswer(t, moscowMapAnswer("<headline>mail@example.org</headline>"))); !slices.Contains(s, "Часть текста скрыта проверкой безопасности.") || strings.Contains(strings.Join(s, ""), "example.org") {
		t.Fatalf("%q", s)
	}
}

func TestMoscowMapPageIsReadAgainInALaterAnswer(t *testing.T) {
	const title = "Ипатьевский переулок д. 9/1 строение 1 на карте Москвы: год..."
	first := webSearchResult{URL: moscowMapCorner, Title: title}
	later := first
	later.About[0] = "Ипатьевский переулок, дом 9/1 строение 1: кирпичное здание 1966 года, 3 этажа."
	older := first
	older.About[0] = strings.Replace(later.About[0], "1966", "1950", 1)
	disagree := older
	disagree.Passages[0] = later.About[0]
	exact := webSearchResult{URL: strings.Replace(moscowMapCorner, "9-1", "9", 1), Title: "Ипатьевский переулок д. 9 строение 1 на карте Москвы"}
	for _, c := range []struct {
		name  string
		first []webSearchResult
		want  string
	}{
		{"description comes later", []webSearchResult{first}, "1966"},
		{"the first answer disagreed", []webSearchResult{disagree}, ""},
		{"the first answer had the exact house", []webSearchResult{first, exact}, ""},
	} {
		search := &scriptedSearch{answers: map[string][]webSearchResult{"": c.first, moscowMapSite: {later}}}
		r := &managedRetrieval{search: search, sourceHosts: map[string]bool{"www.mos.ru": true, "um.mos.ru": true}, wait: func(context.Context) error { return nil },
			read: func(context.Context, string) (string, error) { t.Error("page opened"); return "", nil }}
		req := citymap.ResearchRequest{City: "msk", Address: "Ипатьевский переулок, 9 с1", Scope: "building", UnifiedFields: []string{"years"}, UnifiedAddressKnown: func(string) bool { return false }}
		got, e := r.unifiedBuilding(context.Background(), req, func(string) {})
		value := ""
		if len(got.Claims["years"]) == 1 {
			value = got.Claims["years"][0].Value
		}
		if e != nil || value != c.want || len(search.queries) != 3 {
			t.Errorf("%s: %+v %v %q", c.name, got.Claims, e, search.queries)
		}
	}
}

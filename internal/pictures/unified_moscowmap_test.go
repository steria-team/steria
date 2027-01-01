package pictures

import (
	"context"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func TestMoscowMapYearComesOnlyFromExactTitle(t *testing.T) {
	const page = "https://www.moscowmap.ru/streets/pyatnitskaya-ulitsa/dom-5-str-1.html"
	const title = "Пятницкая улица д. 5 строение 1 на карте Москвы: индекс 115035, год постройки 1880"
	for _, c := range []struct{ name, url, title, address, want string }{
		{"exact", page, title, "Пятницкая улица, 5 с1", "1880"},
		{"fraction", page, "Пятницкая улица д. 6/1 строение 9 на карте Москвы: год постройки 1875", "Пятницкая улица, 6/1 с9", "1875"},
		{"corpus", page, "Тверская улица д. 10 корпус 2 на карте Москвы: 3 организации, год постройки 1972", "улица Тверская, 10 к2", "1972"},
		{"other structure", page, title, "Пятницкая улица, 5 с2", ""},
		{"no structure", page, title, "Пятницкая улица, 5", ""},
		{"other house", page, title, "Пятницкая улица, 15 с1", ""},
		{"no year", page, "Пятницкая улица д. 5 строение 1 на карте Москвы", "Пятницкая улица, 5 с1", ""},
		{"cut year", page, "Пятницкая улица д. 5 строение 1 на карте Москвы: год постройки 18...", "Пятницкая улица, 5 с1", ""},
		{"placeholder", page, strings.Replace(title, "1880", "1917", 1), "Пятницкая улица, 5 с1", ""},
		{"future", page, strings.Replace(title, "1880", "2999", 1), "Пятницкая улица, 5 с1", ""},
		{"other section", "https://www.moscowmap.ru/realty/5.html", title, "Пятницкая улица, 5 с1", ""},
	} {
		req := citymap.ResearchRequest{City: "msk", Address: c.address, Scope: "building", UnifiedFields: []string{"years"}}
		got, reason := moscowMapTitleClaims(req, webSearchResult{URL: c.url, Title: c.title}, nil)
		value := ""
		if len(got["years"]) == 1 {
			value = got["years"][0].Value
			if got["years"][0].IsVerified() {
				t.Errorf("%s: verified", c.name)
			}
		}
		if value != c.want {
			t.Errorf("%s: %q, want %q (%s)", c.name, value, c.want, reason)
		}
	}
	if moscowMapHost("https://moscowmap.ru.example.org/streets/a.html") {
		t.Error("foreign host")
	}
}

func TestMoscowMapSearchNeverOpensPageOrCallsModel(t *testing.T) {
	const page = "https://www.moscowmap.ru/streets/pyatnitskaya-ulitsa/dom-5-str-1.html"
	fake := &unifiedFixtureSearch{docs: []webSearchResult{{URL: page, Title: "Пятницкая улица д. 5 строение 1 на карте Москвы: год постройки 1880"}}}
	r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"www.mos.ru": true}, wait: func(context.Context) error { return nil }, read: func(context.Context, string) (string, error) {
		t.Error("page opened")
		return "", nil
	}}
	req := citymap.ResearchRequest{City: "msk", Address: "Пятницкая улица, 5 с1", Scope: "building", UnifiedFields: []string{"years"}}
	got, e := r.unifiedBuilding(context.Background(), req, func(string) {})
	if e != nil || len(got.Claims["years"]) != 1 || got.Claims["years"][0].Value != "1880" || fake.extract != 0 || fake.calls != 1 {
		t.Fatalf("%+v %v calls %d/%d", got.Claims, e, fake.calls, fake.extract)
	}
}

func TestMoscowMapTakesTheThirdQueryOnlyForAMissingYear(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Address: "Пятницкая улица, 5 с1", Scope: "building", UnifiedFields: []string{"years"}}
	hosts := map[string]bool{"www.mos.ru": true, "um.mos.ru": true}
	q := targetUnifiedQueries(req, unifiedQueries(req), hosts)
	if len(q) != 3 || !strings.HasSuffix(q[2].Text, "site:moscowmap.ru") || !strings.HasSuffix(q[1].Text, "site:www.mos.ru") {
		t.Fatalf("%+v", q)
	}
	req.UnifiedFields = []string{"style"}
	if q = targetUnifiedQueries(req, unifiedQueries(req), hosts); !strings.HasSuffix(q[2].Text, "site:um.mos.ru") {
		t.Fatalf("%+v", q)
	}
}

// The owner's example of 1 January 2027: a cut title, the year only in the
// description, and a corner number that the map does not have.
func TestMoscowMapCutTitleAndCornerNumber(t *testing.T) {
	const site = "https://www.moscowmap.ru/streets/ipatyevsky-pereulok/"
	corner := webSearchResult{URL: site + "dom-9-1-str-1.html", Title: "Ипатьевский переулок д. 9/1 строение 1 на карте Москвы: год...",
		Passages: [3]string{"Ипатьевский переулок, дом 9/1 строение 1: кирпичное здание 1966 года, 3 этажа, метро «Китай-город» — 210 метров."}}
	plain := webSearchResult{URL: site + "dom-9.html", Title: "Ипатьевский переулок д. 9 на карте Москвы: индекс 103132, год...",
		Passages: [3]string{"Ипатьевский переулок, дом 9: здание 1900 года."}}
	exact := webSearchResult{URL: site + "dom-9-str-1.html", Title: "Ипатьевский переулок д. 9 строение 1 на карте Москвы"}
	second := webSearchResult{URL: site + "dom-9-3-str-1.html", Title: "Ипатьевский переулок д. 9/3 строение 1 на карте Москвы"}
	stranger := corner
	stranger.Passages[0] = strings.Replace(corner.Passages[0], "9/1", "7/1", 1)
	conflict := corner
	conflict.Title = "Ипатьевский переулок д. 9/1 строение 1 на карте Москвы: год постройки 1950"
	free, taken := func(string) bool { return false }, func(a string) bool { return a == "Ипатьевский переулок, 9/1 с1" }
	for _, c := range []struct {
		name, address string
		known         func(string) bool
		doc           webSearchResult
		others        []webSearchResult
		want          string
	}{
		{"corner", "Ипатьевский переулок, 9 с1", free, corner, []webSearchResult{corner, plain}, "1966"},
		{"same number", "Ипатьевский переулок, 9/1 с1", nil, corner, nil, "1966"},
		{"plain house", "Ипатьевский переулок, 9", free, plain, []webSearchResult{corner, plain}, "1900"},
		{"plain is not the structure", "Ипатьевский переулок, 9 с1", free, plain, nil, ""},
		{"plain is not the corner", "Ипатьевский переулок, 9", free, corner, nil, ""},
		{"other structure", "Ипатьевский переулок, 9 с2", free, corner, nil, ""},
		{"longer number", "Ипатьевский переулок, 19 с1", free, corner, nil, ""},
		{"map has the corner house", "Ипатьевский переулок, 9 с1", taken, corner, nil, ""},
		{"map was not asked", "Ипатьевский переулок, 9 с1", nil, corner, nil, ""},
		{"exact result exists", "Ипатьевский переулок, 9 с1", free, corner, []webSearchResult{corner, exact}, ""},
		{"two corner numbers", "Ипатьевский переулок, 9 с1", free, corner, []webSearchResult{corner, second}, ""},
		{"description of another house", "Ипатьевский переулок, 9 с1", free, stranger, nil, ""},
		{"title and description disagree", "Ипатьевский переулок, 9 с1", free, conflict, nil, ""},
	} {
		req := citymap.ResearchRequest{City: "msk", Address: c.address, Scope: "building", UnifiedFields: []string{"years"}, UnifiedAddressKnown: c.known}
		got, reason := moscowMapTitleClaims(req, c.doc, c.others)
		value := ""
		if len(got["years"]) == 1 {
			value = got["years"][0].Value
		}
		if value != c.want {
			t.Errorf("%s: %q, want %q (%s)", c.name, value, c.want, reason)
		}
	}
}

// Five opened pages used to cancel the MoscowMap query (Дом Пашкова).
func TestMoscowMapIsAskedAfterThePageLimit(t *testing.T) {
	var docs []webSearchResult
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		docs = append(docs, webSearchResult{URL: "https://www.mos.ru/news/item/" + n + "/", Title: "Новость"})
	}
	search := &scriptedSearch{answers: map[string][]webSearchResult{
		"":            docs,
		moscowMapSite: {{URL: "https://www.moscowmap.ru/streets/a/b.html", Title: "улица Воздвиженка д. 3/5 строение 1 на карте Москвы: год постройки 1786"}},
	}}
	reads := 0
	r := &managedRetrieval{search: search, sourceHosts: map[string]bool{"www.mos.ru": true, "um.mos.ru": true}, wait: func(context.Context) error { return nil },
		read: func(context.Context, string) (string, error) { reads++; return "<p>Ничего</p>", nil }}
	req := citymap.ResearchRequest{City: "msk", Name: "Дом Пашкова", Address: "улица Воздвиженка, 3/5 с1", Scope: "building", UnifiedFields: []string{"years", "style"}}
	got, e := r.unifiedBuilding(context.Background(), req, func(string) {})
	if e != nil || len(got.Claims["years"]) != 1 || got.Claims["years"][0].Value != "1786" || reads != 5 || len(search.queries) != 2 {
		t.Fatalf("%+v %v reads %d %q", got.Claims, e, reads, search.queries)
	}
	if !strings.HasPrefix(search.queries[0], "Дом Пашкова ") {
		t.Errorf("no name in %q", search.queries[0])
	}
	req.Name = "Пятёрочка"
	if q := unifiedQueries(req); strings.Contains(q[0].Text, "Пятёрочка") {
		t.Errorf("a tenant in %q", q[0].Text)
	}
}

type scriptedSearch struct {
	answers map[string][]webSearchResult
	queries []string
}

func (s *scriptedSearch) SearchWeb(_ context.Context, q string) ([]webSearchResult, error) {
	s.queries = append(s.queries, q)
	if at := strings.LastIndex(q, " site:"); at >= 0 && (s.answers[q[at:]] != nil || q[at:] == moscowMapSite) {
		return s.answers[q[at:]], nil
	}
	return s.answers[""], nil
}
func (s *scriptedSearch) ExtractBuilding(context.Context, string) (string, error) { return "", nil }

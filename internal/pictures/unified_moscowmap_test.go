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
		got, reason := moscowMapTitleClaims(req, webSearchResult{URL: c.url, Title: c.title})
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

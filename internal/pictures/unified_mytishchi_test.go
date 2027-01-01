package pictures

import (
	"context"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func mytishchiRequest(address string, fields ...string) citymap.ResearchRequest {
	return citymap.ResearchRequest{City: "msk", Locality: citymap.MytishchiLocality, Address: address, Scope: "building", UnifiedFields: fields, UnifiedAddressKnown: func(string) bool { return false }}
}

func TestMytishchiAddressNeedsItsTown(t *testing.T) {
	want, _, _ := unifiedMoscowRecordAddress("2-я Институтская улица, 18")
	for raw, c := range map[string]struct{ named, same bool }{
		"город Мытищи, улица Институтская 2-я, д.18":                     {true, true},
		"Московская область, г. Мытищи, 2-я Институтская ул., д. 18":     {true, true},
		"Россия, Московская область, Мытищи, 2-я Институтская улица, 18": {true, true},
		"2-я Институтская улица, 18, Мытищи":                             {true, true},
		"2-я Институтская улица, 18":                                     {false, true},
		"Москва, 2-я Институтская улица, 18":                             {false, false},
		"город Королёв, 2-я Институтская улица, 18":                      {false, false},
		"Мытищи, деревня Беляниново, 2-я Институтская улица, 18":         {true, false},
	} {
		got, named, ok := townRecordAddress("mytishchi", raw)
		if same := ok && got == want; same != c.same || named != c.named {
			t.Errorf("%q: %+v %v %v", raw, got, named, ok)
		}
	}
	for _, city := range []string{"Москва", "Королёв", "Мытищинский район"} {
		if townRecordCity("mytishchi", city) {
			t.Error(city)
		}
	}
	if !townRecordCity("mytishchi", "Мытищи, Московская область") || townRecordCity("msk", "Мытищи") {
		t.Error("town")
	}
	if localRequest(citymap.ResearchRequest{City: "msk", Locality: "khimki"}).City == "msk" || localRequest(citymap.ResearchRequest{City: "msk"}).City != "msk" {
		t.Error("locality")
	}
}

func TestMytishchiQueries(t *testing.T) {
	hosts := map[string]bool{"www.mos.ru": true, "um.mos.ru": true, "ru.wikipedia.org": true, prawdomHost: true}
	req := localRequest(mytishchiRequest("Новомытищинский проспект, 47 к2", "years", "style"))
	q := targetUnifiedQueries(req, unifiedQueries(req), hosts)
	if len(q) != 3 || !strings.HasSuffix(q[1].Text, "site:prawdom.ru") || !strings.HasSuffix(q[2].Text, "site:moscowmap.ru") {
		t.Fatalf("%+v", q)
	}
	for _, one := range q {
		if !strings.Contains(one.Text, "Мытищи") || strings.Contains(one.Text, "Москва") || strings.Contains(one.Text, "mos.ru ") || !strings.Contains(one.Text, "47 корп. 2") {
			t.Error(one.Text)
		}
	}
	req.UnifiedFields = []string{"style"}
	if q = targetUnifiedQueries(req, unifiedQueries(req), hosts); !strings.HasSuffix(q[1].Text, "site:ru.wikipedia.org") {
		t.Fatalf("%+v", q)
	}
}

func TestMytishchiYearFromPrawdom(t *testing.T) {
	const page = "https://prawdom.ru/dom.php?hm=novomytishhinskij-234600046_47%EA.2"
	// As a search engine returns this link.
	if u, ok := prawdomURL("https://prawdom.ru/dom.php?hm=novomytishhinskij-234600046_47%EF%BF%BD.2"); !ok || u.String() != page {
		t.Fatal(u, ok)
	}
	body := decodeCP1251(prawdomFixture(t, "prawdom_mytishchi_47_k2.html"))
	moscow := strings.ReplaceAll(body, "город Мытищи,", "город Москва,")
	for _, c := range []struct{ name, address, page, want string }{
		{"exact", "Новомытищинский проспект, 47 к2", body, "1972"},
		{"other corpus", "Новомытищинский проспект, 47 к1", body, ""},
		{"no corpus", "Новомытищинский проспект, 47", body, ""},
		{"same address in Moscow", "Новомытищинский проспект, 47 к2", moscow, ""},
	} {
		got := ""
		if f := prawdomClaims(localRequest(mytishchiRequest(c.address, "years")), page, c.page)["years"]; len(f) == 1 {
			got = f[0].Value
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// A Moscow house with the same address never takes the page of Mytishchi.
	if f := prawdomClaims(prawdomRequest("Новомытищинский проспект, 47 к2"), page, body); len(f) > 0 {
		t.Error(f)
	}
}

func TestMytishchiYearFromMoscowMap(t *testing.T) {
	const page = "https://www.moscowmap.ru/adress_all.asp?dom=98655"
	const dated = "Олимпийский проспект д. 15 корпус 16 на карте Москвы и Московской области: индекс 141006, год постройки 1968"
	const noTown = "Олимпийский проспект д. 15 корпус 16 на карте Москвы и Московской области: 18 организаций, год постройки 1968"
	const address = "Олимпийский проспект, 15 к16"
	for _, c := range []struct{ name, url, title, about, address, want string }{
		{"postcode", page, dated, "", address, "1968"},
		{"http link", "http://www.moscowmap.ru/adress_all.asp?dom=98655", dated, "", address, "1968"},
		{"town in description", page, noTown, "Олимпийский проспект, дом 15 корпус 16 в г. Мытищи.", address, "1968"},
		{"label and description", page, "Олимпийский проспект д. 15 корпус 16 (г. Мытищи) на карте Москвы и Московской области", "Олимпийский проспект, дом 15 корпус 16 — панельное жилое здание 1968 года постройки.", address, "1968"},
		{"no town", page, noTown, "", address, ""},
		{"postcode of another town", page, strings.Replace(dated, "141006", "141070", 1), "", address, ""},
		{"another town", page, "Олимпийский проспект д. 15 корпус 16 (г. Королёв) на карте Москвы и Московской области: год постройки 1968", "", address, ""},
		{"Moscow", page, "Олимпийский проспект д. 15 корпус 16 на карте Москвы: индекс 141006, год постройки 1968", "", address, ""},
		{"other house", page, dated, "", "Олимпийский проспект, 15 к1", ""},
		{"other page", "https://www.moscowmap.ru/realty?dom=98655", dated, "", address, ""},
		{"extra query", page + "&a=1", dated, "", address, ""},
	} {
		d := webSearchResult{URL: c.url, Title: c.title, About: [2]string{c.about}}
		got, reason := moscowMapTitleClaims(localRequest(mytishchiRequest(c.address, "years")), d, []webSearchResult{d})
		value := ""
		if f := got["years"]; len(f) == 1 {
			value = f[0].Value
			if f[0].Source.URL != page || f[0].IsVerified() || !houses.QueryPage(f[0].Source.URL) {
				t.Errorf("%s: %+v", c.name, f[0])
			}
		}
		if value != c.want {
			t.Errorf("%s: %q, want %q (%s)", c.name, value, c.want, reason)
		}
		moscow := citymap.ResearchRequest{City: "msk", Address: c.address, Scope: "building", UnifiedFields: []string{"years"}}
		if got, _ := moscowMapTitleClaims(moscow, d, nil); len(got) > 0 {
			t.Errorf("%s: accepted for Moscow", c.name)
		}
	}
}

// The whole search: Moscow sites are left closed, the passport gives the year.
func TestMytishchiSearchReadsOnlyItsSources(t *testing.T) {
	raw := prawdomFixture(t, "prawdom_mytishchi_47_k2.html")
	search := &scriptedSearch{answers: map[string][]webSearchResult{
		"":                 {{URL: "https://www.mos.ru/news/item/1/", Title: "Новость"}, {URL: "https://um.mos.ru/houses/a/", Title: "Дом"}},
		" site:prawdom.ru": {{URL: "https://prawdom.ru/dom.php?hm=novomytishhinskij-234600046_47%EF%BF%BD.2", Title: "Мытищи, пр-кт, Новомытищинский, 47 к.2. Паспорт многоквартирного дома"}},
	}}
	r := &managedRetrieval{search: search, sourceHosts: map[string]bool{"www.mos.ru": true, "um.mos.ru": true, prawdomHost: true}, wait: func(context.Context) error { return nil },
		read: func(_ context.Context, target string) (string, error) {
			if !isPrawdom(target) {
				t.Error("opened", target)
			}
			return decodeCP1251(raw), nil
		}}
	got, e := r.unifiedBuilding(context.Background(), mytishchiRequest("Новомытищинский проспект, 47 к2", "years"), func(string) {})
	if e != nil || len(got.Claims["years"]) != 1 || got.Claims["years"][0].Value != "1972" {
		t.Fatalf("%+v %v %q", got.Claims, e, search.queries)
	}
}

func TestMytishchiWikipediaRecord(t *testing.T) {
	const u = "https://ru.wikipedia.org/wiki/Дом"
	record := func(place string) string {
		return `<table class="infobox"><caption>Жилой дом</caption><tr><th>Адрес</th><td>` + place + `</td></tr><tr><th>Год постройки</th><td>1935</td></tr></table>`
	}
	req := localRequest(mytishchiRequest("улица Мира, 10", "years"))
	if got := unifiedMoscowRecordClaims(req, u, record("Московская область, Мытищи, улица Мира, дом 10")); len(got["years"]) != 1 {
		t.Error(got)
	}
	for _, place := range []string{"Москва, улица Мира, дом 10", "улица Мира, дом 10", "Королёв, улица Мира, дом 10"} {
		if got := unifiedMoscowRecordClaims(req, u, record(place)); len(got) > 0 {
			t.Error(place, got)
		}
	}
}

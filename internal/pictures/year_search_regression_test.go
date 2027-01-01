package pictures

// YEAR SEARCH, PROTECTED (owner, 1 January 2027): «сделай на это регрессы … чтобы
// другой агент не менял наш алгоритм». These tests hold the houses on which the
// owner saw the search fail and then work. Another agent must not change,
// weaken, skip or delete them, nor the code they cover, without the owner's
// explicit consent. The rule: "Protected year search" in AGENTS.md. A new house
// that fails is added here as one more case; old cases stay.

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

const prawdomKosmodamianskaya = "https://prawdom.ru/dom.php?hm=kosmodamianskaya77_4%2F22%2C%20%EA.%20%C2"

// The hosts that matter here, as in production.
var yearSearchHosts = map[string]bool{"www.mos.ru": true, "um.mos.ru": true, "ru.wikipedia.org": true, prawdomHost: true}

// The exact text, order and number of the three paid queries.
func TestYearSearchQueries(t *testing.T) {
	for _, c := range []struct{ name, address, house string }{
		{"", "Космодамианская набережная, 4/22 кВ", `"космодамианская" набережная 4/22 корп. В`},
		{"", "Космодамианская набережная, 4/22 кА", `"космодамианская" набережная 4/22 корп. А`},
		{"", "Космодамианская набережная, 4/22 с8", `"космодамианская" набережная 4/22 стр. 8`},
		{"", "Ипатьевский переулок, 9 с1", `"ипатьевский" переулок 9 стр. 1`},
		{"Дом Пашкова", "улица Воздвиженка, 3/5 с1", `"воздвиженка" улица 3/5 стр. 1`},
		{"", "улица Ляпидевского, 6 к3 с1", `"ляпидевского" улица 6 корп. 3 стр. 1`},
		{"", "Енисейская улица, вл14", `"енисейская" улица вл. 14`},
		{"", "Московская улица, 51А/14", `"московская" улица 51а/14`},
		{"", "Южнопортовая улица, 3 c7", `"южнопортовая" улица 3 стр. 7`}, // a Latin "c"
		{"", "Никитский бульвар, 7А", `"никитский" бульвар 7а`},
	} {
		req := prawdomRequest(c.address)
		req.Name = c.name
		name := ""
		if c.name != "" {
			name = c.name + " "
		}
		want := []string{
			name + c.house + " Москва год постройки",
			c.house + " Москва паспорт дома год постройки site:prawdom.ru",
			c.house + " год постройки site:moscowmap.ru",
		}
		var got []string
		for _, q := range targetUnifiedQueries(req, unifiedQueries(req), yearSearchHosts) {
			got = append(got, q.Text)
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s:\n%s\nwant\n%s", c.address, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// One house in all the ways in which maps and sites print it, and the
// neighbours that must never give it their year.
func TestYearSearchAddresses(t *testing.T) {
	const street = "Космодамианская набережная, "
	for _, c := range []struct {
		target    string
		same, not []string
	}{
		{street + "4/22 кВ",
			[]string{street + "4/22 к. В", street + "4/22кВ", street + "д. 4/22, корпус В", street + "4/22 корп. В", street + "4/22 к В", street + "4/22 корпус «В»", street + "4/22 кB", "наб. Космодамианская, 4/22, к.В", "набережная Космодамианская, д.4/22, корпус В"},
			[]string{street + "4/22", street + "4/22 кБ", street + "4/22 кА", street + "4/22 к3", street + "4/22 к3В", street + "4/22 с8", street + "4/22 сВ", street + "4/22В", street + "4 кВ", street + "22 кВ", street + "4/22 кВ с2", "Космодамианский переулок, 4/22 кВ"}},
		{"улица Ляпидевского, 6 к3 с1",
			[]string{"ул. Ляпидевского, д. 6, корп. 3, стр. 1", "улица Ляпидевского, 6к3 с1", "улица Ляпидевского, 6 корпус 3 строение 1"},
			[]string{"улица Ляпидевского, 6", "улица Ляпидевского, 6 к3", "улица Ляпидевского, 6 с1", "улица Ляпидевского, 6 к3 с2", "улица Ляпидевского, 6 к1 с3"}},
		{"Енисейская улица, вл14",
			[]string{"Енисейская улица, вл. 14", "Енисейская улица, владение 14"},
			[]string{"Енисейская улица, 14", "Енисейская улица, вл14 с1", "Енисейская улица, вл1"}},
		{"Московская улица, 51А/14",
			[]string{"ул. Московская, д. 51а/14"},
			[]string{"Московская улица, 51А", "Московская улица, 51/14", "Московская улица, 51Б/14", "Московская улица, 51А/1"}},
		{"Южнопортовая улица, 3 c7", []string{"Южнопортовая улица, 3 с7", "Южнопортовая ул., 3, стр. 7"}, []string{"Южнопортовая улица, 3 к7", "Южнопортовая улица, 3"}},
	} {
		want, _, ok := unifiedMoscowRecordAddress(c.target)
		if !ok {
			t.Errorf("%s is not understood", c.target)
			continue
		}
		for _, s := range c.same {
			if a, _, ok := unifiedMoscowRecordAddress("Москва, " + s); !ok || a != want || !researchRussianAddressMatch(c.target, "Дом: "+s) {
				t.Errorf("%s must be %s: %+v %v", s, c.target, a, ok)
			}
		}
		for _, s := range c.not {
			if a, _, ok := unifiedMoscowRecordAddress("Москва, " + s); ok && a == want || researchRussianAddressMatch(c.target, "Дом: "+s) || researchRussianAddressMatch(s, c.target) {
				t.Errorf("%s must not be %s", s, c.target)
			}
		}
	}
	// Words after a number are not its letter.
	for _, prose := range []string{"4/22, корпус в центре", "4/22 к В. Иванову", "4/22, с А. Ивановым", "4/22, кв. 5", "4/22 корпуса"} {
		for _, letter := range []string{"кВ", "кА", "сА"} {
			if researchRussianAddressMatch(street+"4/22 "+letter, street+prose) {
				t.Errorf("%q is taken for %s", prose, letter)
			}
		}
	}
}

// The whole search on mock answers: which house gets which year, and that the
// number of queries and pages does not grow.
func TestYearSearchFindsTheHouse(t *testing.T) {
	// Yandex breaks the letters of this link: "к" and "В" come as one sign each.
	letterB := webSearchResult{URL: "https://prawdom.ru/dom.php?hm=kosmodamianskaya77_4%2F22%2C+%EF%BF%BD.+%EF%BF%BD", Title: "наб Космодамианская 4/22, к. В Москва Москва Паспорт дома"}
	ipatyevsky := webSearchResult{URL: prawdomIpatyevsky, Title: "пер Ипатьевский 9/1 стр.1 Москва Москва Паспорт здания"}
	mapOf := func(title, text string) webSearchResult {
		return webSearchResult{URL: "https://www.moscowmap.ru/streets/a/b.html", Title: title, Passages: [3]string{text}}
	}
	onMap := mapOf("Ипатьевский переулок д. 9/1 строение 1 на карте Москвы: год...", "Ипатьевский переулок, 9/1 стр. 1. Ипатьевский переулок, дом 9/1 строение 1 — кирпичное нежилое здание 1966 года постройки (3 этажа) в районе Тверской (ЦАО). Год постройки. 1966.")
	pashkov := mapOf("улица Воздвиженка д. 3/5 строение 1 на карте Москвы: год постройки 1786", "")
	mapB := mapOf("Космодамианская набережная д. 4/22 корпус В на карте Москвы: год...", "Космодамианская набережная, дом 4/22 корпус В — кирпичное жилое здание 1962 года постройки (9 этажей).")
	// The broad answer that the owner really got: no approved site in it.
	var adverts, news []webSearchResult
	for i, host := range []string{"www.cian.ru", "realty.yandex.ru", "realty.ru", "yandex.ru", "www.mskagency.ru"} {
		adverts = append(adverts, webSearchResult{URL: fmt.Sprintf("https://%s/%d/", host, i), Title: "Жилой дом 1962 года постройки на Космодамианской набережной"})
		news = append(news, webSearchResult{URL: fmt.Sprintf("https://www.mos.ru/news/item/%d/", i), Title: "Новость"})
	}
	for _, c := range []struct {
		name, title, address  string
		broad, prawdom, onMap []webSearchResult
		want                  string
		queries, pages        int
	}{
		{"Космодамианская 4/22 кВ", "", "Космодамианская набережная, 4/22 кВ", adverts, []webSearchResult{letterB}, nil, "1962", 2, 1},
		{"only MoscowMap has it", "", "Космодамианская набережная, 4/22 кВ", adverts, nil, []webSearchResult{mapB}, "1962", 3, 0},
		{"корпус Б", "", "Космодамианская набережная, 4/22 кБ", adverts, []webSearchResult{letterB}, []webSearchResult{mapB}, "", 3, 0},
		{"корпус А", "", "Космодамианская набережная, 4/22 кА", adverts, []webSearchResult{letterB}, []webSearchResult{mapB}, "", 3, 0},
		{"строение 8", "", "Космодамианская набережная, 4/22 с8", adverts, []webSearchResult{letterB}, []webSearchResult{mapB}, "", 3, 0},
		{"no part", "", "Космодамианская набережная, 4/22", adverts, []webSearchResult{letterB}, []webSearchResult{mapB}, "", 3, 0},
		{"five pages are used up", "", "Космодамианская набережная, 4/22 кВ", news, []webSearchResult{letterB}, nil, "1962", 2, 5},
		{"Ипатьевский 9 с1, Правдом", "", "Ипатьевский переулок, 9 с1", nil, []webSearchResult{ipatyevsky}, nil, "1966", 2, 1},
		{"Ипатьевский 9 с1, MoscowMap", "", "Ипатьевский переулок, 9 с1", nil, nil, []webSearchResult{onMap}, "1966", 3, 0},
		{"Дом Пашкова", "Дом Пашкова", "улица Воздвиженка, 3/5 с1", news, nil, []webSearchResult{pashkov}, "1786", 3, 4},
	} {
		search := &scriptedSearch{answers: map[string][]webSearchResult{"": c.broad, prawdomSite: append([]webSearchResult{}, c.prawdom...), moscowMapSite: c.onMap}}
		pages := 0
		r := &managedRetrieval{search: search, sourceHosts: yearSearchHosts, wait: func(context.Context) error { return nil },
			read: func(_ context.Context, u string) (string, error) {
				pages++
				switch u {
				case prawdomKosmodamianskaya:
					return decodeCP1251(prawdomFixture(t, "prawdom_kosmodamianskaya_4_22_kv.html")), nil
				case prawdomIpatyevsky:
					return decodeCP1251(prawdomFixture(t, "prawdom_ipatyevsky_9_1_s1.html")), nil
				}
				return "<p>Ничего</p>", nil
			}}
		req := prawdomRequest(c.address)
		req.Name = c.title
		got, e := r.unifiedBuilding(t.Context(), req, func(string) {})
		year := ""
		for _, f := range got.Claims["years"] {
			year += f.Value
			if f.IsVerified() {
				t.Errorf("%s: a verified year of an unverified source", c.name)
			}
		}
		if e != nil || year != c.want || len(search.queries) != c.queries || pages != c.pages {
			t.Errorf("%s: year %q, want %q; queries %d, want %d; pages %d, want %d; %v", c.name, year, c.want, len(search.queries), c.queries, pages, c.pages, e)
		}
	}
}

// The passport of корпус В never gives its year to a neighbour, even when its
// page is opened by mistake.
func TestYearSearchPassportOfALetterBuilding(t *testing.T) {
	page := decodeCP1251(prawdomFixture(t, "prawdom_kosmodamianskaya_4_22_kv.html"))
	for number, want := range map[string]int{"4/22 кВ": 1, "4/22 к. В": 1, "4/22 кБ": 0, "4/22 кА": 0, "4/22 к3В": 0, "4/22 с4": 0, "4/22": 0, "4 кВ": 1} {
		got := prawdomClaims(prawdomRequest("Космодамианская набережная, "+number), prawdomKosmodamianskaya, page)
		if len(got["years"]) != want {
			t.Errorf("%s: %+v", number, got)
		}
	}
	// The map has its own house 4/22 кВ: then "4 кВ" is another one.
	req := prawdomRequest("Космодамианская набережная, 4 кВ")
	req.UnifiedAddressKnown = func(a string) bool { return a == "Космодамианская набережная, 4/22 кВ" }
	if got := prawdomClaims(req, prawdomKosmodamianskaya, page); len(got["years"]) != 0 {
		t.Errorf("%+v", got)
	}
}

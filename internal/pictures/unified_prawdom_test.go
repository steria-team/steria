package pictures

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

const prawdomIpatyevsky = "https://prawdom.ru/dom.php?hm=772750_9%2F1%20%F1%F2%F0.1"

func prawdomFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, e := os.ReadFile("testdata/" + name)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func prawdomRequest(address string) citymap.ResearchRequest {
	return citymap.ResearchRequest{City: "msk", Address: address, Scope: "building", UnifiedFields: []string{"years"}, UnifiedAddressKnown: func(string) bool { return false }}
}

func TestPrawdomURL(t *testing.T) {
	for raw, want := range map[string]string{
		prawdomIpatyevsky: prawdomIpatyevsky,
		"https://prawdom.ru/dom.php?hm=772750_9/1 стр.1":                           prawdomIpatyevsky,
		"https://prawdom.ru/dom.php?hm=772750_9%2F1+%EF%BF%BD%EF%BF%BD%EF%BF%BD.1": prawdomIpatyevsky,
		"https://prawdom.ru:443/dom.php?hm=772750_9/1 \uFFFD\uFFFD\uFFFD.1":        prawdomIpatyevsky,
		"https://prawdom.ru/dom.php?hm=arxitektoravlasova77_37,+%EF%BF%BD.+2":      "https://prawdom.ru/dom.php?hm=arxitektoravlasova77_37%2C%20%EA.%202",
		"https://prawdom.ru/dom.php?hm=772835_2":                                   "https://prawdom.ru/dom.php?hm=772835_2",
		"https://prawdom.ru/dom.php?hm=772835_2&r=1":                               "",
		"https://prawdom.ru/dom.php?hm=772835_2#a":                                 "",
		"https://prawdom.ru/dom777.php?hm=772835_2":                                "",
		"https://prawdom.ru/bld_pupl.php?hm=772835_2":                              "",
		"http://prawdom.ru/dom.php?hm=772835_2":                                    "",
		"https://prawdom.ru.example.org/dom.php?hm=772835_2":                       "",
		"https://user@prawdom.ru/dom.php?hm=772835_2":                              "",
		"https://prawdom.ru/dom.php?hm=sh_288%EF%BF%BD":                            "",
	} {
		u, ok := prawdomURL(raw)
		if ok != (want != "") || ok && u.String() != want {
			t.Errorf("%q: %v %v, want %q", raw, u, ok, want)
		}
	}
}

func TestPrawdomYearOfTheExactHouse(t *testing.T) {
	page := decodeCP1251(prawdomFixture(t, "prawdom_ipatyevsky_9_1_s1.html"))
	edit := func(old, new string) string {
		if !strings.Contains(page, old) {
			t.Fatalf("no %q", old)
		}
		return strings.ReplaceAll(page, old, new)
	}
	for _, c := range []struct{ name, address, page, want string }{
		{"corner", "Ипатьевский переулок, 9 с1", page, "1966"},
		{"same number", "Ипатьевский переулок, 9/1 с1", page, "1966"},
		{"plain house", "Ипатьевский переулок, 9", page, ""},
		{"other structure", "Ипатьевский переулок, 9 с2", page, ""},
		{"other street", "Никольский переулок, 9/1 с1", page, ""},
		{"the site has the exact house", "Ипатьевский переулок, 9 с1", edit(">3 стр.1</a>", ">9 стр.1</a>"), ""},
		{"other city", "Ипатьевский переулок, 9 с1", edit("город Москва, переулок", "город Тула, переулок"), ""},
		{"years disagree", "Ипатьевский переулок, 9 с1", edit("Год постройки : 1966", "Год постройки : 1976"), ""},
		{"placeholder", "Ипатьевский переулок, 9 с1", edit("1966", "1917"), ""},
		{"no year", "Ипатьевский переулок, 9 с1", edit("постройки - 1966 ,", "постройки - ,"), ""},
		{"no permission", "Ипатьевский переулок, 9 с1", edit("без ограничений", "с согласия автора"), ""},
		{"closed for robots", "Ипатьевский переулок, 9 с1", `<meta name="robots" content="noindex">` + page, ""},
	} {
		got := prawdomClaims(prawdomRequest(c.address), prawdomIpatyevsky, c.page)
		value := ""
		if len(got["years"]) == 1 {
			f := got["years"][0]
			value = f.Value
			if f.IsVerified() || f.Source.URL != prawdomIpatyevsky || !strings.Contains(f.Source.Title, "непроверенный источник") {
				t.Errorf("%s: %+v", c.name, f)
			}
		}
		if value != c.want {
			t.Errorf("%s: %q, want %q", c.name, value, c.want)
		}
	}
	if prawdomSearchTitle("пер Ипатьевский 9/1 стр.1 Москва Москва Паспорт здания") != "пер Ипатьевский 9/1 стр.1" {
		t.Error("title")
	}
	for title, conflict := range map[string]bool{
		"пер Ипатьевский 9/1 стр.1 Москва Москва Паспорт здания": false, "пер Ипатьевский 9 Москва Москва Паспорт здания": true,
		"ул Архитектора Власова 37, к. 2 Москва Москва Паспорт дома": true, "Паспорт здания...": false,
	} {
		if prawdomTitleConflict(prawdomRequest("Ипатьевский переулок, 9 с1"), title) != conflict {
			t.Errorf("%q", title)
		}
	}
}

func TestPrawdomIsReadByItsOwnRules(t *testing.T) {
	r := &managedRetrieval{unifiedPolicy: true, sourceHosts: map[string]bool{"prawdom.ru": true}}
	client := retrievalHTTP(t,
		retrievalHTTPStep{method: "GET", url: "https://prawdom.ru/robots.txt", status: 200, mime: "text/plain; charset=WINDOWS-1251", body: bytes.NewReader(prawdomFixture(t, "prawdom_robots.txt"))},
		retrievalHTTPStep{method: "GET", url: prawdomIpatyevsky, status: 200, mime: "text/html; charset=windows-1251", body: bytes.NewReader(prawdomFixture(t, "prawdom_ipatyevsky_9_1_s1.html"))})
	page, e := r.readAuthorized(t.Context(), prawdomIpatyevsky, client)
	if e != nil || !strings.Contains(page, "переулок Ипатьевский, д.9/1 стр.1") {
		t.Fatal(e)
	}
	denied := retrievalHTTP(t, retrievalHTTPStep{method: "GET", url: "https://prawdom.ru/robots.txt", status: 200, mime: "text/plain", body: strings.NewReader("User-agent: *\nDisallow: *dom.php*\n")})
	if _, e := r.readAuthorized(t.Context(), prawdomIpatyevsky, denied); sourceReadReason(e) != "robots_disallow" {
		t.Fatal(e)
	}
}

// The results of the owner's paid run of 1 January 2027, 15:13 Bangkok.
func TestIpatyevskyRealAnswer(t *testing.T) {
	const site = "https://www.moscowmap.ru/streets/ipatyevsky-pereulok/"
	text := [3]string{"Ипатьевский переулок, 9/1 стр. 1. Ипатьевский переулок, дом 9/1 строение 1 — кирпичное нежилое здание 1966 года постройки (3 этажа) в районе Тверской (ЦАО). До метро «Китай-город» — 210 метров. В 2026 году горячую воду отключали с 13 по 23 мая. Карта дома и объекты рядом. Год постройки. 1966. Ближайшее метро. Китай-город · 210 м."}
	short := [3]string{strings.TrimSuffix(text[0], " Китай-город · 210 м.")}
	house := webSearchResult{URL: site + "dom-9-1-str-1.html", Title: "Ипатьевский переулок д. 9/1 строение 1 на карте Москвы: год...", Passages: text}
	again := house
	again.Passages = short
	nine := webSearchResult{URL: site + "dom-9.html", Title: "Ипатьевский переулок д. 9 на карте Москвы: индекс 103132, год...", Passages: [3]string{"Ипатьевский переулок, 9. Ипатьевский переулок, дом 9 — панельное нежилое здание 1976 года постройки (7 этажей) в районе Тверской (ЦАО). Почтовый индекс 103132."}}
	seven := webSearchResult{URL: site + "dom-7.html", Title: "Ипатьевский переулок д. 7 на карте Москвы: индекс 109012, год...", Passages: [3]string{"Ипатьевский переулок, дом 7 — кирпичное нежилое здание 1917 года постройки (5 этажей) в районе Тверской (ЦАО). Карта дома и объекты рядом. Почтовый индекс. 109012. Год постройки. 1917. Ближайшее метро."}}
	street := webSearchResult{URL: "https://www.moscowmap.ru/streets/ipatyevsky-pereulok.html", Title: "Ипатьевский переулок на карте", Passages: [3]string{"Ипатьевский переулок на карте Москвы. Подробная схема проезда, список организаций, индексы и как проехать в переулке Ипатьевский."}}
	three := webSearchResult{URL: site + "dom-3-str-1.html", Title: "Ипатьевский переулок д. 3 строение 1 на карте Москвы", Passages: [3]string{"Ипатьевский переулок, 3 стр. 1. Дом на карте Информация о доме Как добраться Инфраструктура Комментарии. Информация об адресе Ипатьевский пер., дом 3 строение 1: расположение на карте, район, округ."}}
	prawdom := webSearchResult{URL: "https://prawdom.ru/dom.php?hm=772750_9/1 \uFFFD\uFFFD\uFFFD.1", Title: "пер Ипатьевский 9/1 стр.1 Москва Москва Паспорт здания"}
	third := []webSearchResult{again, nine, street, seven, three}
	for _, c := range []struct {
		name, address, want string
		first, last         []webSearchResult
		opened              int
	}{
		{"MoscowMap, first query", "Ипатьевский переулок, 9 с1", "1966", []webSearchResult{house}, third, 0},
		{"MoscowMap, third query", "Ипатьевский переулок, 9 с1", "1966", nil, third, 0},
		{"only prawdom.ru", "Ипатьевский переулок, 9 с1", "1966", []webSearchResult{prawdom}, []webSearchResult{nine, seven, three, street}, 1},
		{"both", "Ипатьевский переулок, 9 с1", "1966 1966", []webSearchResult{house, prawdom}, third, 1},
		{"only the neighbours", "Ипатьевский переулок, 9 с1", "", nil, []webSearchResult{nine, seven, three, street}, 0},
		{"house 9", "Ипатьевский переулок, 9", "1976", nil, third, 0},
		{"house 7 has a placeholder", "Ипатьевский переулок, 7", "", nil, third, 0},
	} {
		opened := 0
		r := &managedRetrieval{search: &scriptedSearch{answers: map[string][]webSearchResult{"": c.first, moscowMapSite: c.last}},
			sourceHosts: map[string]bool{"www.mos.ru": true, "um.mos.ru": true, "prawdom.ru": true}, wait: func(context.Context) error { return nil },
			read: func(_ context.Context, u string) (string, error) {
				opened++
				if u != prawdomIpatyevsky {
					t.Errorf("%s: opened %s", c.name, u)
				}
				return decodeCP1251(prawdomFixture(t, "prawdom_ipatyevsky_9_1_s1.html")), nil
			}}
		got, e := r.unifiedBuilding(context.Background(), prawdomRequest(c.address), func(string) {})
		var values []string
		for _, f := range got.Claims["years"] {
			values = append(values, f.Value)
		}
		if e != nil || strings.Join(values, " ") != c.want || opened != c.opened {
			t.Errorf("%s: %q, want %q, opened %d (%v)", c.name, values, c.want, opened, e)
		}
	}
}

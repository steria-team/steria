package pictures

import (
	"context"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func TestUnifiedMoscowStructuredRecordExactBuilding(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Address: "Тверская улица, 10 к1", Scope: "building", UnifiedFields: []string{"years", "architect", "style", "purpose", "original_purpose"}}
	u := "https://ru.wikipedia.org/wiki/Exact_building"
	row := func(k, v string) string { return "<tr><th>" + k + "</th><td>" + v + "</td></tr>" }
	body := row("Город", "Москва") + row("Местоположение", "ул. Тверская, д. 10, корпус 1") + row("Период строительства", "1909—1918 годы") + row("Архитектор", "И. И. Иванов") + row("Архитектурный стиль", "модерн") + row("Текущее назначение здания", "музей") + row("Первоначальное назначение", "жилой дом")
	table := func(title, content string) string {
		return `<table class="infobox vcard"><caption>` + title + "</caption>" + content + "</table>"
	}
	page := table("Жилой дом", body)
	got := unifiedMoscowRecordClaims(req, u, page)
	if len(got) != 5 || got["years"][0].Value != "1909–1918" || got["architect"][0].Value != "И. И. Иванов" || got["style"][0].Value != "модерн" || got["architect"][0].Confidence != "ai_found" {
		t.Fatal(got)
	}
	cases := map[string]string{
		"wrong corpus":            strings.Replace(page, "корпус 1", "корпус 2", 1),
		"construction not corpus": strings.Replace(page, "корпус 1", "строение 1", 1),
		"adjacent":                strings.Replace(page, "д. 10,", "д. 100,", 1),
		"multiple address":        strings.Replace(page, "корпус 1", "корпус 1 и 2", 1),
		"wrong city":              strings.Replace(page, "Москва", "Тверь", 1),
		"no city":                 strings.Replace(page, row("Город", "Москва"), "", 1),
		"complex":                 table("Жилой комплекс", body),
		"organization":            table("Музей организации", body),
		"two exact records":       page + page,
		"nested table":            strings.Replace(page, "И. И. Иванов", "<table><tr><td>И. И. Иванов</td></tr></table>", 1),
		"hidden record":           strings.Replace(page, `class="infobox vcard"`, `class="infobox vcard" hidden`, 1),
		"inert script":            "<script>" + page + "</script>",
		"paywall":                 `<meta name="robots" content="noai">` + page,
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			if c := unifiedMoscowRecordClaims(req, u, p); len(c) != 0 {
				t.Fatal(c)
			}
		})
	}
	if c := unifiedMoscowRecordClaims(req, "https://other.example/record", page); len(c) != 0 {
		t.Fatal("unreviewed schema", c)
	}
	changed := strings.Replace(page, "1909—1918 годы", "около 1910 года", 1)
	got = unifiedMoscowRecordClaims(req, u, changed)
	if len(got["years"]) != 1 || got["years"][0].Value != "около 1910 года" || got["years"][0].Precision != "source_qualified_period" {
		t.Fatal(got)
	}
	changed = strings.Replace(page, "1909—1918 годы", "открыт 1910", 1)
	if c := unifiedMoscowRecordClaims(req, u, changed); len(c["years"]) != 0 {
		t.Fatal("opening became construction", c)
	}
	official := `<table>` + row("Наименование здания", "Жилой дом") + row("Адрес здания", "Москва, ул. Тверская, 10 к1") + row("Год постройки", "1911") + "</table>"
	if c := unifiedMoscowRecordClaims(req, "https://www.mos.ru/news/item/123", official); len(c["years"]) != 1 || c["years"][0].Source.Title != "Правительство Москвы" {
		t.Fatal(c)
	}
}

func TestUnifiedMoscowStructuredRecordsAvoidExtraExtraction(t *testing.T) {
	u := "https://ru.wikipedia.org/wiki/Exact_building"
	req := citymap.ResearchRequest{City: "msk", Address: "Тверская улица, 10 к1", Scope: "building", UnifiedFields: []string{"years", "style"}}
	page := `<table class="infobox"><caption>Жилой дом</caption><tr><th>Адрес</th><td>Москва, ул. Тверская, 10 к1</td></tr><tr><th>Год постройки</th><td>1910</td></tr><tr><th>Архитектурный стиль</th><td>модерн</td></tr></table>`
	fake := &unifiedFixtureSearch{docs: []webSearchResult{{URL: "https://catalog.ru/item?raw_query=private"}, {URL: "https://www.mos.ru/upload/official.pdf#page=2"}, {URL: "https://www.mos.ru/page?query=private"}, {URL: "https://www.mos.ru/private"}, {URL: u}}}
	r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"ru.wikipedia.org": true, "www.mos.ru": true}, wait: func(context.Context) error { return nil }, read: func(_ context.Context, target string) (string, error) {
		if target == "https://www.mos.ru/private" {
			return "", errRetrievalPolicy
		}
		if target != u {
			t.Fatal("unapproved or unsupported read", target)
		}
		return page, nil
	}}
	got, err := r.unifiedBuilding(t.Context(), req, func(string) {})
	if err != nil || len(got.Claims) != 2 || fake.calls != 1 || fake.extract != 0 || got.UnifiedDiagnostics == nil || got.UnifiedDiagnostics.StructuredClaims != 2 || got.UnifiedDiagnostics.ExtractAttempts != 0 || got.UnifiedDiagnostics.PDFCandidates != 1 || len(got.UnifiedDiagnostics.Hosts) != 3 || got.UnifiedDiagnostics.Hosts[0].Host != "catalog.ru" || got.UnifiedDiagnostics.Hosts[0].NotApproved != 1 || got.UnifiedDiagnostics.Hosts[1].PDF != 1 || got.UnifiedDiagnostics.Hosts[1].UnsafeURL != 1 || got.UnifiedDiagnostics.Hosts[1].PolicyDenied != 1 || got.UnifiedDiagnostics.Hosts[2].AcceptedEvidence != 1 {
		t.Fatal(got, err, fake.calls, fake.extract)
	}
}
func TestUnifiedMoscowRobotsMetadataDoesNotOverrideRules(t *testing.T) {
	rules := "Clean-param: tracking /\nUser-agent: *\nHost: https://www.mos.ru\nDisallow: /private/\nAllow: /private/public/\n"
	if !robotsAllows(rules, "/news/123") || robotsAllows(rules, "/private/secret") || !robotsAllows(rules, "/private/public/123") {
		t.Fatal("metadata invalidated or bypassed real path policy")
	}
	if robotsAllows(rules+"Request-rate: 2/m\n", "/news/123") || robotsAllows(rules+"Unknown-rule: something\n", "/news/123") {
		t.Fatal("unsupported policy allowed")
	}
	if !unifiedRobotsContentDenied(rules + "Content-Signal: ai-input=no\n") {
		t.Fatal("AI prohibition")
	}
}

// Normalized offline record shapes from the manually checked DEV ranks 1–4.
// These are NOT fetched PDF pages and do not prove the runtime PDF reader can
// open a government act; they test exactly the desired field/phase semantics.
func TestUnifiedMoscowDevelopmentOracleNormalizedRows(t *testing.T) {
	cases := []struct {
		address, title, rows string
		fields               []string
		want                 map[string]string
	}{
		{"Старый Толмачёвский переулок, 5", "Офисное здание", `<tr><th>Текущее назначение здания</th><td>Офисное здание</td></tr>`, []string{"purpose"}, map[string]string{"purpose": "Офисное здание"}},
		{"Дегтярный переулок, 6 с1", "Доходный дом", `<tr><th>Архитектор здания</th><td>О. Г. Пиотрович</td></tr><tr><th>Первоначальное назначение здания</th><td>Доходный жилой дом</td></tr>`, []string{"architect", "original_purpose"}, map[string]string{"architect": "О. Г. Пиотрович", "original_purpose": "Доходный жилой дом"}},
		{"улица Покровка, 47", "Здание", `<tr><th>Текущее назначение здания</th><td>Деловое и конференционное пространство</td></tr><tr><th>Первоначальное назначение здания</th><td>Кинотеатр «Новороссийск»</td></tr>`, []string{"purpose", "original_purpose"}, map[string]string{"purpose": "Деловое и конференционное пространство", "original_purpose": "Кинотеатр «Новороссийск»"}},
		{"Казанский переулок, 8", "Жилой дом", `<tr><th>Год ввода в эксплуатацию</th><td>1960</td></tr><tr><th>Текущее назначение здания</th><td>Многоквартирный жилой дом</td></tr>`, []string{"purpose", "years"}, map[string]string{"purpose": "Многоквартирный жилой дом"}},
	}
	for _, c := range cases {
		t.Run(c.address, func(t *testing.T) {
			page := "<table><tr><th>Наименование здания</th><td>" + c.title + "</td></tr><tr><th>Адрес здания</th><td>Москва, " + c.address + "</td></tr>" + c.rows + "</table>"
			req := citymap.ResearchRequest{City: "msk", Address: c.address, Scope: "building", UnifiedFields: c.fields}
			got := unifiedMoscowRecordClaims(req, "https://www.mos.ru/news/item/1", page)
			if len(got) != len(c.want) {
				t.Fatal(got)
			}
			for k, v := range c.want {
				if len(got[k]) != 1 || got[k][0].Value != v {
					t.Fatal(k, got[k])
				}
			}
			if !strings.Contains(c.rows, "Год постройки") && len(got["years"]) != 0 {
				t.Fatal("commissioning or missing year became construction", got)
			}
		})
	}
}

func TestUnifiedMoscowRecordUsesTypedResearchAddress(t *testing.T) {
	rows := func(a string) string {
		return `<table><tr><th>Наименование здания</th><td>Жилой дом</td></tr><tr><th>Адрес здания</th><td>` + a + `</td></tr><tr><th>Год постройки</th><td>1910</td></tr></table>`
	}
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Address: "улица Рождественка, 20/8 с1", UnifiedFields: []string{"years"}}
	source := "https://www.mos.ru/news/item/1"
	if c := unifiedMoscowRecordClaims(req, source, rows("Москва г., ул. Рождественка, д. 20 / 8, стр. 1")); len(c["years"]) != 1 {
		t.Fatal(c)
	}
	for _, a := range []string{"Москва, ул. Рождественка, 20/8 с2", "Москва, ул. Рождественка, 20 с1", "Москва, Рождественка переулок, 20/8 с1"} {
		if c := unifiedMoscowRecordClaims(req, source, rows(a)); len(c) > 0 {
			t.Fatal(a, c)
		}
	}
	req.Address = "улица Тверская, 10А"
	if c := unifiedMoscowRecordClaims(req, source, rows("г Москва, ул. Тверская, д. 10 А")); len(c["years"]) != 1 {
		t.Fatal(c)
	}
	if c := unifiedMoscowRecordClaims(req, source, rows("г Москва, ул. Тверская, д. 10")); len(c) > 0 {
		t.Fatal(c)
	}
}

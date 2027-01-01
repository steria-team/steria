package pictures

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestResearchRussianExactAddressVariants(t *testing.T) {
	for _, tc := range []struct {
		target, quote string
		want          bool
	}{
		{"Международная улица, 10 с2", "Москва, Международная улица, дом 10, строение 2.", true},
		{"Международная улица, 10 с2", "Москва, Международная ул., д. 10, стр. 2.", true},
		{"Международная улица, 10 с2", "Москва, ул. Международная, д. 10, стр. 2.", true},
		{"Международная улица, 10 с2", "Москва, Международная, 10 стр. 2.", false}, // omit unknown street type
		{"Международная улица, 10 с2", "Москва, Международная улица, 10, строение 3.", false},
		{"Международная улица, 10 с2", "Москва, Международная улица, 100, строение 2.", false},
		{"Международная улица, 10 с2", "Москва, Международная улица, 10, корпус 2.", false},
		{"Международная улица, 10 с2", "Москва, Международная улица, 10 стр. 2, корп. 1.", false},
		{"Международная улица, 10 с2", "Москва, Международная улица, 10 с2А.", false},
		{"Международная улица, 10 с2", "Москва, Международная улица, 10 стр. 2А.", false},
		{"Никитский бульвар, 7А", "Москва, Никитский бульвар, д. 7А.", true},
		{"Никитский бульвар, 7А", "Москва, Никитский б-р, дом 7а.", true},
		{"Никитский бульвар, 7А", "Москва, Никитский бульвар, дом 7 А.", true},
		{"Никитский бульвар, 7А", "Москва, Никитский бульвар, дом 7.", false},
		{"Никитский бульвар, 7А", "Москва, Никитский бульвар, дом 7А стр.1.", false},
		{"улица Кузнецкий Мост, 17 с2", "Москва, ул. Кузнецкий Мост, д. 17, стр. 2.", true},
		{"улица Кузнецкий Мост, 17 с2", "Москва, Кузнецкий Мост улица, 17 строение 2.", true},
		{"улица Кузнецкий Мост, 17 с2", "Москва, улица Кузнецкий Мост, 17 стр. 3.", false},
		{"Тверская улица, 10", "Москва, Тверская улица 10с2.", false},
		{"Тверская улица, 10", "Москва, Тверская улица 10 / 2.", false},
		{"Тверская улица, 10/2", "Москва, Тверская улица 10 / 2.", true},
		{"Тверская улица, 10", "Москва, Тверская улица 10 А.", false},
		{"Тверская улица, 10", "Москва, Тверская улица, 10. А в соседнем здании выставка.", true}, // subject guard is separate
		{"улица Тверская, 10", "Московская область, улица Тверская, 10.", true},                   // locality validated separately
		{"Невский проспект, 10", "Санкт-Петербург, Невский пр-т, 10.", true},
		{"Тверская улица, 10", "Москва, Тверская улица 10 и Тверская улица 12.", false},
		{"Тверская улица, 10", "Москва, Тверская улица 10 / 2. Тверская улица 10.", false},
		{"Тверская улица, 10", "Москва, Тверская площадь 10.", false},
		{"Тверская улица, 10", "Москва, Тверская площадь 10. Тверская улица 10.", false},
		{"Тверская улица, 10", "Москва, Тверская улица 10 литера А.", false},
		{"Новодевичий проезд, 1 с37", "Москва, Новодевичий пр-д, 1 строение 37.", true},
		{"Новодевичий проезд, 1 с37", "Москва, Новодевичий переулок, 1 строение 37.", false},
		{"Тверская улица, 10 к1", "Москва, Тверская улица 10 к 1.", true},
		{"Тверская улица, 10 к1", "Москва, Тверская улица 10к 1.", true},
		{"Тверская улица, 10 к1 с2", "Москва, Тверская улица 10 к1 с2.", true}, // since 0.41.0
		{"Тверская улица, 10 к1 с2", "Москва, Тверская улица 10 к1 с3.", false},
		{"Тверская улица, 10 к1 с2", "Москва, Тверская улица 10 к1.", false},
		{"Тверская улица, 10", "Москва, Тверская улица 10к 1.", false},
		{"Тверская улица, 10", "Москва, Тверская улица 10 - 2.", false},
		{"Тверская улица, 10-2", "Москва, Тверская улица 10 - 2.", true},
	} {
		if got := researchRussianAddressMatch(tc.target, tc.quote); got != tc.want {
			t.Errorf("target %q, quote %q: got %v want %v", tc.target, tc.quote, got, tc.want)
		}
	}
	req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10", Scope: "building"}
	if _, ok := generalQuoteIdentity(req, "Московская область, улица Тверская, 10."); ok {
		t.Fatal("wrong city admitted")
	}
	req.Address = "проспект Мира, 10"
	if !generalTitleConflict(req, "Москва, проспект Мира, 100") || !generalTitleConflict(req, "Москва, улица Мира, 10") || generalTitleConflict(req, "Москва, пр-т Мира, 10") {
		t.Fatal("short street title conflict")
	}
}

func TestStructuredQuerySameCountTypedSuffixAndAlias(t *testing.T) {
	for _, tc := range []struct{ address, first, second string }{
		{"Международная улица, 10 с2", `"международная" улица 10 стр. 2`, `ул. "международная" дом 10 строение 2`},
		{"Никитский бульвар, 7А", `"никитский" бульвар 7а`, `б-р "никитский" дом 7а`},
		{"улица Кузнецкий Мост, 17 с2", `"кузнецкий мост" улица 17 стр. 2`, `ул. "кузнецкий мост" дом 17 строение 2`},
		{"Тверская улица 10к2", `"тверская" улица 10 корп. 2`, `ул. "тверская" дом 10 корпус 2`},
		{"Тверская улица 10/2", `"тверская" улица 10/2`, `ул. "тверская" дом 10/2`},
	} {
		for _, city := range []string{"msk", "spb"} {
			q := generalRetrievalQueries(citymap.ResearchRequest{City: city, Address: tc.address, Name: "Exact Building", Scope: "building"})
			if len(q) != 2 || !strings.Contains(q[0].Text, tc.first) || !strings.Contains(q[0].Text, `"Exact Building"`) || !strings.Contains(q[1].Text, tc.second) || !strings.Contains(q[1].Text, "история здания") {
				t.Fatal(tc, q)
			}
		}
	}
	// Compact corpus addresses are still useful for an identified unnamed
	// residential structure. No unbounded query or query-only city match.
	q := generalRetrievalQueries(citymap.ResearchRequest{City: "msk", Address: "Тверская улица 10к2", Scope: "building"})
	if len(q) != 2 || !strings.Contains(q[0].Text, "корп. 2") {
		t.Fatal(q)
	}
	q = generalRetrievalQueries(citymap.ResearchRequest{City: "bangkok", Address: "1160 Charoen Krung Road", Scope: "building"})
	if len(q) != 2 {
		t.Fatal(q)
	}
	for _, v := range q {
		if !strings.Contains(v.Text, "1160 Charoen Krung Road") {
			t.Fatal(v)
		}
	}
	req := citymap.ResearchRequest{City: "samui", Name: "วัดคีรีวงการาม", Scope: "site", RetrievalIdentity: &citymap.RetrievalIdentity{Name: "วัดคีรีวงการาม", Scope: "site", Aliases: []string{"Wat Kiri Wongkaram"}}}
	q = generalRetrievalQueries(req)
	if len(q) != 3 || !strings.Contains(q[0].Text, "Wat Kiri Wongkaram") || !strings.Contains(q[1].Text, "วัดคีรีวงการาม") {
		t.Fatal(q)
	}
	req.RetrievalIdentity.Name = "Other temple"
	q = generalRetrievalQueries(req)
	for _, v := range q {
		if strings.Contains(v.Text, "Wat Kiri Wongkaram") {
			t.Fatal("foreign alias leaked", q)
		}
	}
}

func TestGeneralIdentitySubjectBoundaryAndInitials(t *testing.T) {
	for _, tc := range []struct {
		name, quote string
		want        bool
	}{
		{"Музей Н. В. Гоголя", "Музей Н.В. Гоголя, Москва.", true},
		{"Музей Н. В. Гоголя", "Музей Н. В. Гоголя, Москва.", true},
		{"Музей Н. В. Гоголя", "Музей Н.А. Гоголя, Москва.", false},
		{"Музей Н. В. Гоголя", "Дом Н. В. Гоголя, Москва.", false},
		{"Храм Василия Исповедника", "Храм Василия Исповедника у Рогожской заставы, Москва.", true},
		{"Храм Василия Исповедника", "Храм преподобного Василия Исповедника, Москва.", false}, // not a reviewed alias
		{"Crystal Bay Beach Resort", "Crystal Bay Beach Resort is a hotel in Koh Samui.", true},
		{"Crystal Bay Beach Resort", "Crystal Bay Beach Resort Beach Club, Koh Samui.", false},
		{"Crystal Bay Beach Resort", "Crystal Bay Beach Resort Yacht Club, Koh Samui.", false},
		{"Island Hotel", "Island Hotel Annex, Koh Samui.", false},
		{"Island Hotel", "Grand Island Hotel, Koh Samui.", false},
		{"วัดคีรีวงการาม", "วัดคีรีวงการาม ตั้งอยู่บนเกาะสมุย", true},
		{"วัดคีรีวงการาม", "วัดคีรีวงการามเก่า เกาะสมุย", false},
		{"วัดคีรีวงการาม", "วัดคีรีวงการามใหม่ เกาะสมุย", false},
		{"Phensiri เพ็ญศิริ อาหารไทยพื้นบ้าน เกาะสมุย", "Phensiri, Koh Samui.", false},
	} {
		if got := generalNamedSubject(tc.name, tc.quote); got != tc.want {
			t.Errorf("%q %q got %v want %v", tc.name, tc.quote, got, tc.want)
		}
	}
}

func TestGeneralFinalSnippetIdentityAndTemporalRegression(t *testing.T) {
	type row struct {
		city, name, address, scope, title, quote, field, value string
		want                                                   bool
	}
	for _, tc := range []row{
		{"msk", "", "Тверская улица, 10", "building", "Дом Москва Тверская улица 10 / 2", "Год постройки: 1972.", "years", "1972", false},
		{"msk", "", "Тверская улица, 10", "building", "", "Москва, Тверская улица 10 / 2. Год постройки: 1972.", "years", "1972", false},
		{"msk", "", "Тверская улица, 10", "building", "", "Москва, Тверская улица 10 А. Год постройки: 1972.", "years", "1972", false},
		{"samui", "Crystal Bay Beach Resort", "", "site", "", "Crystal Bay Beach Resort Beach Club, Koh Samui.", "name", "Crystal Bay Beach Resort", false},
		{"samui", "วัดคีรีวงการาม", "", "site", "", "วัดคีรีวงการามเก่า เกาะสมุย", "name", "วัดคีรีวงการาม", false},
		{"samui", "วัดคีรีวงการาม", "", "site", "", "วัดคีรีวงการาม (เก่า), เกาะสมุย", "name", "วัดคีรีวงการาม", false},
		{"samui", "Crystal Bay Beach Resort", "", "site", "", "Crystal Bay Beach Resort is a resort in Koh Samui.", "purpose", "resort", true},
		{"samui", "Crystal Bay Beach Resort", "", "building", "", "Crystal Bay Beach Resort is a resort in Koh Samui.", "purpose", "resort", false},
		{"msk", "Храм Василия Исповедника", "Международная улица, 10 с2", "building", "", "Храм Василия Исповедника, Москва, ул. Международная, д. 10, стр. 2. Построен в 1895–1897.", "years", "1895–1897", true},
		{"msk", "Храм Василия Исповедника", "Международная улица, 10 с2", "building", "", "Храм Василия Исповедника, Москва, Международная улица, дом 10, строение 2. Освящен в 1897.", "years", "1897", false},
		{"msk", "Храм Василия Исповедника", "Международная улица, 10 с2", "building", "", "Храм Василия Исповедника, Москва, Международная улица, дом 10, строение 2. Проект 1894.", "years", "1894", false},
		{"msk", "Храм Василия Исповедника", "Международная улица, 10 с2", "building", "", "Храм Василия Исповедника, Москва, Международная улица, дом 10, строение 2. Реставрация 1999.", "years", "1999", false},
		{"msk", "Палаты тверского подворья", "улица Кузнецкий Мост, 17 с2", "building", "", "Палаты Тверского подворья, Москва, улица Кузнецкий Мост, 17 с3. Год постройки: 1995.", "years", "1995", false},
		{"msk", "Музей Н. В. Гоголя", "Никитский бульвар, 7А", "building", "", "Музей Н. В. Гоголя, Москва, Никитский бульвар, 7А. Облик фасада сформирован в 1822.", "years", "1822", false},
		{"samui", "Phensiri Thai Restaurant", "", "site", "", "Phensiri Thai Restaurant is a restaurant in Koh Samui, opened in 2012.", "years", "2012", false},
		{"samui", "Wat Kiri Wongkaram", "", "site", "", "Wat Kiri Wongkaram is a Buddhist temple in Koh Samui.", "purpose", "Buddhist temple", true},
		{"msk", "", "Тверская улица, 10", "building", "", "Москва, Тверская улица, 10. Год постройки: 1972.", "years", "1972", true},
		{"msk", "", "проспект Мира, 10", "building", "Дом Москва проспект Мира 100", "Москва, проспект Мира 10. Год постройки: 1972.", "years", "1972", false},
	} {
		req := citymap.ResearchRequest{City: tc.city, Name: tc.name, Address: tc.address, Scope: tc.scope, Accuracy: "expanded"}
		f := proposedFact{Field: tc.field, Value: tc.value, URL: "https://archive.example.org/record", Excerpt: tc.quote}
		s := generalEvidence{URL: f.URL, Title: tc.title, Kind: "yandex_search_snippet", Passages: []string{tc.quote}}
		_, _, ok := generalSnippetValue(req, f, s)
		if ok != tc.want {
			t.Errorf("%q got %v want %v", tc.quote, ok, tc.want)
		}
	}
}

func TestLiteralSourceClaimNotIndependentGroundTruth(t *testing.T) {
	// A source explicitly asserting construction 1822 for the real museum
	// would still be a wrong historical claim (1822 is fascia treatment).
	// No literal rule can prove its external correctness: retain lower
	// confidence and never produce a verified building fact. Synthetic
	// excerpt below is NOT actual quotation or a source to publish.
	req := citymap.ResearchRequest{City: "msk", Name: "Музей Н. В. Гоголя", Address: "Никитский бульвар, 7А", Scope: "building", Accuracy: "expanded"}
	const u = "https://archive.example.org/record"
	const q = "Музей Н. В. Гоголя, Москва, Никитский бульвар, 7А. Год постройки: 1822."
	b, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "years", Value: "1822", URL: u, Excerpt: q}}})
	facts, e := verifyGeneralFacts(t.Context(), req, string(b), []generalEvidence{{URL: u, Kind: "yandex_search_snippet", Passages: []string{q}}})
	if e != nil || facts["years"].Confidence != "ai_found" || facts["years"].IsVerified() {
		t.Fatal(facts, e)
	}
	// Independent synthetic conflict, not a claim about the real museum.
	strong := houses.ResearchFact{Value: "1900", Source: houses.ResearchSource{URL: "https://primary.example.org/record"}}.WithProvenance(true)
	claims := houses.MergeBuildingClaims(nil, map[string]houses.ResearchFact{"years": strong}, facts)
	merged := houses.BuildBuildingFacts(claims)["years"]
	if merged.Value != "1900" || merged.Confidence != "verified" || !merged.Conflict {
		t.Fatal(merged)
	}
}

func TestOfficialSnippetRankOnlyAfterEligibleIdentity(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Address: "Тверская улица, 10 к1", Scope: "building", Accuracy: "expanded"}
	const good = "Москва, Тверская улица, 10 к1. Год постройки: 1972."
	const bad = "Москва, Тверская улица, 10 к2. Год постройки: 1972."
	fake := &managedFake{docs: []webSearchResult{
		{URL: "https://ordinary.example.org/one", Passages: [3]string{good}},
		{URL: "https://mosculture.ru/object/wrong", Passages: [3]string{bad}},
		{URL: "https://mosculture.ru.evil.example.org/object", Passages: [3]string{good}},
		{URL: "https://www.domgogolya.ru/info/contacts/", Passages: [3]string{good}},
		{URL: "https://ordinary.example.org/two", Passages: [3]string{good}},
	}}
	r := &managedRetrieval{search: fake, wait: func(context.Context) error { return nil }, sourceHosts: map[string]bool{"ru.wikipedia.org": true}, read: func(context.Context, string) (string, error) {
		t.Fatal("rank must not authorize new page fetch")
		return "", nil
	}}
	facts, e := r.research(t.Context(), req, func(string) {}, func(_ context.Context, p string) (string, error) {
		first := strings.Index(p, "https://www.domgogolya.ru/info/contacts/")
		next := strings.Index(p, "https://ordinary.example.org/one")
		spoof := strings.Index(p, "https://mosculture.ru.evil.example.org/object")
		last := strings.Index(p, "https://ordinary.example.org/two")
		if first < 0 || next < first || spoof < next || last < spoof || strings.Contains(p, "https://mosculture.ru/object/wrong") {
			t.Fatal(p)
		}
		b, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "years", Value: "1972", URL: "https://www.domgogolya.ru/info/contacts/", Excerpt: good}}})
		return string(b), nil
	})
	if e != nil || fake.calls != 2 || facts["years"].Value != "1972" || facts["years"].IsVerified() || facts["years"].Confidence != "ai_found" {
		t.Fatal(facts, e, fake.calls)
	}
}

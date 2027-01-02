package houses

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCanonicalFactPrecedenceConflictAndSafety(t *testing.T) {
	source := func(v, c, url string) ResearchFact {
		return ResearchFact{Value: v, Confidence: c, Source: ResearchSource{URL: url}, CheckedAt: "2026-12-30T00:00:00Z"}
	}
	claims := map[string][]ResearchFact{
		"name":      {source("B", "map_derived", "https://www.openstreetmap.org/way/1"), source("Real Landmark", "verified", "https://example.org/a")},
		"purpose":   {source("Museum", "verified", "https://example.org/a"), source("Hotel", "ai_found", "https://example.org/b")},
		"years":     {source("1900", "source_reported", "https://example.org/a"), source("1920", "source_reported", "https://example.org/b")},
		"style":     {source("secret@example.com", "verified", "https://example.org/a"), source("bad", "verified", "https://example.org/a?token=secret")},
		"architect": {source("Public Architect", "source_reported", "https://example.org/a")},
		"site_info": {source("Tenant shop", "verified", "https://example.org/a")},
	}
	f := BuildBuildingFacts(claims)
	if f["name"].Value != "Real Landmark" || f["name"].Conflict || f["purpose"].Value != "Museum" || !f["purpose"].Conflict || f["purpose"].Confidence != "verified" || len(f["purpose"].Sources) != 2 {
		t.Fatal(f)
	}
	if f["years"].Value != "" || f["years"].Confidence != "conflict" || !f["years"].Conflict || f["style"].Confidence != "unknown" || f["original_purpose"].Confidence != "unknown" {
		t.Fatal(f)
	}
	b, _ := json.Marshal(f)
	if strings.Contains(string(b), "secret") || strings.Contains(string(b), "Tenant shop") {
		t.Fatal(string(b))
	}
	// Repeated corroboration cannot crowd out a distinct contradictory value.
	for i := 0; i < 20; i++ {
		claims["purpose"] = append(claims["purpose"], source("Museum", "verified", "https://example.org/"+strings.Repeat("a", i+2)))
	}
	f = BuildBuildingFacts(claims)
	if !f["purpose"].Conflict || len(f["purpose"].Sources) > maxClaimsPerField {
		t.Fatal(f)
	}
}

// The owner counts the old catalogue of Petersburg as verified (1 January
// 2027). What a name or an AI suggested about the purpose is not from it.
func TestLegacyCatalogueIsVerifiedExceptPurpose(t *testing.T) {
	years, style, architect := "1902-1904", "Модерн", "Сюзор П. Ю."
	h := House{Name: "Особняк", Address: "Street 1", Years: &years, Style: &style, Architect: &architect, Purpose: &Purpose{Now: "Museum", AI: true, Sources: []string{"https://example.org/museum"}}}
	f := LegacyBuildingFacts(h)
	for field, want := range map[string]string{"name": h.Name, "address": h.Address, "years": years, "style": style, "architect": architect} {
		if f[field].Value != want || f[field].Confidence != "verified" || len(f[field].Sources) != 1 || !f[field].Sources[0].IsVerified() {
			t.Fatal(field, f[field])
		}
	}
	if f["purpose"].Confidence != "ai_found" || f["purpose"].CheckedAt != "" {
		t.Fatal(f)
	}
	h.Purpose.AI = false
	f = LegacyBuildingFacts(h)
	if f["purpose"].Confidence != "map_derived" {
		t.Fatal(f)
	}
}

func TestCanonicalExactPurposeTranslationsNotConflict(t *testing.T) {
	f := BuildBuildingFacts(map[string][]ResearchFact{"purpose": {{Value: "Museum", Confidence: "ai_found", Source: ResearchSource{URL: "https://example.org/a"}}, {Value: "Музей", Confidence: "verified", Source: ResearchSource{URL: "https://example.org/b"}}}})["purpose"]
	if f.Value != "Музей" || f.Conflict || f.Confidence != "verified" {
		t.Fatal(f)
	}
}

func TestReviewedPublicPackCitationKeepsExactQueryAndPDFPage(t *testing.T) {
	no := false
	gpo := ResearchFact{Value: "1935–1939", Confidence: "source_reported", Verified: &no, Evidence: "public_source", CheckedAt: "2026-12-26T00:00:00Z", Source: ResearchSource{URL: "https://www.thailandpost.co.th/index.php?addon=article&language=en&page=article_detail&topic_id=2746", Title: "Thailand Post", SourceID: "bangkok-landmark-way-231293478", Match: "mapped physical building"}}
	church := ResearchFact{Value: "Gothic Revival", Confidence: "source_reported", Verified: &no, Evidence: "public_source", Source: ResearchSource{URL: "https://www.nara.accu.or.jp/img/report/report2025.pdf#page=41", Title: "ACCU conservation report", SourceID: "bangkok-landmark-way-245676490", Match: "mapped physical building"}}
	got := BuildBuildingFacts(map[string][]ResearchFact{"years": {gpo}, "style": {church}})
	if got["years"].Value != gpo.Value || got["years"].Sources[0].Source.URL != gpo.Source.URL || got["years"].Confidence != "source_reported" || *got["years"].Sources[0].Verified || got["style"].Value != church.Value {
		t.Fatal(got)
	}
	for _, bad := range []ResearchFact{
		func() ResearchFact { x := gpo; x.Source.URL += "&token=secret"; return x }(),
		func() ResearchFact { x := gpo; x.Source.Match = "related site"; return x }(),
		func() ResearchFact { x := gpo; x.Source.SourceID = "other"; return x }(),
		func() ResearchFact { x := gpo; x.Confidence = "ai_found"; return x }(),
		func() ResearchFact {
			x := church
			x.Source.URL = "https://example.org/private.pdf#token=secret"
			return x
		}(),
	} {
		if got := BuildBuildingFacts(map[string][]ResearchFact{"years": {bad}})["years"]; got.Confidence != "unknown" {
			t.Fatal(got)
		}
	}
}

func TestReviewedFreeMunicipalCitationKeepsExactPageOnly(t *testing.T) {
	no := false
	source := ResearchFact{Value: "1966", Confidence: "source_reported", Verified: &no, Evidence: "reviewed_public_facts", Precision: "source_building_year", Source: ResearchSource{URL: "https://www.amom-mmv.ru/assets/files/resolutions/%D0%AE%D0%90%D0%9E/%D0%9D%D0%B0%D0%B3%D0%B0%D1%82%D0%B8%D0%BD%D1%81%D0%BA%D0%B8%D0%B9%20%D0%97%D0%B0%D1%82%D0%BE%D0%BD/municzipalnyij-okrug-nagatinskij-zaton-reshenie-soveta-deputatov-ot-05.12.2024-%E2%84%96-15-01.pdf#page=2", Title: "Совет депутатов Нагатинского Затона", SourceID: "nagatinskiy-zaton-2024-12-05-15-01/page-2-row-6", Match: "mapped physical building"}}
	if got := BuildBuildingFacts(map[string][]ResearchFact{"years": {source}})["years"]; got.Value != source.Value || len(got.Sources) != 1 || got.Sources[0].Source.URL != source.Source.URL {
		t.Fatal(got)
	}
	for _, edit := range []func(*ResearchFact){
		func(f *ResearchFact) { f.Source.URL = strings.Replace(f.Source.URL, "#page=2", "#page=3", 1) },
		func(f *ResearchFact) { f.Confidence = "ai_found" },
		func(f *ResearchFact) { f.Value = "1984" },
		func(f *ResearchFact) { f.Source.SourceID = "other" },
		func(f *ResearchFact) { f.Source.License = "CC0-1.0" },
	} {
		changed := source
		edit(&changed)
		if got := BuildBuildingFacts(map[string][]ResearchFact{"years": {changed}})["years"]; got.Confidence != "unknown" {
			t.Fatal(got)
		}
	}
}

func TestOSMMilestoneIsLiteralContextOnly(t *testing.T) {
	no := false
	f := ResearchFact{Value: "2020-01-15", Confidence: "source_reported", Verified: &no, CheckedAt: "2027-01-02", Evidence: "mytishchi_city_year_review", Precision: "source_osm_start_date_literal", Source: ResearchSource{URL: "https://www.openstreetmap.org/relation/1", Title: "OpenStreetMap: дата start_date, не год постройки", SourceID: "relation-1", Snapshot: "2027-01-01T00:04:00Z"}}
	field := "osm_start_date_milestone"
	v := BuildBuildingFacts(map[string][]ResearchFact{field: {f}})
	if v[field].Value != f.Value || v["years"].Value != "" || v[field].Sources[0].IsVerified() {
		t.Fatal(v)
	}
	for _, mutate := range []func(*ResearchFact){
		func(f *ResearchFact) { f.Value = "2020" }, func(f *ResearchFact) { f.Value = "2020-99-99" },
		func(f *ResearchFact) { f.Confidence = "ai_found" }, func(f *ResearchFact) { f.Verified = nil }, func(f *ResearchFact) { yes := true; f.Verified = &yes },
		func(f *ResearchFact) { f.Evidence = "bad" }, func(f *ResearchFact) { f.Precision = "source_building_year" },
		func(f *ResearchFact) { f.Source.Title = "date" }, func(f *ResearchFact) { f.Source.Snapshot = "bad" }, func(f *ResearchFact) { f.Source.URL = "https://example.org" },
	} {
		v := f
		mutate(&v)
		if BuildBuildingFacts(map[string][]ResearchFact{field: {v}})[field].Value != "" {
			t.Fatal("unreviewed literal accepted", v)
		}
	}
}

func TestReviewedMytishchiAddressCandidateAdmission(t *testing.T) {
	no, yes := false, true
	records := []ResearchFact{
		{Value: "Мытищи, 1-й проезд Матросова, 3", Source: ResearchSource{URL: "https://tochno.st/datasets/gisgkh", SourceID: "082f14eb-ebab-40cc-a581-5ac7085c8344"}},
		{Value: "Мытищи, улица Колонцова, строение 4/95", Source: ResearchSource{URL: "https://mosreg.ru/download/document/1133269", SourceID: "34РВ-163/2021/pp.1,3,4"}},
		{Value: "Мытищи, улица Колонцова, 15", Source: ResearchSource{URL: "https://mitishy--mo.sudrf.ru/modules.php?name=info_court&rid=1", SourceID: "court-postal-address"}},
	}
	for _, r := range records {
		r.Confidence = "source_reported"
		r.Verified = &no
		r.Evidence = "mytishchi_supplemental_review"
		r.Precision = "source_building_address_candidate"
		r.Source.Match = "reviewed_exact_subject"
		if f, ok := cleanClaim("address_candidate", r); !ok || f.Value != r.Value || f.Source.URL != r.Source.URL {
			t.Fatal("good address not retained", f)
		}
		for _, mutate := range []func(*ResearchFact){
			func(x *ResearchFact) { x.Confidence = "verified" }, func(x *ResearchFact) { x.Verified = nil }, func(x *ResearchFact) { x.Verified = &yes },
			func(x *ResearchFact) { x.Evidence = "bad" }, func(x *ResearchFact) { x.Precision = "bad" }, func(x *ResearchFact) { x.Source.Match = "bad" },
			func(x *ResearchFact) { x.Source.SourceID = "bad" }, func(x *ResearchFact) { x.Value = "other" },
			func(x *ResearchFact) { x.Source.URL = "https://evil.example.org/path?query=1" },
		} {
			x := r
			mutate(&x)
			if _, ok := cleanClaim("address_candidate", x); ok {
				t.Fatal("unreviewed address admitted", x)
			}
		}
	}
	r := records[2]
	r.Confidence = "source_reported"
	r.Verified = &no
	r.Evidence = "mytishchi_supplemental_review"
	r.Precision = "source_building_address_candidate"
	r.Source.Match = "reviewed_exact_subject"
	if _, ok := cleanClaim("address", r); ok {
		t.Fatal("court query promoted to canonical address")
	}
}

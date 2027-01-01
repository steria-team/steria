package citymap

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

// checkWikidataMonuments runs on the real maps, which
// TestFreeBuildingOverlayActualPinnedSources has already unpacked.
func checkWikidataMonuments(t *testing.T, m *Map, index *houses.Index) {
	t.Helper()
	m.SetUnifiedFreeClaims(m.OpenBuildingClaims)
	defer m.SetUnifiedFreeClaims(m.FreeBuildingClaims)
	if len(mskMonuments.Records) < 2000 {
		t.Fatalf("the overlay is missing: %d buildings", len(mskMonuments.Records))
	}
	var example string
	for id := range mskMonuments.Records {
		f, ok := m.metro["msk"].byID(id)
		if !ok {
			t.Fatalf("%s is not on the map", id)
		}
		facts := m.monumentFacts("msk", f)
		if len(facts) == 0 {
			t.Fatalf("%s: the outline differs or there is nothing new", id)
		}
		for field, fact := range facts {
			if f.Properties.Reported[field].Value != "" {
				t.Fatalf("%s: %s is known already", id, field)
			}
			kept := houses.MergeBuildingClaims(nil, map[string]Fact{field: fact})[field]
			if len(kept) != 1 || kept[0].Value != fact.Value || kept[0].Source != fact.Source || kept[0].IsVerified() {
				t.Fatalf("%s: %s was changed by the common rules: %+v", id, field, kept)
			}
		}
		if len(facts) != 4 || len(m.FreeBuildingClaims("msk", id)) > 0 {
			continue
		}
		if example == "" || id < example {
			example = id
		}
	}
	if example == "" {
		t.Fatal("no building with all four fields")
	}
	want := mskMonuments.Records[example]
	card, ok := m.Detail("msk", example)
	if !ok {
		t.Fatal("no card")
	}
	search, ok := m.UnifiedRead("msk", example, "", false, index, nil)
	if !ok {
		t.Fatal("no search state")
	}
	for field, value := range map[string]string{"years": want.Years[0], "architect": want.Architect[0], "style": want.Style[0], "original_purpose": want.OriginalPurpose} {
		for _, got := range []houses.BuildingFact{card.BuildingFacts[field], search.BuildingFacts[field]} {
			if got.Value != value || got.Conflict || len(got.Sources) != 1 || got.Sources[0].Source.URL != "https://www.wikidata.org/wiki/"+want.QID {
				t.Fatalf("%s %s: %+v, want %q", example, field, got, value)
			}
		}
		if fieldIn(search.MissingFields, field) {
			t.Fatalf("%s is still searched for", field)
		}
	}
	// The point of this monument is 19 m from the house; its name is the same.
	// P571 represents the beginning of construction. Preserve that source
	// in the embedded data, but the card and unified read carry the independently
	// documented interval rather than calling the starting year the completion.
	const pashkov = "msk-osm-relation-5969167"
	pashkovFeature, ok := m.metro["msk"].byID(pashkov)
	if !ok {
		t.Fatal("Дом Пашкова missing")
	}
	if raw := m.monumentFacts("msk", pashkovFeature)["years"]; raw.Value != "1784" || raw.Precision != "source_monument_date" || raw.IsVerified() || raw.Source.URL != "https://www.wikidata.org/wiki/Q949402" {
		t.Fatalf("Дом Пашкова: changed imported P571: %+v", raw)
	}
	pashkovCard, ok := m.Detail("msk", pashkov)
	if !ok {
		t.Fatal("Дом Пашкова card missing")
	}
	pashkovSearch, ok := m.UnifiedRead("msk", pashkov, "", false, index, nil)
	if !ok || fieldIn(pashkovSearch.MissingFields, "years") {
		t.Fatal("Дом Пашкова year not available from unified read")
	}
	for _, year := range []houses.BuildingFact{pashkovCard.BuildingFacts["years"], pashkovSearch.BuildingFacts["years"]} {
		if year.Value != "1784–1786" || year.Confidence != "verified" || year.Conflict || len(year.Sources) != 2 {
			t.Fatalf("Дом Пашкова: %+v", year)
		}
		sources := map[string]bool{}
		for _, source := range year.Sources {
			if !source.IsVerified() || source.Evidence != "reviewed_public_facts" || source.Precision != "construction_year_range" || source.CheckedAt != "2027-01-01" {
				t.Fatalf("Дом Пашкова: invalid range provenance: %+v", source)
			}
			sources[source.Source.URL] = true
		}
		if !sources["https://pashkovdom.rsl.ru/history"] || !sources["https://www.mos.ru/upload/documents/files/9138/AKTGIKE_RGB.pdf"] {
			t.Fatalf("Дом Пашкова: missing source provenance: %+v", sources)
		}
	}
	f, _ := m.metro["msk"].byID(example)
	if !m.viewportReviewed("msk", f) {
		t.Fatal("the map does not mark the building")
	}
	changed := *f
	changed.Geometry.Coordinates = []byte(`[[[37.6,55.7],[37.7,55.7],[37.7,55.8],[37.6,55.7]]]`)
	if m.monumentFacts("msk", &changed) != nil || m.monumentFacts("bangkok", f) != nil {
		t.Fatal("facts of another outline or city")
	}
	// The reviewed value of a field stays the only one.
	if got := m.OpenBuildingClaims("msk", "msk-osm-way-474477687")["original_purpose"]; len(got) != 1 || got[0].Evidence != "reviewed_public_facts" {
		t.Fatalf("a reviewed fact was replaced: %+v", got)
	}
}

func TestWikidataMonumentsDamaged(t *testing.T) {
	pack := func(text string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		z.Write([]byte(text))
		z.Close()
		return b.Bytes()
	}
	sha := strings.Repeat("a", 64)
	good := `{"version":1,"snapshot":"2027-01-01","source_sha256":"` + sha + `","footprints_sha256":"` + sha + `","records":{"msk-osm-way-1":{"qid":"Q1","rev":2,"geometry_sha256":"` + sha + `","years":["1874","Q1-2808BC7E-5940-4353-A7A7-916D1D57B1CD"]}}}`
	if len(loadWikidataMonuments(pack(good)).Records) != 1 {
		t.Fatal("a good file was refused")
	}
	for _, bad := range [][]byte{nil, []byte("text"), pack("{"),
		pack(strings.Replace(good, `"version":1`, `"version":2`, 1)),
		pack(strings.Replace(good, `"Q1"`, `"1"`, 1)),
		pack(strings.Replace(good, "msk-osm", "spb-osm", 1)),
		pack(strings.Replace(good, `"1874"`, `""`, 1)),
	} {
		if len(loadWikidataMonuments(bad).Records) != 0 {
			t.Fatalf("a damaged file was accepted: %.60q", bad)
		}
	}
}

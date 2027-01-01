package citymap

import (
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

// checkShoppingCentres runs on the real maps, which
// TestFreeBuildingOverlayActualPinnedSources has already unpacked. The map of
// Mytishchi is a pack of its own and may be absent there.
func checkShoppingCentres(t *testing.T, m *Map, index *houses.Index) {
	t.Helper()
	m.SetUnifiedFreeClaims(m.OpenBuildingClaims)
	defer m.SetUnifiedFreeClaims(m.FreeBuildingClaims)
	if len(mskShopCentres.Records) < 100 {
		t.Fatalf("the overlay is missing: %d buildings", len(mskShopCentres.Records))
	}
	checked := 0
	for id, r := range mskShopCentres.Records {
		if strings.HasPrefix(r.Address, "Мытищи") && m.metro["msk"].mytishchi == nil {
			continue
		}
		f, ok := m.metro["msk"].byID(id)
		if !ok || f.Properties.Address != r.Address {
			t.Fatalf("%s is not on the map", id)
		}
		if _, home := mskRegister.Records[id]; home {
			t.Fatalf("%s is a block of flats", id)
		}
		card, ok := m.Detail("msk", id)
		if !ok {
			t.Fatal("no card")
		}
		search, _ := m.UnifiedRead("msk", id, "", false, index, nil)
		for _, facts := range []map[string]houses.BuildingFact{card.BuildingFacts, search.BuildingFacts} {
			if got := facts["opened"]; len(got.Sources) != len(r.Opened) || got.Confidence == "verified" || !got.Conflict && got.Value != r.Opened[0].Year {
				t.Fatalf("%s: %+v", id, got)
			}
			for _, s := range facts["years"].Sources {
				if openingPage.MatchString(s.Source.URL) {
					t.Fatalf("%s: an opening became a construction", id)
				}
			}
		}
		// The search for the year of construction goes on as before.
		if known := card.BuildingFacts["years"].Value != "" || card.BuildingFacts["years"].Conflict; !known && !fieldIn(search.MissingFields, "years") {
			t.Fatalf("%s: the year is not searched for", id)
		}
		checked++
	}
	if checked < 100 {
		t.Fatal(checked)
	}
}

// Two sources disagree about ТРЦ «Перловский»: both years are kept.
func TestPerlovskyOpeningYears(t *testing.T) {
	r, ok := mskShopCentres.Records["msk-osm-way-52045478"]
	if !ok || r.Address != "Мытищи, улица Селезнёва, 33" || len(r.Opened) != 2 || r.Opened[0].Year != "2006" || r.Opened[1].Year != "2007" {
		t.Fatalf("%+v", r)
	}
	sets := []map[string]Fact{}
	for _, o := range r.Opened {
		sets = append(sets, map[string]Fact{"opened": {Value: o.Year, Confidence: "source_reported", Source: Source{URL: o.URL}}})
	}
	facts := houses.BuildBuildingFacts(houses.MergeBuildingClaims(nil, sets...))
	if got := facts["opened"]; !got.Conflict || got.Value != "" || len(got.Sources) != 2 || facts["years"].Confidence != "unknown" {
		t.Fatalf("%+v", got)
	}
	if _, ok := houses.BuildBuildingFacts(nil)["opened"]; ok {
		t.Fatal("other buildings must not mention an opening")
	}
}

func TestDamagedShoppingCentresAreIgnored(t *testing.T) {
	good := `{"version":1,"records":{"msk-osm-way-1":{"address":"A, 1","opened":[{"year":"2006","url":"https://shopandmall.ru/torgovye-centry/a"}]}}}`
	if len(loadShoppingCentres([]byte(good)).Records) != 1 {
		t.Fatal("a good file is rejected")
	}
	for _, bad := range [][2]string{{"2006", "06"}, {"shopandmall.ru", "example.org"}, {"msk-osm-way-1", "x"}, {`"version":1`, `"version":2`}, {"A, 1", ""}} {
		if len(loadShoppingCentres([]byte(strings.Replace(good, bad[0], bad[1], 1))).Records) != 0 {
			t.Errorf("accepted %q", bad[1])
		}
	}
}

// The journal hid our own query to prawdom.ru as if it were a passport.
func TestTraceShowsTheHousePassportQuery(t *testing.T) {
	const query = `"селезнёва" улица 33 Мытищи паспорт дома год постройки site:prawdom.ru`
	if got := safeTraceText(query, 400); got != query {
		t.Fatal(got)
	}
	for _, private := range []string{"паспорт 4510 123456", "паспорт домашний", "паспорт дома, пароль 123", "паспорт жильца"} {
		if got := safeTraceText(private, 400); got != "[скрыто: приватные данные]" {
			t.Errorf("%q: %q", private, got)
		}
	}
}

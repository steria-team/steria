package citymap

import (
	_ "embed"
	"encoding/json"
	"regexp"

	"github.com/steria-team/steria/internal/houses"
)

// The years in which shopping centres opened, attached in advance to the
// buildings of the map by map-data/shopping-centres/build.py. The owner asked
// on 1 January 2027 for a line of its own: an opening is not a construction,
// so these never fill, confirm or contradict the field "years".
//
//go:embed shopping_centres_v1.json
var shoppingCentresBytes []byte

type shoppingCentre struct {
	// Address is the one on the map. A building that changed is skipped.
	Address string `json:"address"`
	Opened  []struct {
		Year string `json:"year"`
		URL  string `json:"url"`
	} `json:"opened"`
}

type shoppingCentres struct {
	Version  int                       `json:"version"`
	Snapshot string                    `json:"snapshot"`
	Records  map[string]shoppingCentre `json:"records"`
}

var (
	openingYear     = regexp.MustCompile(`^(?:19|20)[0-9]{2}$`)
	openingPage     = regexp.MustCompile(`^https://(?:shopandmall\.ru/torgovye-centry/[a-z0-9_-]+|www\.tcperlovsky\.ru/)$`)
	mskShopCentres  = loadShoppingCentres(shoppingCentresBytes)
	openingSiteName = map[bool]string{true: "ShopAndMall.ru, каталог торговых центров", false: "Сайт торгового центра"}
)

// loadShoppingCentres returns no records when the file is damaged.
func loadShoppingCentres(raw []byte) shoppingCentres {
	var data shoppingCentres
	if json.Unmarshal(raw, &data) != nil || data.Version != 1 {
		return shoppingCentres{}
	}
	for id, r := range data.Records {
		if !reviewBuilding.MatchString(id) || r.Address == "" || len(r.Opened) == 0 {
			return shoppingCentres{}
		}
		for _, o := range r.Opened {
			if !openingYear.MatchString(o.Year) || !openingPage.MatchString(o.URL) {
				return shoppingCentres{}
			}
		}
	}
	return data
}

// openingFacts gives one set for each source: they may disagree, and then the
// card shows both years.
func (m *Map) openingFacts(city, id string) []map[string]Fact {
	if m == nil || CityID(city) != "msk" || m.metro["msk"] == nil {
		return nil
	}
	r, ok := mskShopCentres.Records[id]
	if !ok {
		return nil
	}
	f, ok := m.metro["msk"].byID(id)
	if !ok || f.Properties.Address != r.Address {
		return nil
	}
	var out []map[string]houses.ResearchFact
	for _, o := range r.Opened {
		verified := false
		catalogue := o.URL != "https://www.tcperlovsky.ru/"
		out = append(out, map[string]Fact{"opened": {Value: o.Year, CheckedAt: mskShopCentres.Snapshot, Confidence: "source_reported", Verified: &verified,
			Evidence: "shopping_centre_catalogue", Precision: "source_opening_year", Source: Source{
				URL: o.URL, Title: openingSiteName[catalogue], Match: "exact_address", Snapshot: mskShopCentres.Snapshot}}})
	}
	return out
}

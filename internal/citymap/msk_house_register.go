package citymap

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
	"regexp"

	"github.com/steria-team/steria/internal/houses"
)

// The open register of Moscow apartment houses («Реформа ЖКХ»), attached in
// advance to the buildings of the frozen map by map-data/reformagkh/build.py.
// The rules of the match are in the README next to it.
//
//go:embed msk_house_register_v1.json.gz
var houseRegisterBytes []byte

type registeredHouse struct {
	ID     string `json:"id"`
	Years  string `json:"years"`
	Floors string `json:"floors"`
	Series string `json:"series"`
}

type houseRegister struct {
	Version          int                        `json:"version"`
	Snapshot         string                     `json:"snapshot"`
	SourceSHA256     string                     `json:"source_sha256"`
	FootprintsSHA256 string                     `json:"footprints_sha256"`
	Records          map[string]registeredHouse `json:"records"`
}

var (
	registerID     = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)
	registerYear   = regexp.MustCompile(`^(1[7-9]|20)[0-9]{2}$`)
	registerFloors = regexp.MustCompile(`^[1-9][0-9]{0,2}(–[1-9][0-9]{0,2})?$`)
	mskRegister    = loadHouseRegister(houseRegisterBytes)
)

// loadHouseRegister returns no records when the file is damaged.
func loadHouseRegister(raw []byte) houseRegister {
	var data houseRegister
	stream, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return houseRegister{}
	}
	text, err := io.ReadAll(io.LimitReader(stream, 8<<20))
	if err != nil || json.Unmarshal(text, &data) != nil || data.Version != 1 ||
		!freeSHA.MatchString(data.SourceSHA256) || !freeSHA.MatchString(data.FootprintsSHA256) {
		return houseRegister{}
	}
	for id, r := range data.Records {
		if !reviewBuilding.MatchString(id) || !registerID.MatchString(r.ID) ||
			r.Years != "" && !registerYear.MatchString(r.Years) || r.Floors != "" && !registerFloors.MatchString(r.Floors) ||
			len(r.Series) > 60 || r.Years+r.Floors+r.Series == "" {
			return houseRegister{}
		}
	}
	return data
}

// registered finds the building in the register. The digest of all outlines
// is enough: the build takes them from the same map.
func (m *Map) registered(city, id string) (registeredHouse, bool) {
	if city != "msk" || m.metro[city] == nil || m.metro[city].manifest.FootprintsSHA256 != mskRegister.FootprintsSHA256 {
		return registeredHouse{}, false
	}
	r, ok := mskRegister.Records[id]
	return r, ok
}

// claim is verified by the owner's decision of 1 January 2027: the register
// is a trusted source.
func (r registeredHouse) claim(value, precision string) Fact {
	verified := true
	return Fact{Value: value, CheckedAt: mskRegister.Snapshot, Confidence: "verified", Verified: &verified,
		Evidence: "trusted_house_register", Precision: precision, Source: Source{
			URL: "https://www.reformagkh.ru/opendata", Title: "Реформа ЖКХ: реестр многоквартирных домов",
			Match: "exact_address", SourceID: "reestrmkd-77/" + r.ID, Snapshot: mskRegister.Snapshot}}
}

// registerFacts gives only the fields that the map itself does not have. It
// reads nothing but the embedded file.
func (m *Map) registerFacts(city string, f *Feature) map[string]Fact {
	if f == nil {
		return nil
	}
	r, ok := m.registered(city, f.ID)
	if !ok {
		return nil
	}
	facts := map[string]Fact{}
	for _, v := range [][3]string{
		{"years", r.Years, "source_building_year"},
		{"floors", r.Floors, "source_floor_count"},
		{"series", r.Series, "source_project_series"},
	} {
		if v[1] != "" && f.Properties.Reported[v[0]].Value == "" {
			facts[v[0]] = r.claim(v[1], v[2])
		}
	}
	return facts
}

// confirmByRegister marks what the register says too: the address, by which
// the building was found there, and a year that is the same. Values do not
// change, and a disagreement between sources stays visible.
func (m *Map) confirmByRegister(city, id string, facts map[string]houses.BuildingFact) {
	r, ok := m.registered(city, id)
	if !ok {
		return
	}
	for field, precision := range map[string]string{"address": "source_address", "years": "source_building_year"} {
		fact := facts[field]
		if fact.Value == "" || fact.Conflict || fact.Confidence == "verified" || field == "years" && fact.Value != r.Years {
			continue
		}
		claim := r.claim(fact.Value, precision)
		fact.Confidence, fact.CheckedAt = claim.Confidence, claim.CheckedAt
		fact.Sources = append([]Fact{claim}, fact.Sources[:min(len(fact.Sources), 5)]...)
		facts[field] = fact
	}
}

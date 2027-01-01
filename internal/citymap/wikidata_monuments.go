package citymap

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
	"regexp"
	"strconv"

	"github.com/steria-team/steria/internal/houses"
)

// Facts about Moscow monuments from Wikidata (CC0), attached in advance to
// the buildings of the frozen map by map-data/wikidata-monuments/build.py.
// The rules of the match are in the README next to it.
//
//go:embed msk_wikidata_monuments_v1.json.gz
var wikidataMonumentsBytes []byte

// statedValue is a value and the ID of the Wikidata statement it is from.
type statedValue [2]string

type wikidataMonument struct {
	QID            string       `json:"qid"`
	Revision       int64        `json:"rev"`
	GeometrySHA256 string       `json:"geometry_sha256"`
	Years          *statedValue `json:"years"`
	Architect      *statedValue `json:"architect"`
	Style          *statedValue `json:"style"`
	// OriginalPurpose is concluded from the name of the monument.
	OriginalPurpose string `json:"original_purpose"`
}

type wikidataMonuments struct {
	Version          int                         `json:"version"`
	Snapshot         string                      `json:"snapshot"`
	SourceSHA256     string                      `json:"source_sha256"`
	FootprintsSHA256 string                      `json:"footprints_sha256"`
	Records          map[string]wikidataMonument `json:"records"`
	// Photos wait for the owner's review, see msk_photo_review.go.
	Photos map[string]wikidataPhoto `json:"photos"`
}

type wikidataPhoto struct {
	QID     string     `json:"qid"`
	Address string     `json:"address"`
	Point   [2]float64 `json:"point"`
	File    string     `json:"file"`
}

var wikidataStatement = regexp.MustCompile(`^[Qq][1-9][0-9]*-[0-9A-Fa-f-]{36}$`)

var mskMonuments = loadWikidataMonuments(wikidataMonumentsBytes)

// loadWikidataMonuments returns no records when the file is damaged.
func loadWikidataMonuments(raw []byte) wikidataMonuments {
	var data wikidataMonuments
	stream, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return wikidataMonuments{}
	}
	text, err := io.ReadAll(io.LimitReader(stream, 8<<20))
	if err != nil || json.Unmarshal(text, &data) != nil || data.Version != 1 ||
		!freeSHA.MatchString(data.SourceSHA256) || !freeSHA.MatchString(data.FootprintsSHA256) {
		return wikidataMonuments{}
	}
	for id, r := range data.Records {
		if !reviewBuilding.MatchString(id) || !freeQID.MatchString(r.QID) || r.Revision <= 0 || !freeSHA.MatchString(r.GeometrySHA256) {
			return wikidataMonuments{}
		}
		for _, v := range []*statedValue{r.Years, r.Architect, r.Style} {
			if v != nil && (v[0] == "" || !wikidataStatement.MatchString(v[1])) {
				return wikidataMonuments{}
			}
		}
	}
	for id, p := range data.Photos {
		if !reviewBuilding.MatchString(id) || !freeQID.MatchString(p.QID) || p.Address == "" || !validMskCandidateTitle("File:"+p.File) {
			return wikidataMonuments{}
		}
	}
	return data
}

func (r wikidataMonument) facts(snapshot string) map[string]Fact {
	out := map[string]Fact{}
	add := func(field, value, property, statement, confidence, evidence, precision string) {
		verified := false
		out[field] = Fact{Value: value, CheckedAt: snapshot, Confidence: confidence, Verified: &verified,
			Evidence: evidence, Precision: precision, Source: Source{
				URL: "https://www.wikidata.org/wiki/" + r.QID, Title: "Wikidata", Match: "mapped physical building",
				SourceID: r.QID + "/rev-" + strconv.FormatInt(r.Revision, 10) + "/" + property + "/" + statement,
				License:  "CC0-1.0", LicenseURL: "https://creativecommons.org/publicdomain/zero/1.0/", Snapshot: snapshot}}
	}
	for _, f := range []struct {
		field, property, precision string
		value                      *statedValue
	}{
		// The date of the monument: the beginning of the building, which
		// could have been rebuilt later.
		{"years", "P571", "source_monument_date", r.Years},
		{"architect", "P84", "source_architect_label", r.Architect},
		{"style", "P149", "source_architectural_style_label", r.Style},
	} {
		if f.value != nil {
			add(f.field, f.value[0], f.property, f.value[1], "source_reported", "open_dataset_exact_building", f.precision)
		}
	}
	if r.OriginalPurpose != "" {
		add("original_purpose", r.OriginalPurpose, "label", "ru", "source_reported", "name_inference", "source_monument_name")
	}
	return out
}

// monumentFacts gives only the fields that the map itself does not have. It
// reads nothing but the embedded file.
func (m *Map) monumentFacts(city string, f *Feature) map[string]Fact {
	if city != "msk" || f == nil || m.metro[city] == nil || m.metro[city].manifest.FootprintsSHA256 != mskMonuments.FootprintsSHA256 {
		return nil
	}
	r, ok := mskMonuments.Records[f.ID]
	if !ok || freeGeometryDigest(f.Geometry) != r.GeometrySHA256 {
		return nil
	}
	facts := r.facts(mskMonuments.Snapshot)
	for field := range facts {
		if f.Properties.Reported[field].Value != "" {
			delete(facts, field)
		}
	}
	return facts
}

// openFacts joins the monuments with the register of apartment houses. The
// monuments win: for an old house their date is the more careful one.
func (m *Map) openFacts(city string, f *Feature) map[string]Fact {
	facts := m.registerFacts(city, f)
	for field, fact := range m.monumentFacts(city, f) {
		if facts == nil {
			facts = map[string]Fact{}
		}
		facts[field] = fact
	}
	return facts
}

// OpenBuildingClaims joins the individually reviewed facts with those of the
// monuments and of the register. The reviewed ones win: a field they have is left alone.
func (m *Map) OpenBuildingClaims(city, id string) map[string][]Fact {
	claims := houses.MergeBuildingClaims(m.FreeBuildingClaims(city, id), m.openingFacts(city, id)...)
	if m == nil || CityID(city) != "msk" || m.metro["msk"] == nil {
		return claims
	}
	_, monument := mskMonuments.Records[id]
	_, registered := mskRegister.Records[id]
	if !monument && !registered {
		return claims
	}
	f, _ := m.metro["msk"].byID(id)
	facts := m.openFacts("msk", f)
	for field := range claims {
		delete(facts, field)
	}
	return houses.MergeBuildingClaims(claims, facts)
}

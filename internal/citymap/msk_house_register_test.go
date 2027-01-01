package citymap

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

// checkHouseRegister runs on the real maps, which
// TestFreeBuildingOverlayActualPinnedSources has already unpacked.
func checkHouseRegister(t *testing.T, m *Map, index *houses.Index) {
	t.Helper()
	m.SetUnifiedFreeClaims(m.OpenBuildingClaims)
	defer m.SetUnifiedFreeClaims(m.FreeBuildingClaims)
	if len(mskRegister.Records) < 20000 {
		t.Fatalf("the register is missing: %d houses", len(mskRegister.Records))
	}
	var example, both, same, other string
	for id, r := range mskRegister.Records {
		f, ok := m.metro["msk"].byID(id)
		if !ok {
			t.Fatalf("%s is not on the map", id)
		}
		if strings.HasPrefix(r.Floors, "1–") {
			t.Fatalf("%s: a filler in the number of floors", id)
		}
		facts := m.registerFacts("msk", f)
		for field, fact := range facts {
			kept := houses.MergeBuildingClaims(nil, map[string]Fact{field: fact})[field]
			if f.Properties.Reported[field].Value != "" || len(kept) != 1 || kept[0].Value != fact.Value || kept[0].Source != fact.Source || !kept[0].IsVerified() {
				t.Fatalf("%s: %s: %+v", id, field, kept)
			}
		}
		if len(facts) == 3 && (example == "" || id < example) && mskMonuments.Records[id].QID == "" {
			example = id
		}
		if was := f.Properties.Reported["years"].Value; was != "" && r.Years == was && (same == "" || id < same) {
			same = id
		} else if was != "" && r.Years == "" && r.Floors != "" && (other == "" || id < other) {
			other = id
		}
		if v := mskMonuments.Records[id].Years; v != nil && r.Years != "" && v[0] != r.Years && (both == "" || id < both) {
			both = id
		}
	}
	if example == "" || both == "" || same == "" || other == "" {
		t.Fatal("no examples")
	}
	want := mskRegister.Records[example]
	card, ok := m.Detail("msk", example)
	if !ok {
		t.Fatal("no card")
	}
	search, ok := m.UnifiedRead("msk", example, "", false, index, nil)
	if !ok {
		t.Fatal("no search state")
	}
	for field, value := range map[string]string{"years": want.Years, "floors": want.Floors, "series": want.Series} {
		for _, got := range []houses.BuildingFact{card.BuildingFacts[field], search.BuildingFacts[field]} {
			if got.Value != value || got.Conflict || got.Confidence != "verified" || len(got.Sources) != 1 {
				t.Fatalf("%s %s: %+v, want %q", example, field, got, value)
			}
		}
	}
	if fieldIn(search.MissingFields, "years") || fieldIn(search.MissingFields, "floors") {
		t.Fatal("a known or a register field is still searched for")
	}
	f, _ := m.metro["msk"].byID(example)
	if !m.viewportReviewed("msk", f) {
		t.Fatal("the map does not mark the building")
	}
	// The date of a monument wins, the floors stay.
	old, _ := m.Detail("msk", both)
	if old.BuildingFacts["years"].Value != mskMonuments.Records[both].Years[0] || old.BuildingFacts["years"].Conflict || old.BuildingFacts["floors"].Value != mskRegister.Records[both].Floors {
		t.Fatalf("%s: %+v", both, old.BuildingFacts)
	}
	if old.BuildingFacts["years"].Confidence != "source_reported" {
		t.Fatalf("%s: another year was confirmed", both)
	}
	// The register confirms the address and the same year, nothing else.
	for id, year := range map[string]string{example: "verified", same: "verified", other: "source_reported"} {
		card, _ := m.Detail("msk", id)
		f, _ := m.metro["msk"].byID(id)
		if a := card.BuildingFacts["address"]; a.Confidence != "verified" || a.Value != f.Properties.Address || len(a.Sources) < 2 {
			t.Fatalf("%s: %+v", id, a)
		}
		if got := card.BuildingFacts["years"]; got.Confidence != year || got.Conflict {
			t.Fatalf("%s: %+v, want %s", id, got, year)
		}
	}
	// A house that is not in the register does not get empty fields.
	if other, ok := m.Detail("bangkok", "bangkok-osm-way-32005418"); ok {
		if _, has := other.BuildingFacts["floors"]; has {
			t.Fatal("an empty field on a card")
		}
	}
}

func TestHouseRegisterDamaged(t *testing.T) {
	pack := func(text string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		z.Write([]byte(text))
		z.Close()
		return b.Bytes()
	}
	sha := strings.Repeat("a", 64)
	good := `{"version":1,"snapshot":"2027-01-01","source_sha256":"` + sha + `","footprints_sha256":"` + sha + `","records":{"msk-osm-way-1":{"id":"12","years":"1961","floors":"5–9","series":"I-515"}}}`
	if len(loadHouseRegister(pack(good)).Records) != 1 {
		t.Fatal("a good file was refused")
	}
	for _, bad := range [][]byte{nil, []byte("text"), pack("{"),
		pack(strings.Replace(good, `"version":1`, `"version":2`, 1)),
		pack(strings.Replace(good, "msk-osm", "spb-osm", 1)),
		pack(strings.Replace(good, "1961", "196", 1)),
		pack(strings.Replace(good, "5–9", "много", 1)),
	} {
		if len(loadHouseRegister(bad).Records) != 0 {
			t.Fatalf("a damaged file was accepted: %.60q", bad)
		}
	}
}

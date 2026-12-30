package citymap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestArchitectIndexCredits(t *testing.T) {
	dir := t.TempDir()
	input := writeMetroSynthetic(t, dir, "msk", 4)
	digest, e := fileDigest(input)
	if e != nil {
		t.Fatal(e)
	}
	sidecar := hoithSidecar{Version: 1, City: "msk", Source: "how-old-is-this.house", SourceURL: "https://kontikimaps.ru/how-old/cities250/datasets/", DatasetSnapshot: "2023-11-18", License: "ODbL-1.0", Attribution: "© how-old-is-this.house, 2024", FootprintsSHA256: digest.SHA256, Records: []hoithRow{
		{FeatureID: "msk-osm-way-1", SourceFID: 1, Match: "exact_address_geometry", IoU: .9, Architect: "Иван Иванов", Years: "1900"},
		{FeatureID: "msk-osm-way-2", SourceFID: 2, Match: "exact_address_geometry", IoU: .9, Architect: "Иван Иванов", Years: "1920"},
		{FeatureID: "msk-osm-way-3", SourceFID: 3, Match: "exact_address_geometry", IoU: .9, Architect: "Иван Иванов, Пётр Петров"},
		{FeatureID: "msk-osm-way-4", SourceFID: 4, Match: "exact_address_geometry", IoU: .9, Architect: "И. Иванов"},
	}}
	raw, e := json.Marshal(sidecar)
	if e != nil {
		t.Fatal(e)
	}
	h := filepath.Join(dir, "hoith.json")
	if e = os.WriteFile(h, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = BuildMetroPack(PackBuildOptions{City: "msk", Input: input, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z", HOITH: h}); e != nil {
		t.Fatal(e)
	}
	index := filepath.Join(dir, "msk-architects.json")
	if e = BuildArchitectIndex(dir, "msk", index); e != nil {
		t.Fatal(e)
	}
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	result, e := m.ArchitectWorks("msk", " ИВАН  ИВАНОВ ")
	if e != nil || len(result.Works) != 2 || result.IdentityStatus != "unresolved_source_label" || result.BiographyStatus != "unavailable" {
		t.Fatal(result, e)
	}
	for i, h := range result.Works {
		if *h.Architect != "Иван Иванов" || h.ResearchInfo["architect"].IsVerified() || h.CityID != "msk" || *h.Years != []string{"1900", "1920"}[i] {
			t.Fatal(h)
		}
	}
	for q, count := range map[string]int{"Иванов": 0, "Пётр Петров": 0, "И. Иванов": 1, "Иван Иванов, Пётр Петров": 1} {
		got, e := m.ArchitectWorks("msk", q)
		if e != nil || len(got.Works) != count {
			t.Fatal(q, got, e)
		}
	}
	if got, e := m.ArchitectWorks("samui", "Иван Иванов"); e != nil || len(got.Works) != 0 {
		t.Fatal(got, e)
	}
	var idx architectIndex
	raw, e = os.ReadFile(index)
	if e != nil || json.Unmarshal(raw, &idx) != nil {
		t.Fatal(e)
	}
	idx.ManifestSHA256 = "incorrect"
	raw, e = json.Marshal(idx)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(index, raw, 0600); e != nil {
		t.Fatal(e)
	}
	m2, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m2.Close()
	if e = m2.EnableMetropolises(dir); e != nil || !m2.CityAvailable("msk") {
		t.Fatal(e)
	}
	if _, e = m2.ArchitectWorks("msk", "Иван Иванов"); e == nil {
		t.Fatal("stale index served")
	}
	if _, ok := m2.Feature("msk", "msk-osm-way-1"); !ok {
		t.Fatal("stale optional index disabled city")
	}
}

package citymap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeMetroSidecar(t *testing.T, dir, name string, data any) string {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMoscowHistoricalPackRoundTrip(t *testing.T) {
	dir := t.TempDir()
	const snapshot = "2026-12-26T00:00:00Z"
	input := writeMetroSynthetic(t, dir, "msk", 2)
	digest, err := fileDigest(input)
	if err != nil {
		t.Fatal(err)
	}
	row := hoithRow{FeatureID: "msk-osm-way-1", SourceFID: 17, Match: "exact_address_geometry", IoU: 0.91,
		Name: "Historical Theatre", Address: "Former Street", Architect: "Architect One", Years: "1910", Precision: "approximate_or_sentinel"}
	source := hoithSidecar{Version: 1, City: "msk", Source: "how-old-is-this.house", SourceURL: "https://kontikimaps.ru/how-old/cities250/datasets/",
		License: "ODbL-1.0", Attribution: "Fixture publisher", DatasetSnapshot: snapshot, FootprintsSHA256: digest.SHA256}
	options := PackBuildOptions{City: "msk", Input: input, OutputDir: dir, Snapshot: snapshot}
	// An ambiguous match must leave the destination available for a corrected import.
	source.Records = []hoithRow{row, row}
	options.HOITH = writeMetroSidecar(t, dir, "history.json", source)
	if err := BuildMetroPack(options); err == nil {
		t.Fatal("duplicate historical link accepted")
	}
	source.Records = []hoithRow{row}
	writeMetroSidecar(t, dir, "history.json", source)
	if err := BuildMetroPack(options); err != nil {
		t.Fatal(err)
	}
	m, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	detail, ok := m.Detail("msk", row.FeatureID)
	if !ok || detail.Name != "Duplicate" || detail.Address != "Street 0000001" || detail.Info["imported_name"].Value != row.Name ||
		detail.Info["imported_address"].Value != row.Address || detail.Info["architect"].Value != row.Architect {
		t.Fatalf("canonical and historical identity: %+v", detail)
	}
	year := detail.Info["years"]
	if year.Value != row.Years || year.Precision != row.Precision || year.IsVerified() || year.Confidence != "source_reported" ||
		year.Source.SourceID != "17" || year.Source.License != source.License || year.Source.Snapshot != snapshot {
		t.Fatalf("historical year and source: %+v", year)
	}
}

func TestBangkokLandmarksKeepSiteFactsSeparate(t *testing.T) {
	dir := t.TempDir()
	const snapshot = "2026-12-26T00:00:00Z"
	input := writeMetroSynthetic(t, dir, "bangkok", 2)
	digest, err := fileDigest(input)
	if err != nil {
		t.Fatal(err)
	}
	claim := func(value string) landmarkClaim {
		return landmarkClaim{Value: json.RawMessage(value), SourceURL: "https://example.org/archive", Publisher: "City archive"}
	}
	building := landmarkCard{ID: "hall", NameEN: "Old Hall", NameTH: "ศาลา", Scope: "building", RelatedFootprintID: "bangkok-osm-way-1",
		LinkSemantics: "mapped physical building", Claims: map[string]landmarkClaim{
			"construction_start": claim("1935"), "construction_completion": claim("1939"), "architect": claim(`"Architect One"`),
			"current_use": claim(`"Museum"`), "original_use": claim(`"Post office"`),
		}}
	site := landmarkCard{ID: "cafe", NameEN: "Fixture Cafe", Scope: "organization", RelatedFootprintID: "bangkok-osm-way-2",
		Claims: map[string]landmarkClaim{"current_use": claim(`"Cafe"`), "construction_completion": claim("1972")}}
	poi := osmPOI{SourceID: "node/123", SourceVersion: 2, Lat: 13.730025, Lon: 100.480125, Name: site.NameEN, Aliases: []string{"Duplicate"}, Kind: "amenity:cafe"}
	osm := osmSidecar{Version: 1, City: "bangkok", MaskID: "osm:bangkok:historic-river-core", License: "ODbL-1.0",
		Snapshot: snapshot, BuildingsSHA256: digest.SHA256, BuildingCount: 2, POIs: []osmPOI{poi}}
	options := PackBuildOptions{City: "bangkok", Input: input, OutputDir: dir, Snapshot: snapshot,
		Landmarks: writeMetroSidecar(t, dir, "landmarks.json", landmarkSidecar{Version: 1, City: "bangkok", Cards: []landmarkCard{building, site}}),
		OSM:       writeMetroSidecar(t, dir, "places.json", osm)}
	if err := BuildMetroPack(options); err != nil {
		t.Fatal(err)
	}
	m, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	hall, ok := m.Detail("bangkok", building.RelatedFootprintID)
	if !ok || hall.Info["years"].Value != "1935–1939" || hall.Info["years"].IsVerified() ||
		hall.Info["purpose"].Value != "Museum" || hall.Info["original_purpose"].Value != "Post office" || len(hall.SiteInfo) != 0 {
		t.Fatalf("building facts: %+v", hall)
	}
	cafe, ok := m.Detail("bangkok", site.RelatedFootprintID)
	if !ok || cafe.SiteScope != "organization" || cafe.SiteInfo["purpose"].Value != "Cafe" || cafe.SiteInfo["name"].Value != site.NameEN ||
		cafe.Info["years"].Value != "" || cafe.SiteInfo["years"].Value != "" || cafe.Info["purpose"].Value != "" || cafe.SiteSourceID != poi.SourceID {
		t.Fatalf("site facts: %+v", cafe)
	}
	_, total, _ := m.HouseFeed("bangkok", 0, 20)
	if total != 1 {
		t.Fatalf("building catalogue contains %d buildings, want 1", total)
	}
}

package citymap

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

const reviewedTempleID = "msk-osm-way-49494822"
const reviewedMuseumID = "msk-osm-relation-5371132"
const reviewedPalatyID = "msk-osm-way-52475408"

func openReviewedFixture(t *testing.T) *Map {
	t.Helper()
	t.Setenv("MAP_CANONICAL_FACTS_ENABLED", "true")
	const snapshot = "2026-12-29T00:11:00Z"
	dir := t.TempDir()
	input := "testdata/msk_reviewed_footprints.json"
	digest, err := fileDigest(input)
	if err != nil {
		t.Fatal(err)
	}
	side := hoithSidecar{Version: 1, City: "msk", Source: "how-old-is-this.house", SourceURL: "https://kontikimaps.ru/how-old/cities250/datasets/",
		License: "ODbL-1.0", Attribution: "© how-old-is-this.house, 2024", DatasetSnapshot: "2023-11-18", FootprintsSHA256: digest.SHA256,
		Records: []hoithRow{
			{FeatureID: reviewedTempleID, SourceFID: 3043274, Match: "exact_address_geometry", IoU: .753631, Address: "Международная улица, дом 10, строение 2", Years: "1917", Precision: "approximate_or_sentinel"},
			{FeatureID: reviewedMuseumID, SourceFID: 3029046, Match: "exact_address_geometry", IoU: .85019, Address: "Никитский бульвар, дом 7А", Years: "XVIII - XIX вв.", Style: "ампир", Precision: "approximate_or_sentinel"},
			{FeatureID: reviewedPalatyID, SourceFID: 3017488, Match: "exact_address_geometry", IoU: .757254, Address: "улица Кузнецкий Мост, дом 17, строение 2", Name: "Палаты Тверского подворья", Years: "XVII в.", Precision: "approximate_or_sentinel"},
		}}
	if err = BuildMetroPack(PackBuildOptions{City: "msk", Input: input, OutputDir: dir, Snapshot: snapshot, HOITH: writeMetroSidecar(t, dir, "history.json", side)}); err != nil {
		t.Fatal(err)
	}
	m, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	if err = m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	return m
}
func TestMskReviewedClaimsCanonicalProjection(t *testing.T) {
	if !mskReviewedOK || len(mskReviewed.Records) != 4 {
		t.Fatal("invalid embedded reviewed data")
	}
	m := openReviewedFixture(t)
	temple, ok := m.Detail("msk", reviewedTempleID)
	if !ok {
		t.Fatal("temple missing")
	}
	h := temple.House.(houses.House)
	f := temple.BuildingFacts["years"]
	if f.Value != "1895–1897" || f.Confidence != "verified" || !f.Conflict || temple.Info["years"].Value != "1917" || h.Years == nil || *h.Years != "1917" {
		t.Fatalf("reviewed correction did not retain original conflict: %+v / %+v", f, temple.Info)
	}
	var old, new int
	for _, s := range f.Sources {
		if s.Value == "1917" && !s.IsVerified() && s.Source.License == "ODbL-1.0" {
			old++
		}
		if s.Value == "1895–1897" && s.IsVerified() && s.Evidence == "reviewed_public_facts" && s.Precision == "construction_year_range" &&
			s.CheckedAt == "2026-12-30" && s.Source.License == "" && s.Source.Title != "" && strings.HasPrefix(s.Source.SourceID, mskReviewedVersion+"/") {
			new++
		}
	}
	if old != 1 || new != 2 || temple.BuildingFacts["purpose"].Value != "Православный храм" || temple.BuildingFacts["architect"].Value != "А. П. Попов" {
		t.Fatalf("sources, purpose or architect incorrect: %+v %+v", f, temple.BuildingFacts)
	}
	raw, _ := m.Feature("msk", reviewedTempleID)
	if raw.Properties.Reported["years"].Value != "1917" || raw.Properties.Reported["purpose"].Value != "" {
		t.Fatal("immutable pack mutated", raw.Properties.Reported)
	}
	museum, _ := m.Detail("msk", reviewedMuseumID)
	palaty, _ := m.Detail("msk", reviewedPalatyID)
	for _, tc := range []struct {
		d                Detail
		years, precision string
	}{
		{museum, "XVIII - XIX вв.", "multi_period_centuries"},
		{palaty, "XVII в.", "second_half_century"},
	} {
		x := tc.d.BuildingFacts["years"]
		if x.Value != tc.years || x.Confidence != "verified" || x.Conflict || len(x.Sources) != 3 || x.Sources[0].Precision != tc.precision || tc.d.BuildingFacts["architect"].Confidence != "unknown" {
			t.Fatal("refinement created a false conflict or invented architect", tc.d.ID, x)
		}
	}
	if museum.BuildingFacts["purpose"].Value != "Мемориальный музей и научная библиотека" || palaty.BuildingFacts["purpose"].Confidence != "unknown" || palaty.BuildingFacts["purpose"].Value != "" {
		t.Fatal("unknown current use promoted / museum purpose lost")
	}
	if other, ok := m.Detail("msk", "msk-osm-way-9999999999"); !ok || other.BuildingFacts["years"].Confidence != "unknown" {
		t.Fatal("nearby wrong contour inherited claim", other)
	}
	if _, ok := m.Detail("bangkok", reviewedTempleID); ok {
		t.Fatal("wrong city resolved")
	}
	if lookup, ok := m.Lookup("msk", temple.Address); !ok || !reflect.DeepEqual(lookup.BuildingFacts, temple.BuildingFacts) {
		t.Fatal("lookup divergence", lookup)
	}
	cards, total, _ := m.HouseFeed("msk", 0, 100)
	if total != 3 || len(cards) != 3 {
		t.Fatal("reviewed overlay changed list membership", total)
	}
	for _, c := range cards {
		d, _ := m.Detail("msk", c.FeatureID)
		if !reflect.DeepEqual(d.BuildingFacts, c.BuildingFacts) {
			t.Fatal("feed divergence", c.FeatureID)
		}
	}
	nearby, err := m.Nearby("msk", reviewedTempleID, nil)
	if err != nil || !reflect.DeepEqual(nearby.House.BuildingFacts, temple.BuildingFacts) {
		t.Fatal("nearby origin divergence", err)
	}
	t.Setenv("MAP_CANONICAL_FACTS_ENABLED", "false")
	legacy, _ := m.Detail("msk", reviewedTempleID)
	if legacy.BuildingFacts != nil || legacy.Info["years"].Value != "1917" {
		t.Fatal("kill switch did not keep legacy projection", legacy)
	}
}

func TestMskReviewedClaimsIdentityFailClosed(t *testing.T) {
	m := openReviewedFixture(t)
	d, _ := m.Detail("msk", reviewedTempleID)
	f, _ := m.Feature("msk", reviewedTempleID)
	var rec mskReviewedRecord
	for _, r := range mskReviewed.Records {
		if r.FeatureID == reviewedTempleID {
			rec = r
		}
	}
	if !rec.matches(d, f) {
		t.Fatal("exact original identity rejected")
	}
	for _, tc := range []struct {
		name string
		edit func(*Detail, *Feature)
	}{
		{"wrong city", func(d *Detail, f *Feature) { d.City = "bangkok" }},
		{"wrong id", func(d *Detail, f *Feature) { d.ID = "msk-osm-way-1" }},
		{"wrong feature id", func(d *Detail, f *Feature) { f.ID = "msk-osm-way-2" }},
		{"wrong address", func(d *Detail, f *Feature) { f.Properties.Address = "Международная улица, 10 с3" }},
		{"wrong source URL", func(d *Detail, f *Feature) { f.Properties.SourceURL = "https://www.openstreetmap.org/way/1" }},
		{"wrong original name", func(d *Detail, f *Feature) { f.Properties.Name = "Другой храм" }},
		{"wrong geometry", func(d *Detail, f *Feature) {
			f.Geometry.Coordinates = json.RawMessage(`[[[37.68,55.74],[37.681,55.74],[37.681,55.741],[37.68,55.74]]]`)
		}},
		{"detached center", func(d *Detail, f *Feature) { d.Lon += .00001 }},
		{"site scope", func(d *Detail, f *Feature) { d.ResearchScope = "site" }},
		{"site info", func(d *Detail, f *Feature) { d.SiteInfo = map[string]Fact{"name": {Value: "Other tenant"}} }},
		{"site identity", func(d *Detail, f *Feature) { f.Properties.SiteScope = "organization" }},
		{"wrong house", func(d *Detail, f *Feature) { d.House = houses.House{CityID: "msk", FeatureID: "msk-osm-way-1"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyD, copyF := d, *f
			tc.edit(&copyD, &copyF)
			if rec.matches(copyD, &copyF) {
				t.Fatal("unsafe identity accepted")
			}
		})
	}
	input, err := os.ReadFile("testdata/msk_reviewed_footprints.json")
	if err != nil {
		t.Fatal(err)
	}
	// Change both occurrences of the first/closed ring point, keeping it valid.
	changed := strings.ReplaceAll(string(input), "37.6829355", "37.6829356")
	dir := t.TempDir()
	path := filepath.Join(dir, "changed.geojson")
	if err = os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if err = BuildMetroPack(PackBuildOptions{City: "msk", Input: path, OutputDir: dir, Snapshot: "2026-12-29T00:11:00Z"}); err != nil {
		t.Fatal(err)
	}
	changedMap, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer changedMap.Close()
	if err = changedMap.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	got, ok := changedMap.Detail("msk", reviewedTempleID)
	if !ok || got.BuildingFacts["years"].Confidence != "unknown" {
		t.Fatal("changed disk geometry inherited claim", got)
	}
}
func TestMskReviewedClaimsSinglePublisherAndInvalidManifest(t *testing.T) {
	data, ok := loadMskReviewedFacts(mskReviewedBytes)
	if !ok {
		t.Fatal("valid manifest rejected")
	}
	r := data.Records[0]
	r.Claims = []mskReviewedClaim{{Field: "years", Value: "1895–1897", Precision: "construction_year_range", Sources: []string{"temple_fhu", "temple_diocese"}}}
	f := houses.BuildBuildingFacts(data.observations(r))["years"]
	if f.Confidence != "source_reported" || len(f.Sources) != 2 || f.Sources[0].IsVerified() {
		t.Fatal("same publisher counted as independent", f)
	}
	for _, tc := range []string{
		strings.Replace(string(mskReviewedBytes), `"scope": "building"`, `"scope": "site"`, 1),
		strings.Replace(string(mskReviewedBytes), `"feature_id": "msk-osm-way-49494822"`, `"feature_id": "msk-osm-way-1"`, 1),
		strings.Replace(string(mskReviewedBytes), `"license": null`, `"license": "CC BY"`, 1),
	} {
		if _, ok := loadMskReviewedFacts([]byte(tc)); ok {
			t.Fatal("malformed scope/id/license accepted")
		}
	}
}
func TestMskReviewedClaimsNoResearchJournalOrNightMetric(t *testing.T) {
	m := openReviewedFixture(t)
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "false")
	calls := make(chan struct{}, 1)
	dir := t.TempDir()
	if err := m.EnableFullResearch(dir, 5, 2, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		calls <- struct{}{}
		return ResearchResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	r := m.research
	r.mu.Lock()
	r.db.NightStoppedReason = "source_policy_denied"
	r.db.NightAttempts = map[string]NightAttempt{nightKey("msk", reviewedTempleID, "strict"): {City: "msk", FeatureID: reviewedTempleID, Kind: "strict", Reserved: 4000, Status: "failed", Reason: "source_policy_denied", StartedAt: time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC)}}
	if err := r.save(); err != nil {
		r.mu.Unlock()
		t.Fatal(err)
	}
	beforeRev := r.revision
	r.mu.Unlock()
	before, err := os.ReadFile(r.filename)
	if err != nil {
		t.Fatal(err)
	}
	progress := m.NightProgress()
	for i := 0; i < 2; i++ {
		d, _ := m.Detail("msk", reviewedTempleID)
		if d.BuildingFacts["years"].Value != "1895–1897" || d.Status == "researching" {
			t.Fatal(d)
		}
		m.HouseFeed("msk", 0, 100)
		m.Lookup("msk", d.Address)
	}
	after, err := os.ReadFile(r.filename)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || !reflect.DeepEqual(progress, m.NightProgress()) || r.revision != beforeRev || len(calls) != 0 || len(r.db.Records) != 0 || len(m.additionalFeed("msk")) != 0 {
		t.Fatal("read-only correction affected journal, model calls, night accounting or shared feed")
	}
}

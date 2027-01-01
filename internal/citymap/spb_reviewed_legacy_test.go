package citymap

import (
	"encoding/json"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

// Exact source record from the immutable 2026-12-29 SPb map pack.
const singerRawFixture = `{"type":"Feature","id":"spb-osm-way-102305449","geometry":{"type":"Polygon","coordinates":[[[30.3255371,59.9356595],[30.3257789,59.9356294],[30.3258187,59.9356244],[30.326015,59.9356],[30.3260341,59.9356002],[30.3260421,59.9356028],[30.3260502,59.9356053],[30.3260588,59.9356139],[30.3262228,59.936019],[30.3262439,59.9360713],[30.3257479,59.9361265],[30.3257171,59.9360491],[30.3256971,59.9360073],[30.325664,59.9360113],[30.3256332,59.9359468],[30.3256665,59.9359434],[30.3256019,59.9358017],[30.3255371,59.9356595]]]},"properties":{"source":"OpenStreetMap","source_id":"way/102305449","source_url":"https://www.openstreetmap.org/way/102305449","source_version":12,"name":"Дом Зингера","address":"28, Невский проспект, 191186","tags":{"wikidata":"Q737377"}}}`

func singerFixture(t *testing.T) freeInputFeature {
	t.Helper()
	var raw freeInputFeature
	if err := json.Unmarshal([]byte(singerRawFixture), &raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestReviewedSingerBindingFailsClosed(t *testing.T) {
	index, err := houses.Load()
	if err != nil {
		t.Fatal(err)
	}
	h, ok := index.ByID(singerLegacyID)
	if !ok || !singerLegacyMatches(h) || singerLegacyMatches(houses.House{}) {
		t.Fatal("reviewed legacy identity missing or broad")
	}
	for _, tc := range []struct {
		name   string
		change func(*freeInputFeature)
	}{
		{"different way", func(r *freeInputFeature) { r.ID = "spb-osm-way-102305450" }},
		{"wrong source", func(r *freeInputFeature) { r.Properties.Source = "other" }},
		{"wrong URL", func(r *freeInputFeature) { r.Properties.SourceURL = "https://www.openstreetmap.org/way/102305450" }},
		{"neighbor address", func(r *freeInputFeature) { r.Properties.Address = "30, Невский проспект, 191186" }},
		{"other name", func(r *freeInputFeature) { r.Properties.Name = "Здание" }},
		{"conflicting explicit link", func(r *freeInputFeature) { r.Properties.LegacyID = "not-a-house" }},
		{"wrong source id", func(r *freeInputFeature) { r.Properties.SourceID = json.RawMessage(`"way/102305450"`) }},
		{"wrong version", func(r *freeInputFeature) { r.Properties.SourceVersion = json.RawMessage(`13`) }},
		{"wrong Wikidata", func(r *freeInputFeature) { r.Properties.Tags = json.RawMessage(`{"wikidata":"Q1"}`) }},
		{"malformed binding", func(r *freeInputFeature) { r.Properties.SourceVersion = json.RawMessage(`"12"`) }},
		{"point", func(r *freeInputFeature) {
			r.Geometry.Type = "Point"
			r.Geometry.Coordinates = json.RawMessage(`[30.32587,59.935859]`)
		}},
		{"changed contour", func(r *freeInputFeature) {
			r.Geometry.Coordinates = json.RawMessage(`[[[30.3257,59.9357],[30.326,59.9357],[30.326,59.936],[30.3257,59.936],[30.3257,59.9357]]]`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := singerFixture(t)
			tc.change(&raw)
			if raw.reviewedSingerLegacyID() != "" {
				t.Fatal("accepted changed identity")
			}
			f := raw.Feature
			f.Properties = raw.Properties.Properties
			c := cityList[0]
			if err := acceptFeature(&f, &c, newIndex(), index, raw.reviewedSingerLegacyID()); err != nil {
				t.Fatal(err)
			}
			if f.house != nil || f.Properties.HasInfo || f.Properties.LegacyID != "" {
				t.Fatal("attached facts to changed source")
			}
		})
	}
	raw := singerFixture(t)
	if raw.reviewedSingerLegacyID() != singerLegacyID {
		t.Fatal("exact source rejected")
	}
}

func TestReviewedSingerRealMapPack(t *testing.T) {
	index, err := houses.Load()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	assembleFreeSPB(t, "../../map-data", dir)
	m, err := Load(dir, index, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	f, ok := m.Feature("spb", singerFeatureID)
	if !ok || f.Properties.LegacyID != singerLegacyID || !f.Properties.HasInfo {
		t.Fatalf("exact real polygon is not linked: %+v", f)
	}
	geometry, ok := freeOriginalGeometry(m.indexes["spb"], f)
	if !ok {
		t.Fatal("missing original spooled geometry")
	}
	probe := *f
	probe.Geometry = geometry
	if !probe.includes(30.32587, 59.935859) {
		t.Fatal("legacy point outside the original polygon")
	}
	d, ok := m.Detail("spb", singerFeatureID)
	h, known := d.House.(houses.House)
	if !ok || d.Status != "known" || !known || !singerLegacyMatches(h) ||
		h.Years == nil || *h.Years != "1902-1904" ||
		h.Architect == nil || *h.Architect != "Сюзор П. Ю." ||
		h.Style == nil || *h.Style != "Модерн" || h.Photo == nil ||
		h.Photo.Author == "" || h.Photo.License == "" {
		t.Fatalf("lost existing legacy card or credited photo: %+v", d)
	}
	if _, exists := m.Feature("spb", "spb-legacy-"+singerLegacyID); exists {
		t.Fatal("duplicate legacy map pin")
	}
	for id, other := range m.indexes["spb"].features {
		if id != singerFeatureID && other.house != nil && other.house.ID() == singerLegacyID {
			t.Fatalf("duplicate linked contour: %s", id)
		}
	}
	v := m.Features("spb", Bounds{30.3254, 59.9354, 30.3264, 59.9363}, 19)
	found := false
	for _, item := range v.Features {
		if item.ID == singerFeatureID {
			found = item.Properties.HasMeaningfulInfo != nil && *item.Properties.HasMeaningfulInfo
		}
	}
	if !found {
		t.Fatal("linked exact viewport feature not marked as substantive")
	}
}

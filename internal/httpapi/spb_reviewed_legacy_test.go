package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestReviewedSingerMapCardMatchesLegacyCard(t *testing.T) {
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	const snapshot = `{"type":"FeatureCollection","features":[{"type":"Feature","id":"spb-osm-way-102305449","geometry":{"type":"Polygon","coordinates":[[[30.3255371,59.9356595],[30.3257789,59.9356294],[30.3258187,59.9356244],[30.326015,59.9356],[30.3260341,59.9356002],[30.3260421,59.9356028],[30.3260502,59.9356053],[30.3260588,59.9356139],[30.3262228,59.936019],[30.3262439,59.9360713],[30.3257479,59.9361265],[30.3257171,59.9360491],[30.3256971,59.9360073],[30.325664,59.9360113],[30.3256332,59.9359468],[30.3256665,59.9359434],[30.3256019,59.9358017],[30.3255371,59.9356595]]]},"properties":{"source":"OpenStreetMap","source_id":"way/102305449","source_url":"https://www.openstreetmap.org/way/102305449","source_version":12,"name":"Дом Зингера","address":"28, Невский проспект, 191186","tags":{"wikidata":"Q737377"}}}]}`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "spb.geojson"), []byte(snapshot), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load(dir, index, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	fake := &fakeIllustrator{}
	app := New(index, fake, nil, nil, "", nil, m)
	r := request(app, "GET", "/v1/feature/spb-osm-way-102305449?city=spb", "")
	var detail struct {
		ID            string                         `json:"id"`
		City          string                         `json:"city"`
		Status        string                         `json:"status"`
		House         houses.House                   `json:"house"`
		BuildingFacts map[string]houses.BuildingFact `json:"building_facts"`
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &detail) != nil ||
		detail.ID != "spb-osm-way-102305449" || detail.City != "spb" || detail.Status != "known" {
		t.Fatal(r.Code, r.Body)
	}
	legacyResponse := request(app, "GET", "/v1/house?address=Невский%20проспект%2028", "")
	var legacy houses.House
	if legacyResponse.Code != 200 || json.Unmarshal(legacyResponse.Body.Bytes(), &legacy) != nil {
		t.Fatal(legacyResponse.Code, legacyResponse.Body)
	}
	h := detail.House
	if h.ID() != "7fd8c1b7e10cc830" || h.ID() != legacy.ID() ||
		h.Years == nil || *h.Years != "1902-1904" ||
		h.Photo == nil || !reflect.DeepEqual(h.Photo, legacy.Photo) ||
		h.Photo.Page == "" || h.Photo.Author == "" || h.Photo.License == "" ||
		h.Illustration == "" || h.Illustration != legacy.Illustration ||
		!strings.Contains(h.Illustration, h.ID()) ||
		!reflect.DeepEqual(detail.BuildingFacts, legacy.BuildingFacts) {
		t.Fatalf("map and existing legacy facts/media differ: map=%+v legacy=%+v", h, legacy)
	}
	if fake.calls != 0 || fake.started != 0 {
		t.Fatal("read touched illustration provider")
	}
}

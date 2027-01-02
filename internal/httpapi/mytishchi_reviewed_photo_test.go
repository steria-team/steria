package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestMytishchiReviewedPhotoHTTP(t *testing.T) {
	proxy := newPhotoProxy(nil)
	if _, e := proxy.fetch(context.Background(), &houses.Photo{LocalAsset: "../bad"}); e == nil {
		t.Fatal("invalid local photo fetched")
	}
	dir := t.TempDir()
	input := writeFixture(t, dir, "moscow.json", `{"type":"FeatureCollection","features":[{"type":"Feature","id":"msk-osm-way-1","geometry":{"type":"Polygon","coordinates":[[[37.61,55.75],[37.6101,55.75],[37.6101,55.7501],[37.61,55.7501],[37.61,55.75]]]},"properties":{"address":"улица Мира, 10","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}}]}`)
	for _, o := range []citymap.PackBuildOptions{
		{City: "msk", Input: input, OutputDir: dir, Snapshot: "2027-01-01T00:04:00Z"},
		{City: "msk", Input: "../../map-data/mytishchi/mytishchi.geojson.gz", OutputDir: filepath.Join(dir, "mytishchi"), Snapshot: "2027-01-01T00:04:00Z", Mytishchi: true},
	} {
		if e := citymap.BuildMetroPack(o); e != nil {
			t.Fatal(e)
		}
	}
	m, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PUBLIC_READ_ONLY_ENABLED", "true")
	t.Setenv("PUBLIC_READ_ONLY_EMERGENCY_OFF", "false")
	visitors := localVisitors(t)
	owner, guest := visitorSession(t, visitors, "owner"), visitorSession(t, visitors, "visitor")
	app := NewOwnerOnlyDefault(nil, nil, nil, nil, "", visitors, m)
	for _, id := range []string{"msk-osm-way-137207963", "msk-osm-way-371905930", "msk-osm-way-49696071", "msk-osm-way-643163581"} {
		var baseline []byte
		for _, token := range []string{owner, guest} {
			r := sessionRequest(app, "GET", "/v1/feature/"+id+"?city=msk", token)
			var d struct {
				House houses.House `json:"house"`
			}
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil || d.House.Photo == nil {
				t.Fatal(id, r.Code, r.Body)
			}
			photo := d.House.Photo
			if photo.VisualScope == "" || photo.CaptureDate == "" || photo.CurrentAppearanceVerified == nil || *photo.CurrentAppearanceVerified || photo.LicenseURL == "" || photo.Author == "" || !strings.HasPrefix(photo.Page, "https://commons.wikimedia.org/wiki/File:") {
				t.Fatal(photo)
			}
			if id == "msk-osm-way-643163581" && !strings.Contains(photo.VisualScope, "строительства") {
				t.Fatal("historical context omitted")
			}
			if strings.Contains(r.Body.String(), "local_asset") {
				t.Fatal("local asset marker leaked")
			}
			r = sessionRequest(app, "GET", photo.URL, token)
			if r.Code != 200 || r.Header().Get("Content-Type") != "image/jpeg" || !strings.Contains(r.Header().Get("Link"), photo.LicenseURL) || !strings.Contains(r.Header().Get("Link"), photo.Page) || !bytes.HasPrefix(r.Body.Bytes(), []byte{0xff, 0xd8}) {
				t.Fatal(id, r.Code, r.Header(), r.Body.Len())
			}
			if baseline == nil {
				baseline = append([]byte(nil), r.Body.Bytes()...)
			} else if !bytes.Equal(baseline, r.Body.Bytes()) {
				t.Fatal("guest image differs")
			}
			if r := sessionRequest(app, http.MethodPost, photo.URL, guest); r.Code == 200 || r.Code == 202 {
				t.Fatal("guest can mutate photo", r.Code)
			}
		}
	}
	if r := sessionRequest(app, "GET", "/v1/photo/0123456789abcdef", guest); r.Code != 404 {
		t.Fatal(r.Code)
	}
}

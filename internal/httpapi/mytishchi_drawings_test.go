package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/aiauto"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type mytishchiDrawingAPI struct {
	approximateAPIFake
	approximate pictures.Picture
}

func (a *mytishchiDrawingAPI) ApproximateCapability(h houses.House) (bool, bool, string) {
	available, _, reason := a.approximateAPIFake.ApproximateCapability(h)
	return available, a.approximate.Status == pictures.Ready, reason
}

func (a *mytishchiDrawingAPI) LookApproximate(h houses.House) (pictures.Picture, error) {
	if !h.ApproximateIdentity {
		return pictures.Picture{Status: pictures.Unknown}, nil
	}
	return a.approximate, nil
}

func mytishchiDrawingHTTPMap(t *testing.T) *citymap.Map {
	t.Helper()
	dir := t.TempDir()
	for _, local := range []bool{false, true} {
		out, address, id, lon, lat := dir, "улица Мира, 10", 1, 37.61, 55.75
		if local {
			out, address, id, lon, lat = filepath.Join(dir, "mytishchi"), "Мытищи, улица Мира, 10", 2, 37.73, 55.91
		}
		data := fmt.Sprintf(`{"type":"FeatureCollection","features":[{"type":"Feature","id":"msk-osm-way-%d","geometry":{"type":"Polygon","coordinates":[[[%f,%f],[%f,%f],[%f,%f],[%f,%f],[%f,%f]]]},"properties":{"address":%q,"source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/%d","tags":{"building":"apartments","start_date":"1988"}}}]}`, id, lon, lat, lon+.0001, lat, lon+.0001, lat+.0001, lon, lat+.0001, lon, lat, address, id)
		input := writeFixture(t, dir, fmt.Sprintf("house-%d.geojson", id), data)
		if err := citymap.BuildMetroPack(citymap.PackBuildOptions{City: "msk", Input: input, OutputDir: out, Snapshot: "2027-01-01T00:04:00Z", Mytishchi: local}); err != nil {
			t.Fatal(err)
		}
	}
	m, err := citymap.Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	if err := m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMytishchiDrawingHTTPParityAndOwnerAdmission(t *testing.T) {
	m := mytishchiDrawingHTTPMap(t)
	visitors := localVisitors(t)
	owner, guest := visitorSession(t, visitors, "owner"), visitorSession(t, visitors, "visitor")
	for _, feature := range []string{"msk-osm-way-1", "msk-osm-way-2"} {
		t.Run(feature, func(t *testing.T) {
			a := &mytishchiDrawingAPI{approximateAPIFake: approximateAPIFake{enabled: true, betaIllustrator: betaIllustrator{fakeIllustrator: fakeIllustrator{picture: pictures.Picture{Status: pictures.Absent}}, beta: pictures.Picture{Status: pictures.Absent}}}, approximate: pictures.Picture{Status: pictures.Absent}}
			app := NewOwnerOnlyDefault(nil, a, nil, nil, "", visitors, m)
			r := sessionRequest(app, "GET", "/v1/feature/"+feature+"?city=msk&accuracy=expanded", owner)
			var d struct {
				House houses.House `json:"house"`
			}
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil {
				t.Fatal(r.Code, r.Body)
			}
			h := d.House
			if h.CityID != "msk" || h.FeatureID != feature || h.Photo != nil || h.IllustrationApproximateAvailable == nil || !*h.IllustrationApproximateAvailable || h.IllustrationApproximateReason != "" {
				t.Fatal("wrong card capabilities", h)
			}
			if feature == "msk-osm-way-2" && (h.DistrictID != "mytishchi" || !strings.HasPrefix(h.Address, "Мытищи, ")) {
				t.Fatal("Mytishchi identity changed", h)
			}
			paths := []string{h.Illustration, h.IllustrationBeta, h.IllustrationApproximate}
			for _, path := range paths {
				if !strings.Contains(path, "city=msk") || !strings.Contains(path, "feature_id="+feature) {
					t.Fatal("missing exact identity", path)
				}
				for _, token := range []string{owner, guest} {
					want := 204
					if token == guest {
						want = 404
					}
					if r := paidIntentRequest(app, "GET", path, token, ""); r.Code != want {
						t.Fatal(path, r.Code, r.Body)
					}
				}
				if r := paidIntentRequest(app, "POST", path, "", explicitPaidIntent); r.Code != 401 {
					t.Fatal(path, r.Code)
				}
				if r := paidIntentRequest(app, "POST", path, guest, explicitPaidIntent); r.Code != 403 {
					t.Fatal(path, r.Code)
				}
				if r := paidIntentRequest(app, "POST", path, owner, ""); r.Code != 428 {
					t.Fatal(path, r.Code, r.Body)
				}
				wrong := strings.Replace(path, "feature_id="+feature, "feature_id=msk-osm-way-999", 1)
				if r := paidIntentRequest(app, "POST", wrong, owner, explicitPaidIntent); r.Code != 404 {
					t.Fatal("identity mismatch accepted", wrong, r.Code)
				}
			}
			if a.pairStarts != 0 || a.betaStarts != 0 || a.started != 0 || a.starts != 0 {
				t.Fatal("read, guest or unconfirmed action dispatched work")
			}
			for _, path := range paths {
				if r := paidIntentRequest(app, "POST", path, owner, explicitPaidIntent); r.Code != 202 {
					t.Fatal(path, r.Code, r.Body)
				}
			}
			if a.pairStarts != 1 || a.betaStarts != 1 || a.starts != 1 {
				t.Fatal("explicit modes not admitted", a.pairStarts, a.betaStarts, a.starts)
			}
			a.picture = pictures.Picture{Status: pictures.Ready, File: []byte("fixture jpeg")}
			a.beta, a.approximate = a.picture, a.picture
			for _, path := range paths {
				for _, method := range []string{http.MethodGet, http.MethodHead} {
					if r := paidIntentRequest(app, method, path, guest, ""); r.Code != 200 {
						t.Fatal("guest cannot read stored drawing", method, path, r.Code, r.Body)
					}
				}
			}
			if a.pairStarts != 1 || a.betaStarts != 1 || a.starts != 1 {
				t.Fatal("cached guest read dispatched work")
			}
		})
	}
}

func TestMytishchiAutomaticSketchOnlyOnFreshOwnerCardEntry(t *testing.T) {
	for _, previous := range []string{"", "completed", "failed", "unknown"} {
		t.Run("prior "+previous, func(t *testing.T) {
			m := mytishchiDrawingHTTPMap(t)
			journal := t.TempDir()
			g, err := aiauto.Open(journal, true, true)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { g.Close() })
			m.SetAutoAIGuard(g)
			if err := m.EnableUnifiedResearch(journal, 5, 100, 600000, true, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
				t.Error("cached source year must prevent paid fact lookup")
				return citymap.ResearchResult{}, nil
			}); err != nil {
				t.Fatal(err)
			}
			const id = "msk-osm-way-2"
			if previous != "" {
				if err := g.ReserveIntent("msk", id, "image", aiauto.JobMilliRub, g.Intent()); err != nil {
					t.Fatal(err)
				}
				if err := g.Finish("msk", id, "image", previous); err != nil {
					t.Fatal(err)
				}
			}
			visitors := localVisitors(t)
			owner, guest := visitorSession(t, visitors, "owner"), visitorSession(t, visitors, "visitor")
			fake := &cardImageMock{g: g}
			app := NewOwnerOnlyDefault(nil, fake, nil, nil, "", visitors, m)
			base := "/v1/building-research/" + id
			get, entry := base+"?city=msk&accuracy=expanded", base+"/entry?city=msk&accuracy=expanded"
			for _, path := range []string{get, get, base + "?city=msk&accuracy=strict", "/v1/feature/" + id + "?city=msk"} {
				for _, token := range []string{owner, guest} {
					if r := paidIntentRequest(app, "GET", path, token, ""); r.Code != 200 {
						t.Fatal(path, r.Code, r.Body)
					}
				}
			}
			if r := paidIntentRequest(app, "POST", entry, guest, "card-open"); r.Code != 403 {
				t.Fatal(r.Code, r.Body)
			}
			if r := paidIntentRequest(app, "POST", entry, owner, ""); r.Code != 428 {
				t.Fatal(r.Code, r.Body)
			}
			if fake.calls.Load() != 0 {
				t.Fatal("read/restore/guest dispatched automatic image")
			}
			before, err := g.Status()
			if err != nil || previous == "" && before.ReservedMilliRub != 0 {
				t.Fatal(before, err)
			}
			if r := paidIntentRequest(app, "POST", entry, owner, "card-open"); r.Code != 200 {
				t.Fatal(r.Code, r.Body)
			}
			wantCalls := int32(1)
			if previous != "" {
				wantCalls = 0
			}
			if fake.calls.Load() != wantCalls {
				t.Fatal("wrong automatic dispatch count", fake.calls.Load(), wantCalls)
			}
			for range 2 {
				if r := paidIntentRequest(app, "GET", get, owner, ""); r.Code != 200 {
					t.Fatal(r.Code, r.Body)
				}
				if r := paidIntentRequest(app, "POST", entry, owner, "card-open"); r.Code != 200 {
					t.Fatal(r.Code, r.Body)
				}
			}
			after, err := g.Status()
			if err != nil || fake.calls.Load() != wantCalls || after.ReservedMilliRub != aiauto.JobMilliRub || after.ImageCount != 1 || after.FactsCount != 0 {
				t.Fatal("automatic reopen replayed or bypassed common reservation", after, fake.calls.Load(), err)
			}
		})
	}
}

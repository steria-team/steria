package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type approximateAPIFake struct {
	betaIllustrator
	starts  int
	enabled bool
}

func (a *approximateAPIFake) ApproximateEnabled() bool { return a.enabled }
func (a *approximateAPIFake) ApproximateCapability(h houses.House) (bool, bool, string) {
	if h.RequiresLicensedPhoto() && !h.ApproximateIdentity {
		return false, false, "unidentified_building"
	}
	return true, false, ""
}
func (a *approximateAPIFake) LookApproximate(h houses.House) (pictures.Picture, error) {
	if h.RequiresLicensedPhoto() && !h.ApproximateIdentity {
		return pictures.Picture{Status: pictures.Unknown}, nil
	}
	return pictures.Picture{Status: pictures.Absent}, nil
}
func (a *approximateAPIFake) StartApproximate(h houses.House, user string, owner bool) (pictures.Picture, error) {
	a.starts++
	return pictures.Picture{Status: pictures.Drawing, Stage: pictures.Queued}, nil
}
func (a *approximateAPIFake) StoryApproximate(h houses.House) (*pictures.Story, error) {
	return &pictures.Story{Approximate: true, Prompt: "approximately", Unique: "not exact", Photos: 0, Sources: []string{"https://example.org/building"}}, nil
}

func TestApproximateHTTPNoAutomaticPairAndSharedQuota(t *testing.T) {
	index, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	visitors, e := auth.New([]auth.Provider{auth.Yandex("fixture", "fixture-secret")}, "https://api.example"+CallbackPath, "https://app.example/", 1, "owner")
	if e != nil {
		t.Fatal(e)
	}
	user := visitorSession(t, visitors, "guest")
	a := &approximateAPIFake{enabled: true, betaIllustrator: betaIllustrator{fakeIllustrator: fakeIllustrator{picture: pictures.Picture{Status: pictures.Absent}}, beta: pictures.Picture{Status: pictures.Absent}}}
	app := New(index, a, nil, nil, "", visitors)
	var h houses.House
	r := request(app, "GET", "/v1/house?address="+url.QueryEscape("Невский 28"), "")
	if e = json.Unmarshal(r.Body.Bytes(), &h); e != nil || h.IllustrationApproximateAvailable == nil || !*h.IllustrationApproximateAvailable || !strings.Contains(h.IllustrationApproximate, "/approximate?v=") {
		t.Fatal(h, e, r.Code)
	}
	if r = request(app, "GET", h.IllustrationApproximate, ""); r.Code != 204 || a.starts != 0 {
		t.Fatal(r.Code, a.starts)
	}
	if r = request(app, "POST", h.IllustrationApproximate, ""); r.Code != 401 || a.starts != 0 {
		t.Fatal(r.Code, a.starts)
	}
	if r = paidIntentRequest(app, "POST", h.IllustrationApproximate, user, explicitPaidIntent); r.Code != 202 || a.starts != 1 || a.pairStarts != 0 || a.betaStarts != 0 {
		t.Fatal(r.Code, a.starts, a.pairStarts, a.betaStarts)
	}
	if r = paidIntentRequest(app, "POST", h.Illustration, user, explicitPaidIntent); r.Code != 429 || a.pairStarts != 0 {
		t.Fatal(r.Code, a.pairStarts)
	}
	if r = request(app, "GET", h.IllustrationApproximateStory, ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"approximate":true`) || !strings.Contains(r.Body.String(), `"photos":0`) {
		t.Fatal(r.Code, r.Body.String())
	}
	// The new mode is signed-in even on a server with legacy anonymous drawings.
	if r = request(New(index, a, nil, nil, "", nil), "POST", h.IllustrationApproximate, ""); r.Code != 401 {
		t.Fatal(r.Code)
	}
}

func TestApproximateExactMapIdentityNoReversePhotoIndex(t *testing.T) {
	dir := metroPacks(t)
	m, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	a := &approximateAPIFake{enabled: true}
	app := New(nil, a, nil, nil, "", nil, m)
	// Same OSM way number and address in two cities are not interchangeable.
	var d citymap.Detail
	r := request(app, http.MethodGet, "/v1/feature/msk-osm-way-1?city=msk", "")
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil {
		t.Fatal(r.Code, r.Body.String())
	}
	var h houses.House
	b, _ := json.Marshal(d.House)
	if json.Unmarshal(b, &h) != nil || h.Photo != nil || h.IllustrationApproximateAvailable == nil || !*h.IllustrationApproximateAvailable {
		t.Fatal(h)
	}
	if _, ok := m.HouseByID(h.ID()); ok {
		t.Fatal("fixture must not rely on photo reverse index")
	}
	if r = request(app, "GET", h.IllustrationApproximate, ""); r.Code != 204 {
		t.Fatal(r.Code, r.Body.String())
	}
	wrong := strings.Replace(h.IllustrationApproximate, "city=msk", "city=bangkok", 1)
	if r = request(app, "GET", wrong, ""); r.Code != 404 {
		t.Fatal(r.Code)
	}
	wrong = strings.Replace(h.IllustrationApproximate, "msk-osm-way-1", "msk-osm-way-2", 1)
	if r = request(app, "GET", wrong, ""); r.Code != 404 {
		t.Fatal(r.Code)
	}
}

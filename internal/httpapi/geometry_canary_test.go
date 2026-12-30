package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type geometryCanaryAPI struct {
	fakeIllustrator
	starts int
}

func (f *geometryCanaryAPI) GeometryCanaryStatus(h houses.House) pictures.GeometryCanaryStatus {
	return pictures.GeometryCanaryStatus{Available: true, Status: "absent", ReservedMilliRub: 110000}
}
func (f *geometryCanaryAPI) LookGeometryCanary(h houses.House) (pictures.Picture, error) {
	return pictures.Picture{Status: pictures.Absent}, nil
}
func (f *geometryCanaryAPI) StartGeometryCanary(h houses.House, user string, owner bool) (pictures.Picture, error) {
	if !owner || user == "" || h.ID() != pictures.GeometryCanaryHouse {
		panic("bad canary auth")
	}
	f.starts++
	return pictures.Picture{Status: pictures.Drawing, Stage: pictures.Queued}, nil
}
func (f *geometryCanaryAPI) StoryGeometryCanary(h houses.House) (*pictures.Story, error) {
	return &pictures.Story{GeometryCanary: true, Outcome: "ready", Photos: 1}, nil
}
func TestGeometryCanaryOwnerOnlyExactRoutes(t *testing.T) {
	visitors := localVisitors(t)
	owner, guest := visitorSession(t, visitors, "owner"), visitorSession(t, visitors, "visitor")
	f := &geometryCanaryAPI{}
	app := New(nil, f, nil, nil, "", visitors)
	base := "/v1/illustration/" + pictures.GeometryCanaryHouse + "/geometry-canary"
	q := "?city=bangkok&feature_id=bangkok-osm-way-231293478"
	for _, suffix := range []string{"", "/status", "/story"} {
		path := base + suffix + q
		if r := request(app, "GET", path, ""); r.Code != 401 {
			t.Fatal(r.Code)
		}
		if r := sessionRequest(app, "GET", path, guest); r.Code != 403 {
			t.Fatal(r.Code)
		}
	}
	if r := request(app, "POST", base+q, ""); r.Code != 401 {
		t.Fatal(r.Code)
	}
	if r := sessionRequest(app, "POST", base+q, guest); r.Code != 403 || f.starts != 0 {
		t.Fatal(r.Code, f.starts)
	}
	if r := sessionRequest(app, "POST", base+"?city=msk&feature_id=bangkok-osm-way-231293478", owner); r.Code != 404 || f.starts != 0 {
		t.Fatal(r.Code, f.starts)
	}
	r := sessionRequest(app, "GET", base+"/status"+q, owner)
	var status pictures.GeometryCanaryStatus
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &status) != nil || status.ReservedMilliRub != 110000 || !status.Available || f.starts != 0 {
		t.Fatal(r.Code, r.Body.String(), f.starts)
	}
	if r = sessionRequest(app, "GET", base+q, owner); r.Code != 204 || f.starts != 0 {
		t.Fatal(r.Code, f.starts)
	}
	if r = sessionRequest(app, "POST", base+q, owner); r.Code != 202 || f.starts != 1 {
		t.Fatal(r.Code, f.starts)
	}
	if r = sessionRequest(app, "GET", base+"/story"+q, owner); r.Code != 200 || !strings.Contains(r.Body.String(), `"geometry_canary":true`) {
		t.Fatal(r.Code, r.Body.String())
	}
	if r = sessionRequest(app, "GET", strings.Replace(base, pictures.GeometryCanaryHouse, "bangkok-1234567890abcdef", 1)+q, owner); r.Code != 404 {
		t.Fatal(r.Code)
	}
}

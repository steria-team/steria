package httpapi

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

func TestLakhtaStudioProfile(t *testing.T) {
	index, err := houses.Load()
	if err != nil {
		t.Fatal(err)
	}
	visitors, err := auth.New([]auth.Provider{auth.Yandex("id", "secret")},
		"https://api.example"+CallbackPath, "https://app.example/", 2, "")
	if err != nil {
		t.Fatal(err)
	}
	// This is the actual bundled snapshot, not a fabricated architect fixture.
	// A valid curated profile remains available without AI or a signed-in visitor.
	handler := New(index, nil, nil, nil, "", visitors)
	var house houses.House
	res := request(handler, "GET", "/v1/house?address="+url.QueryEscape("Лахтинский проспект 2 к3"), "")
	if err := json.Unmarshal(res.Body.Bytes(), &house); err != nil || res.Code != 200 || house.ID() != "ed4da3b9acde8aac" ||
		house.Architect == nil || *house.Architect != "RMJM, Горпроект" {
		t.Fatalf("house: %d %v %+v", res.Code, err, house)
	}
	var works struct {
		Works []houses.House `json:"works"`
	}
	res = request(handler, "GET", "/v1/architect?name=RMJM", "")
	if err := json.Unmarshal(res.Body.Bytes(), &works); err != nil || res.Code != 200 || len(works.Works) != 1 ||
		works.Works[0].ID() != house.ID() {
		t.Fatalf("works: %d %v %+v", res.Code, err, works)
	}
	target := "/v1/architect/biography?name=RMJM"
	var profile pictures.Biography
	res = request(handler, "GET", target, "")
	if err := json.Unmarshal(res.Body.Bytes(), &profile); err != nil || res.Code != 200 ||
		profile.FullName != "RMJM (архитектурное бюро)" || !strings.Contains(profile.Text, "совместно с Горпроектом") ||
		len(profile.Sources) != 4 {
		t.Fatalf("profile: %d %v %+v", res.Code, err, profile)
	}
	// Enabling the generator must not change the curated answer nor start AI.
	fake := &fakeBiographer{now: pictures.Absent}
	generated := New(index, nil, fake, nil, "", visitors)
	for _, method := range []string{"GET", "POST", "POST"} {
		other := request(generated, method, target, "")
		if other.Code != 200 || other.Body.String() != res.Body.String() || fake.started != 0 {
			t.Fatalf("%s: %d %s, %d started", method, other.Code, other.Body, fake.started)
		}
	}
	for _, method := range []string{"GET", "POST", "POST"} {
		got := request(generated, method, "/v1/architect/biography?name="+url.QueryEscape("Горпроект"), "")
		var profile pictures.Biography
		if err := json.Unmarshal(got.Body.Bytes(), &profile); err != nil || got.Code != 200 || profile.FullName != "Горпроект (проектный институт)" || !strings.Contains(profile.Text, "совместно с RMJM") || len(profile.Sources) != 3 || fake.started != 0 {
			t.Fatalf("%s Горпроект: %d %v %+v; started %d", method, got.Code, err, profile, fake.started)
		}
	}
	for _, method := range []string{"GET", "POST"} {
		other := request(generated, method, "/v1/architect/biography?name=NonexistentStudio", "")
		if other.Code != 404 || fake.started != 0 {
			t.Fatalf("unverified studio: %d, %d started", other.Code, fake.started)
		}
	}
}

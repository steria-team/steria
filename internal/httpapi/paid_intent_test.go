package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

func paidIntentRequest(app http.Handler, method, path, token, intent string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if intent != "" {
		r.Header.Set(paidIntentHeader, intent)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w
}

func TestNightOrdinaryLegacyPaidAdmission(t *testing.T) {
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "true")
	original := ordinaryPaidNow
	defer func() { ordinaryPaidNow = original }()
	now := citymap.NightExperimentDeadline().Add(-time.Second)
	ordinaryPaidNow = func() time.Time { return now }
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	visitors, err := auth.New([]auth.Provider{auth.Yandex("fixture", "fixture-secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if err != nil {
		t.Fatal(err)
	}
	owner := visitorSession(t, visitors, "owner")
	visitor := visitorSession(t, visitors, "visitor")
	h, _ := index.Find("Каменноостровский проспект, дом 59")
	p, b := &fakePurposes{status: pictures.Absent}, &fakeBiographer{now: pictures.Absent}
	app := New(index, nil, b, p, "", visitors)
	paths := []string{purposePath + h.ID(), "/v1/architect/biography?name=" + url.QueryEscape("Сюзор П. Ю.")}
	for _, path := range paths {
		if r := paidIntentRequest(app, "GET", path, owner, ""); r.Code != 204 {
			t.Fatal(r.Code, r.Body)
		}
		if r := paidIntentRequest(app, "POST", path, "", explicitPaidIntent); r.Code != 401 {
			t.Fatal(r.Code, r.Body)
		}
		for _, token := range []string{owner, visitor} {
			for _, marker := range []string{"", explicitPaidIntent, "automatic"} {
				r := paidIntentRequest(app, "POST", path, token, marker)
				if r.Code != 429 || !strings.Contains(r.Body.String(), "night_experiment_active") || r.Header().Get("Cache-Control") != "no-store" {
					t.Fatal(r.Code, r.Body)
				}
			}
		}
		if r := paidIntentRequest(app, "OPTIONS", path, "", ""); !strings.Contains(r.Header().Get("Access-Control-Allow-Headers"), paidIntentHeader) {
			t.Fatal("header not allowed", r.Header())
		}
	}
	if p.started != 0 || b.started != 0 {
		t.Fatal("night Start invoked")
	}
	for _, status := range []pictures.Status{pictures.Ready, pictures.Drawing, pictures.Failed, pictures.Unknown} {
		p.status, b.now = status, status
		want := map[pictures.Status]int{pictures.Ready: 200, pictures.Drawing: 202, pictures.Failed: 502, pictures.Unknown: 404}[status]
		for _, path := range paths {
			for _, method := range []string{"GET", "POST"} {
				if r := paidIntentRequest(app, method, path, "", ""); r.Code != want {
					t.Fatal(status, method, r.Code, r.Body)
				}
			}
		}
	}
	p.status, b.now = pictures.Absent, pictures.Absent
	now = citymap.NightExperimentDeadline()
	for _, path := range paths {
		for _, marker := range []string{"", "automatic"} {
			if r := paidIntentRequest(app, "POST", path, owner, marker); r.Code != 428 || !strings.Contains(r.Body.String(), "explicit_intent_required") {
				t.Fatal(r.Code, r.Body)
			}
		}
		if r := paidIntentRequest(app, "POST", path, "", explicitPaidIntent); r.Code != 401 {
			t.Fatal(r.Code, r.Body)
		}
		if r := paidIntentRequest(app, "POST", path, owner, explicitPaidIntent); r.Code != 202 {
			t.Fatal(r.Code, r.Body)
		}
	}
	if p.started != 1 || b.started != 1 {
		t.Fatal("explicit after deadline not admitted exactly once", p.started, b.started)
	}
}

type queuedApproximateAPIFake struct{ approximateAPIFake }

func (f *queuedApproximateAPIFake) LookApproximate(h houses.House) (pictures.Picture, error) {
	return pictures.Picture{Status: pictures.Drawing, Stage: pictures.Queued}, nil
}

func TestNightOrdinaryDrawingHTTPAdmission(t *testing.T) {
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "true")
	original := ordinaryPaidNow
	defer func() { ordinaryPaidNow = original }()
	now := citymap.NightExperimentDeadline().Add(-time.Minute)
	ordinaryPaidNow = func() time.Time { return now }
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	visitors, err := auth.New([]auth.Provider{auth.Yandex("fixture", "fixture-secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if err != nil {
		t.Fatal(err)
	}
	owner := visitorSession(t, visitors, "owner")
	visitor := visitorSession(t, visitors, "visitor")
	h, _ := index.Find("Невский 28")
	base := illustrationPath + h.ID()
	a := &approximateAPIFake{enabled: true, betaIllustrator: betaIllustrator{fakeIllustrator: fakeIllustrator{picture: pictures.Picture{Status: pictures.Absent}}, beta: pictures.Picture{Status: pictures.Absent}}}
	app := New(index, a, nil, nil, "", visitors)
	for _, path := range []string{base, base + "/beta", base + "/approximate"} {
		for _, token := range []string{owner, visitor} {
			for _, marker := range []string{"", explicitPaidIntent} {
				r := paidIntentRequest(app, "POST", path, token, marker)
				if r.Code != 429 || !strings.Contains(r.Body.String(), "night_experiment_active") {
					t.Fatal(path, r.Code, r.Body)
				}
			}
		}
		if r := paidIntentRequest(app, "POST", path, "", ""); r.Code != 401 {
			t.Fatal(path, r.Code, r.Body)
		}
		if r := paidIntentRequest(app, "GET", path, "", ""); r.Code != 204 {
			t.Fatal(path, r.Code, r.Body)
		}
	}
	if a.pairStarts != 0 || a.betaStarts != 0 || a.started != 0 || a.starts != 0 {
		t.Fatal("night drawing Start called")
	}
	// Optional visitors=nil legacy deployments must also fail closed.
	bare := New(index, a, nil, nil, "", nil)
	if r := paidIntentRequest(bare, "POST", base, "", ""); r.Code != 429 {
		t.Fatal(r.Code, r.Body)
	}
	// Existing classic/beta cached in-flight status remains readable.
	a.picture = pictures.Picture{Status: pictures.Drawing, Stage: pictures.Queued}
	a.beta = a.picture
	for _, path := range []string{base, base + "/beta"} {
		if r := paidIntentRequest(app, "POST", path, "", ""); r.Code != 202 {
			t.Fatal(path, r.Code, r.Body)
		}
	}
	queued := &queuedApproximateAPIFake{approximateAPIFake: approximateAPIFake{enabled: true}}
	queuedApp := New(index, queued, nil, nil, "", visitors)
	for _, at := range []time.Time{now, citymap.NightExperimentDeadline()} {
		now = at
		if r := paidIntentRequest(queuedApp, "POST", base+"/approximate", visitor, ""); r.Code != 202 || queued.starts != 0 {
			t.Fatal("queued read called Start", r.Code, r.Body, queued.starts)
		}
	}
	now = citymap.NightExperimentDeadline()
	a.picture = pictures.Picture{Status: pictures.Absent}
	a.beta = a.picture
	for _, path := range []string{base, base + "/beta", base + "/approximate"} {
		if r := paidIntentRequest(app, "POST", path, owner, ""); r.Code != 428 || !strings.Contains(r.Body.String(), "explicit_intent_required") {
			t.Fatal(path, r.Code, r.Body)
		}
	}
	if r := paidIntentRequest(app, "POST", base+"/approximate", owner, explicitPaidIntent); r.Code != 202 || a.starts != 1 {
		t.Fatal(r.Code, r.Body, a.starts)
	}
	if r := paidIntentRequest(app, "POST", base, owner, explicitPaidIntent); r.Code != 202 || a.pairStarts != 1 {
		t.Fatal(r.Code, r.Body, a.pairStarts)
	}
	if r := paidIntentRequest(app, "POST", base+"/beta", owner, explicitPaidIntent); r.Code != 202 || a.betaStarts != 1 {
		t.Fatal(r.Code, r.Body, a.betaStarts)
	}
}

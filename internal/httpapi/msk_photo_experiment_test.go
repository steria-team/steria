package httpapi

import (
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/pictures"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMskPhotoExperimentOwnerOnly(t *testing.T) {
	mux := http.NewServeMux()
	addMskPhotoExperiment(mux, nil, nil, nil)
	for _, x := range []struct{ method, path string }{{"GET", "/v1/admin/msk-photo-experiment"}, {"POST", "/v1/admin/msk-photo-experiment/msk-osm-way-218601510/1"}} {
		req := httptest.NewRequest(x.method, x.path, nil)
		req.Header.Set(paidIntentHeader, explicitPaidIntent)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden || rr.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(rr.Code)
		}
	}
}

func TestMskPhotoExperimentOwnerAdmission(t *testing.T) {
	dir := t.TempDir()
	l, e := pictures.OpenAIExpenseLedger(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	y := pictures.NewYandex("fixture", "fixture")
	y.RequireAIExpenseLedger(l)
	s, e := pictures.NewService(dir, pictures.Cities["spb"], y, 20)
	if e != nil {
		t.Fatal(e)
	}
	v, e := auth.New([]auth.Provider{auth.Yandex("fixture", "fixture-secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if e != nil {
		t.Fatal(e)
	}
	owner, visitor := visitorSession(t, v, "owner"), visitorSession(t, v, "visitor")
	t.Setenv("MAP_MSK_PHOTO_EXPERIMENT_ENABLED", "false")
	app := New(nil, s, nil, nil, "", v)
	path := "/v1/admin/msk-photo-experiment"
	if r := paidIntentRequest(app, "GET", path, owner, ""); r.Code != 200 || !strings.Contains(r.Body.String(), "\"enabled\":false") {
		t.Fatal(r.Code, r.Body)
	}
	if r := paidIntentRequest(app, "GET", path, visitor, ""); r.Code != 403 {
		t.Fatal(r.Code)
	}
	dispatch := path + "/msk-osm-way-218601510/1"
	if r := paidIntentRequest(app, "POST", dispatch, visitor, explicitPaidIntent); r.Code != 403 {
		t.Fatal(r.Code)
	}
	if r := paidIntentRequest(app, "POST", dispatch, owner, ""); r.Code != 428 && r.Code != 429 {
		t.Fatal(r.Code)
	}
	if r := paidIntentRequest(app, "POST", dispatch, owner, explicitPaidIntent); r.Code != 403 && r.Code != 429 {
		t.Fatal(r.Code)
	}
	if summary, ok := s.AIExpenses("all", 0, 20); !ok || summary.CallCount != 0 {
		t.Fatal(summary)
	}
}

func TestMskPhotoExperimentV2OwnerOnly(t *testing.T) {
	mux := http.NewServeMux()
	addMskPhotoExperimentV2(mux, nil, nil, nil)
	for _, method := range []string{"GET", "POST"} {
		path := "/v1/admin/msk-photo-experiment-v2"
		if method == "POST" {
			path += "/msk-osm-way-39690142/2"
		}
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set(paidIntentHeader, explicitPaidIntent)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != 403 || rr.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(rr.Code)
		}
	}
}

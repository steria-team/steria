package httpapi

import (
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMskPhotoReviewOwnerBoundary(t *testing.T) {
	m, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	v, e := auth.New([]auth.Provider{auth.Yandex("fixture", "fixture-secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if e != nil {
		t.Fatal(e)
	}
	owner, visitor := visitorSession(t, v, "owner"), visitorSession(t, v, "visitor")
	app := New(nil, nil, nil, nil, "", v, m)
	root := "/v1/admin/msk-photo-review"
	id := "/6497b5474f0d338662c9fd6807e848b7"
	for _, tc := range []struct {
		method, path, token, intent, body string
		code                              int
	}{
		{"GET", root, "", "", "", 403}, {"GET", root, visitor, "", "", 403}, {"GET", root + id, visitor, "", "", 403}, {"GET", root + id + "/preview", visitor, "", "", 403}, {"POST", root + id + "/decision", visitor, "explicit-review", `{"decision":"reject","confirm":true,"reason":"wrong_building"}`, 403},
		{"GET", root, owner, "", "", 503}, {"GET", root + id + "/preview", owner, "", "", 404}, {"POST", root + id + "/decision", owner, "", `{"decision":"reject","confirm":true}`, 428}, {"POST", root + id + "/decision", owner, "explicit-review", `{"decision":"reject","confirm":true,"url":"https://untrusted.example"}`, 400},
		{"POST", root + id + "/decision", owner, "explicit-review", `{"decision":"reject","confirm":true,"reason":"wrong_building"}`, 503},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+tc.token)
		r.Header.Set("X-Steria-Intent", tc.intent)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(tc.method, tc.path, w.Code, w.Body)
		}
	}
	for _, methodPath := range []struct{ method, path string }{{"GET", root}, {"HEAD", root}, {"GET", root + id}, {"HEAD", root + id + "/preview"}, {"POST", root + id + "/decision"}} {
		for _, authHeader := range []string{owner, "Basic " + owner, "Bearer", "Bearer  " + owner} {
			r := httptest.NewRequest(methodPath.method, methodPath.path, strings.NewReader(`{"decision":"reject","confirm":true,"reason":"wrong_building"}`))
			r.Header.Set("Authorization", authHeader)
			r.Header.Set("X-Steria-Intent", "explicit-review")
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Fatal(methodPath, authHeader[:min(len(authHeader), 6)], w.Code, w.Body)
			}
		}
	}
	// HEAD uses the same owner guard and never serves unverified media.
	for _, tc := range []struct {
		path string
		code int
	}{{root, 503}, {root + id, 503}, {root + id + "/preview", 404}} {
		r := httptest.NewRequest("HEAD", tc.path, nil)
		r.Header.Set("Authorization", "Bearer "+owner)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(tc.path, w.Code)
		}
	}

}

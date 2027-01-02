package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/birds"
)

func TestBirdsNeverUsePublicOrGuestGate(t *testing.T) {
	v := localVisitors(t)
	owner := visitorSession(t, v, "owner")
	guest := visitorSession(t, v, "visitor")
	guide := birds.Open(func(string) string { return "" })
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	app := WithBirds(next, v, guide)
	if r := request(app, "GET", "/v1/cities", ""); r.Code != 299 {
		t.Fatal("intercepted original map")
	}
	for _, p := range []string{"settings", "stats", "hotspots", "hotspots/L1", "observations", "regions", "species", "species/comkin1"} {
		for _, method := range []string{"GET", "POST"} {
			path := "/v1/birds/" + p
			if r := request(app, method, path, ""); r.Code != 401 {
				t.Fatal("anonymous", path, r.Code)
			}
			if r := sessionRequest(app, method, path, guest); r.Code != 403 {
				t.Fatal("guest", path, r.Code)
			}
		}
	}
	if r := sessionRequest(app, "GET", "/v1/birds/settings", owner); r.Code != 200 || !strings.Contains(r.Body.String(), `"available":false`) || !strings.Contains(r.Header().Get("Cache-Control"), "no-store") {
		t.Fatal(r.Code, r.Body)
	}
	if r := sessionRequest(app, "GET", "/v1/birds/species", owner); r.Code != 404 {
		t.Fatal(r.Code)
	}
	if r := sessionRequest(app, "GET", "/v1/birds/stats?token=blocked", owner); r.Code != 400 {
		t.Fatal(r.Code)
	}
	if r := request(app, "OPTIONS", "/v1/birds/settings", ""); r.Code != 204 && r.Code != 200 {
		t.Fatal("preflight", r.Code)
	}
}

func TestBirdPWACacheAndCrossOriginAccess(t *testing.T) {
	v := localVisitors(t)
	owner := visitorSession(t, v, "owner")
	guest := visitorSession(t, v, "visitor")
	guide := birds.Open(func(string) string { return "" })
	app := WithBirds(http.NotFoundHandler(), v, guide)
	for _, tc := range []struct {
		method, path, session string
		status                int
	}{
		{"OPTIONS", "settings", "", 204}, {"GET", "settings", owner, 200},
		{"HEAD", "settings", owner, 200}, {"GET", "species", owner, 404},
		{"GET", "settings", guest, 403}, {"GET", "settings", "", 401},
		{"GET", "stats?days=42", owner, 400},
	} {
		r := httptest.NewRequest(tc.method, "/v1/birds/"+tc.path, nil)
		r.Header.Set("Origin", "https://steria.test.invalid")
		r.Header.Set("Accept-Encoding", "gzip")
		if tc.method == "OPTIONS" {
			r.Header.Set("Access-Control-Request-Method", "POST")
			r.Header.Set("Access-Control-Request-Headers", "Authorization, Content-Type")
		}
		if tc.session != "" {
			r.Header.Set("Authorization", "Bearer "+tc.session)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		h := w.Result().Header
		if w.Code != tc.status || h.Get("Cache-Control") != "private, no-store, max-age=0" || h.Get("CDN-Cache-Control") != "no-store" || h.Get("Surrogate-Control") != "no-store" || !strings.Contains(strings.Join(h.Values("Vary"), ","), "Authorization") {
			t.Fatal(tc.method, tc.path, w.Code, "private response could be stored")
		}
		if h.Get("Access-Control-Allow-Origin") != "*" || h.Get("Access-Control-Allow-Credentials") != "" {
			t.Fatal("credentialless cross-origin requests required")
		}
		if tc.method == "OPTIONS" && (!strings.Contains(h.Get("Access-Control-Allow-Methods"), "POST") || !strings.Contains(h.Get("Access-Control-Allow-Headers"), "Authorization") || !strings.Contains(h.Get("Access-Control-Allow-Headers"), "Content-Type") || w.Body.Len() != 0) {
			t.Fatal("bearer preflight denied")
		}
		if tc.status == 200 && (!strings.Contains(strings.Join(h.Values("Vary"), ","), "Accept-Encoding") || h.Get("Content-Encoding") != "gzip") {
			t.Fatal("compressed response must vary")
		}
	}
}

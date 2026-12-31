package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/steria-team/steria/internal/auth"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestOwnerOnlyEntireAPIAndLogin(t *testing.T) {
	original := http.DefaultTransport
	http.DefaultTransport = provider{}
	defer func() { http.DefaultTransport = original }()
	index, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	visitors, e := auth.New([]auth.Provider{auth.Yandex("id", "secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if e != nil {
		t.Fatal(e)
	}
	old := newAPI(index, nil, nil, nil, "", visitors, false)
	private := newAPI(index, nil, nil, nil, "", visitors, true)
	ticket := func(h http.Handler, person string) string {
		sum := sha256.Sum256([]byte("verifier"))
		start := request(h, "GET", "/v1/auth/start?provider=yandex&challenge="+base64.RawURLEncoding.EncodeToString(sum[:]), "")
		u, _ := url.Parse(start.Header().Get("Location"))
		if start.Code != 302 {
			t.Fatal(start.Code)
		}
		response := request(h, "GET", CallbackPath+"?code="+person+"&state="+url.QueryEscape(u.Query().Get("state")), "")
		u, _ = url.Parse(response.Header().Get("Location"))
		if response.Code != 302 || u.Host != "app.example" {
			t.Fatal(response.Code, u)
		}
		return u.Query().Get("signin")
	}
	exchange := func(h http.Handler, ticket string) (string, int) {
		body, _ := json.Marshal(map[string]string{"ticket": ticket, "verifier": "verifier"})
		response := request(h, "POST", "/v1/auth/session", string(body))
		var v struct{ Session string }
		_ = json.Unmarshal(response.Body.Bytes(), &v)
		return v.Session, response.Code
	}
	owner, code := exchange(old, ticket(old, "owner"))
	if code != 200 || owner == "" {
		t.Fatal(code)
	}
	visitor, code := exchange(old, ticket(old, "visitor"))
	if code != 200 || visitor == "" {
		t.Fatal(code)
	}
	if v := ticket(private, "visitor"); v != "" {
		t.Fatal("visitor received new ticket")
	}
	if token, code := exchange(private, ticket(old, "visitor")); code != 403 || token != "" {
		t.Fatal("old visitor ticket accepted", code)
	}
	if token, code := exchange(private, ticket(private, "owner")); code != 200 || !visitors.Owner(token) {
		t.Fatal("owner recovery failed", code)
	}
	send := func(h http.Handler, method, path string, authHeaders ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		for _, v := range authHeaders {
			r.Header.Add("Authorization", v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	protected := []struct{ method, path string }{
		{"GET", "/v1/cities"}, {"GET", "/v1/city/houses?city=msk"}, {"GET", "/v1/map/features?city=msk"},
		{"GET", "/v1/house?city=nyc&address=foo"}, {"GET", "/v1/house/id/abc"}, {"GET", "/v1/suggest?city=msk&q=foo"},
		{"GET", "/v1/house/nearby"}, {"GET", "/v1/architect?city=bangkok"}, {"GET", "/v1/architect/biography"},
		{"HEAD", "/v1/photo/abc"}, {"GET", "/v1/photo/abc"}, {"GET", "/v1/illustration/abc"}, {"GET", "/v1/illustration/abc/approximate/story"},
		{"POST", "/v1/feature/abc/photo"}, {"POST", "/v1/building-research/abc?city=msk"}, {"GET", "/v1/admin/msk-photo-review"},
		{"GET", "/v1/illustrations/mine"}, {"GET", "/v1/ai/expenses"}, {"POST", "/"}, {"GET", "/future/new-data"},
		{"GET", "/v1/auth/../house"}, {"GET", "/v1/auth/%6fwner"}, {"POST", "/test"},
	}
	for _, p := range protected {
		for _, c := range []struct {
			headers []string
			status  int
		}{
			{nil, 401}, {[]string{owner}, 401}, {[]string{"bearer " + owner}, 401}, {[]string{"Bearer " + owner + " "}, 401},
			{[]string{"Bearer " + owner, "Bearer " + owner}, 401}, {[]string{"Bearer " + owner + ", Bearer " + owner}, 401},
			{[]string{"Bearer forged"}, 401}, {[]string{"Bearer " + visitor}, 403},
		} {
			w := send(private, p.method, p.path, c.headers...)
			if w.Code != c.status || w.Header().Get(ownerGateHeader) != "denied" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
				t.Fatal(p, w.Code, c.status, w.Body.String())
			}
		}
	}
	for _, h := range []http.Handler{old, private} {
		w := send(h, "GET", "/v1/auth/owner", "Bearer "+owner)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"owner":true`) || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatal(w.Code, w.Body.String())
		}
		if w = send(h, "GET", "/v1/auth/owner", "Bearer "+visitor); w.Code != 403 || w.Header().Get(ownerGateHeader) != "denied" {
			t.Fatal(w.Code)
		}
	}
	compat := send(old, "GET", "/v1/suggest?q=Невский", "Bearer "+owner)
	if compat.Code != 200 || !strings.Contains(compat.Header().Get("Cache-Control"), "no-store") || strings.Contains(compat.Header().Get("Cache-Control"), "public") {
		t.Fatal("compat owner cache", compat.Header())
	}
	w := send(private, "GET", "/v1/suggest?q=Невский", "Bearer "+owner)
	if w.Code != 200 || strings.Contains(w.Header().Get("Cache-Control"), "public") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || !strings.Contains(w.Header().Get("Vary"), "Authorization") {
		t.Fatal(w.Code, w.Header())
	}
	if w = send(private, "GET", "/v1/suggest?session="+url.QueryEscape(owner)); w.Code != 401 {
		t.Fatal("URL auth", w.Code)
	}
	if w = send(private, "GET", "/v1/suggest?session="+url.QueryEscape(owner), "Bearer "+owner); w.Code != 400 {
		t.Fatal("URL token accepted", w.Code)
	}
	for _, p := range []string{"/test", "/v1/version", "/v1/auth"} {
		if w = send(private, "GET", p); w.Code != 200 {
			t.Fatal(p, w.Code)
		}
	}
	if w = send(private, "OPTIONS", "/v1/photo/abc"); w.Code != 204 || !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "Authorization") || w.Body.Len() != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	noAuth := newAPI(index, nil, nil, nil, "", nil, true)
	if w = send(noAuth, "GET", "/v1/suggest"); w.Code != 401 {
		t.Fatal("nil auth fail open")
	}
}
func TestOwnerOnlyCacheWriterOverridesLateHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	p := &privateOwnerWriter{ResponseWriter: w}
	p.Header().Set("Cache-Control", "public, immutable, max-age=2592000")
	p.Header().Set("Vary", "Origin")
	p.Write([]byte("cached bytes"))
	if w.Code != 200 || strings.Contains(w.Header().Get("Cache-Control"), "public") || !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Authorization") {
		t.Fatal(w.Header())
	}
}

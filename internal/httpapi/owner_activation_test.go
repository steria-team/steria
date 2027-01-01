package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/steria-team/steria/internal/auth"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestProductionOwnerDefaultAndBreakGlass(t *testing.T) {
	// The old staged false value must not prevent the shipped privacy switch.
	t.Setenv("OWNER_ONLY_ENABLED", "false")
	// Guests have their own tests; here they are turned off.
	t.Setenv("PUBLIC_READ_ONLY_ENABLED", "false")
	previous, had := os.LookupEnv("OWNER_ONLY_EMERGENCY_OFF")
	if e := os.Unsetenv("OWNER_ONLY_EMERGENCY_OFF"); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if had {
			_ = os.Setenv("OWNER_ONLY_EMERGENCY_OFF", previous)
		} else {
			_ = os.Unsetenv("OWNER_ONLY_EMERGENCY_OFF")
		}
	})

	if !OwnerOnlyEnabled() {
		t.Fatal("default must be private")
	}
	oldTransport := http.DefaultTransport
	http.DefaultTransport = provider{}
	defer func() { http.DefaultTransport = oldTransport }()
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	visitors, e := auth.New([]auth.Provider{auth.Yandex("id", "secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if e != nil {
		t.Fatal(e)
	}
	old := newAPI(idx, nil, nil, nil, "", visitors, false)
	signIn := func(h http.Handler, person string) string {
		sum := sha256.Sum256([]byte("verifier"))
		start := request(h, "GET", "/v1/auth/start?provider=yandex&challenge="+base64.RawURLEncoding.EncodeToString(sum[:]), "")
		u, _ := url.Parse(start.Header().Get("Location"))
		if start.Code != 302 || u == nil {
			t.Fatal(start.Code)
		}
		back := request(h, "GET", CallbackPath+"?code="+person+"&state="+url.QueryEscape(u.Query().Get("state")), "")
		u, _ = url.Parse(back.Header().Get("Location"))
		if back.Code != 302 || u == nil {
			t.Fatal(back.Code)
		}
		body, _ := json.Marshal(map[string]string{"ticket": u.Query().Get("signin"), "verifier": "verifier"})
		response := request(h, "POST", "/v1/auth/session", string(body))
		var v struct{ Session string }
		_ = json.Unmarshal(response.Body.Bytes(), &v)
		if response.Code != 200 || v.Session == "" {
			t.Fatal(response.Code, response.Body.String())
		}
		return v.Session
	}
	// Existing session issued before activation remains valid; activation
	// never rotates the owner key or asks for real credentials.
	owner := signIn(old, "owner")
	visitor := signIn(old, "visitor")
	live := NewOwnerOnlyDefault(idx, nil, nil, nil, "", visitors)
	get := func(h http.Handler, method, path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, p := range []string{"/v1/cities", "/v1/map/features", "/v1/city/houses", "/v1/suggest", "/v1/house?address=x", "/v1/house/id/abc", "/v1/architect", "/v1/photo/abc", "/v1/illustration/abc", "/v1/building-research/abc", "/v1/admin/msk-photo-review", "/future"} {
		w := get(live, "GET", p, "")
		if w.Code != 401 || w.Header().Get(ownerGateHeader) != "denied" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatal(p, w.Code, w.Header())
		}
		if w = get(live, "GET", p, visitor); w.Code != 403 {
			t.Fatal(p, w.Code)
		}
	}
	if w := get(live, "POST", "/", ""); w.Code != 401 {
		t.Fatal("old dialogflow bypass", w.Code)
	}
	for _, p := range []string{"/test", "/v1/version", "/v1/auth"} {
		if w := get(live, "GET", p, ""); w.Code != 200 {
			t.Fatal(p, w.Code)
		}
	}
	if w := get(live, "GET", "/v1/auth", ""); !strings.Contains(w.Body.String(), `"owner_only":true`) {
		t.Fatal(w.Body.String())
	}
	if w := get(live, "GET", "/v1/auth/owner", owner); w.Code != 200 || !strings.Contains(w.Body.String(), `"owner":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := get(live, "GET", "/v1/suggest?q=Невский", owner); w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal(w.Code, w.Header())
	}
	if w := get(live, "OPTIONS", "/v1/photo/abc", ""); w.Code != 204 || w.Body.Len() != 0 {
		t.Fatal(w.Code)
	}
	missingAuth := NewOwnerOnlyDefault(idx, nil, nil, nil, "", nil)
	if w := get(missingAuth, "GET", "/v1/suggest", ""); w.Code != 401 {
		t.Fatal("missing auth configuration failed open", w.Code)
	}

	if !visitors.Owner(signIn(live, "owner")) {
		t.Fatal("owner recovery failed")
	}
	// Explicit break glass creates a new server (as a real redeploy does).
	t.Setenv("OWNER_ONLY_EMERGENCY_OFF", "true")
	if OwnerOnlyEnabled() {
		t.Fatal("emergency flag ignored")
	}
	rollback := NewOwnerOnlyDefault(idx, nil, nil, nil, "", visitors)
	if w := get(rollback, "GET", "/v1/suggest?q=Невский", ""); w.Code != 200 {
		t.Fatal("compatibility not restored", w.Code)
	}
	if w := get(rollback, "GET", "/v1/auth/owner", owner); w.Code != 200 {
		t.Fatal("owner recovery lost", w.Code)
	}
	if w := get(rollback, "GET", "/v1/suggest?q=Невский", owner); w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("owner cache rollback regression", w.Code, w.Header())
	}
	// Misspelled break-glass values must fail private, not expose data.
	t.Setenv("OWNER_ONLY_EMERGENCY_OFF", "TRUE")
	if !OwnerOnlyEnabled() {
		t.Fatal("malformed emergency switch opened data")
	}
}

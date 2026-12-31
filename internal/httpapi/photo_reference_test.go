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

func TestPhotoReferenceOnlyOwnerExactCard(t *testing.T) {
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
	app := newAPI(index, nil, nil, nil, "", visitors, false)
	signIn := func(person string) string {
		sum := sha256.Sum256([]byte("verifier"))
		start := request(app, "GET", "/v1/auth/start?provider=yandex&challenge="+base64.RawURLEncoding.EncodeToString(sum[:]), "")
		u, _ := url.Parse(start.Header().Get("Location"))
		back := request(app, "GET", CallbackPath+"?code="+person+"&state="+url.QueryEscape(u.Query().Get("state")), "")
		u, _ = url.Parse(back.Header().Get("Location"))
		body, _ := json.Marshal(map[string]string{"ticket": u.Query().Get("signin"), "verifier": "verifier"})
		response := request(app, "POST", "/v1/auth/session", string(body))
		var v struct{ Session string }
		_ = json.Unmarshal(response.Body.Bytes(), &v)
		return v.Session
	}
	// This existing SPb address has a real embedded public source photo.
	h, ok := index.Find("Невский проспект 28")
	if !ok || h.Photo == nil {
		t.Fatal("fixture exact published photo unavailable")
	}
	path := "/v1/house/id/" + h.ID()
	owner, visitor := signIn("owner"), signIn("visitor")
	for _, c := range []struct {
		token string
		want  bool
	}{{"", false}, {visitor, false}, {owner, true}} {
		r := httptest.NewRequest("GET", path, nil)
		if c.token != "" {
			r.Header.Set("Authorization", "Bearer "+c.token)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), `"photo_reference"`) != c.want {
			t.Fatal(w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"photo"`) {
			t.Fatal("published photo lost")
		}
	}
}

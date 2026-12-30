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

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type betaIllustrator struct {
	fakeIllustrator
	beta       pictures.Picture
	pairStarts int
	betaStarts int
}

func (f *betaIllustrator) LookBeta(houses.House) (pictures.Picture, error) { return f.beta, nil }
func (f *betaIllustrator) StartPair(houses.House, string, bool) (pictures.Picture, error) {
	f.pairStarts++
	return pictures.Picture{Status: pictures.Drawing, Stage: pictures.Queued}, nil
}
func (f *betaIllustrator) StartBeta(houses.House, string, bool) (pictures.Picture, error) {
	f.betaStarts++
	if f.beta.Status == pictures.Absent {
		return pictures.Picture{Status: pictures.Drawing, Stage: pictures.Queued}, nil
	}
	return f.beta, nil
}
func (f *betaIllustrator) StoryBeta(houses.House) (*pictures.Story, error) {
	return &pictures.Story{Prompt: "beta", Unique: "shape", Photos: 2}, nil
}
func TestBetaAPI(t *testing.T) {
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	f := &betaIllustrator{beta: pictures.Picture{Status: pictures.Absent}}
	handler := New(index, f, nil, nil, "", nil)
	var house houses.House
	response := request(handler, "GET", "/v1/house?address="+url.QueryEscape("Невский 28"), "")
	if err := json.Unmarshal(response.Body.Bytes(), &house); err != nil {
		t.Fatal(err)
	}
	if house.IllustrationBeta == "" || !strings.HasSuffix(house.IllustrationBeta, "/beta?v="+pictures.BetaEdition) {
		t.Fatalf("missing beta: %+v", house)
	}
	if response := request(handler, "GET", house.IllustrationBeta, ""); response.Code != 204 || f.betaStarts != 0 || f.pairStarts != 0 {
		t.Fatal("GET started beta")
	}
	f.picture = pictures.Picture{Status: pictures.Absent}
	if response := paidIntentRequest(handler, "POST", house.Illustration, "", explicitPaidIntent); response.Code != 202 || f.pairStarts != 1 {
		t.Fatal("classic did not use paired start")
	}
	f.beta = pictures.Picture{Status: pictures.Absent}
	if response := paidIntentRequest(handler, "POST", house.IllustrationBeta, "", explicitPaidIntent); response.Code != 202 || f.betaStarts != 1 {
		t.Fatal("beta did not use beta start")
	}
	path, _, _ := strings.Cut(house.IllustrationBeta, "?")
	checkJSON(t, request(handler, "GET", path+"/story", ""), 200, `{"prompt":"beta","unique":"shape","photos":2}`)
	if request(handler, "OPTIONS", path, "").Code != 204 {
		t.Fatal("CORS")
	}
}

// An authenticated visitor's allowance is shared across both variant routes.
func TestBetaAuthQuota(t *testing.T) {
	orig := http.DefaultTransport
	http.DefaultTransport = provider{}
	t.Cleanup(func() { http.DefaultTransport = orig })
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	house, _ := index.Find("Невский 28")
	f := &betaIllustrator{fakeIllustrator: fakeIllustrator{picture: pictures.Picture{Status: pictures.Absent}}, beta: pictures.Picture{Status: pictures.Absent}}
	visitors, err := auth.New([]auth.Provider{auth.Yandex("id", "secret")}, "https://api.example"+CallbackPath, "https://app.example/", 1, "owner")
	if err != nil {
		t.Fatal(err)
	}
	handler := New(index, f, nil, nil, "", visitors)
	target := illustrationPath + house.ID()
	for _, path := range []string{target, target + "/beta"} {
		if response := request(handler, "POST", path, ""); response.Code != 401 {
			t.Fatalf("%s allowed without sign-in: %d", path, response.Code)
		}
	}
	if f.pairStarts != 0 || f.betaStarts != 0 {
		t.Fatal("unauthenticated request started drawing")
	}
	sum := sha256.Sum256([]byte("verifier"))
	start := request(handler, "GET", "/v1/auth/start?provider=yandex&challenge="+base64.RawURLEncoding.EncodeToString(sum[:]), "")
	page, _ := url.Parse(start.Header().Get("Location"))
	back := request(handler, "GET", CallbackPath+"?code=u&state="+url.QueryEscape(page.Query().Get("state")), "")
	page, _ = url.Parse(back.Header().Get("Location"))
	body, _ := json.Marshal(map[string]string{"ticket": page.Query().Get("signin"), "verifier": "verifier"})
	login := request(handler, "POST", "/v1/auth/session", string(body))
	var session struct{ Session string }
	if err := json.Unmarshal(login.Body.Bytes(), &session); err != nil || session.Session == "" {
		t.Fatalf("session: %s", login.Body)
	}
	// Simulate a paid first job returning queued status, then an unrelated
	// absent beta on a second house, which must consume the same visitor quota.
	f.picture.Status = pictures.Absent
	draw := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, nil)
		req.Header.Set("Authorization", "Bearer "+session.Session)
		req.Header.Set(paidIntentHeader, explicitPaidIntent)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	// Fake start must return Drawing while LOOK initially returns Absent.
	f.beta.Status = pictures.Absent
	if got := draw(target); got.Code != 202 {
		t.Fatalf("first start: %d %s", got.Code, got.Body)
	}
	if got := draw(target + "/beta"); got.Code != 429 || f.betaStarts != 0 {
		t.Fatalf("different route bypassed visitor quota: %d", got.Code)
	}
}

type disabledBeta struct{ betaIllustrator }

func (disabledBeta) BetaEnabled() bool { return false }
func TestBetaDisabledField(t *testing.T) {
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	f := &disabledBeta{}
	handler := New(index, f, nil, nil, "", nil)
	var house houses.House
	response := request(handler, "GET", "/v1/house?address="+url.QueryEscape("Невский 28"), "")
	if err := json.Unmarshal(response.Body.Bytes(), &house); err != nil {
		t.Fatal(err)
	}
	if house.Illustration == "" || house.IllustrationBeta != "" {
		t.Fatalf("unexpected URLs: %+v", house)
	}
	// The disabled beta's route is not offered and cannot start an order.
	path := illustrationPath + house.ID() + "/beta"
	if got := request(handler, "POST", path, ""); got.Code != 404 || f.betaStarts != 0 {
		t.Fatalf("disabled beta accepted: %d", got.Code)
	}
}

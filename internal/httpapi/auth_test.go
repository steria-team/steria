package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

// provider answers instead of Yandex; the code is the identifier of the person.
type provider struct{}

func (provider) RoundTrip(request *http.Request) (*http.Response, error) {
	person := strings.TrimPrefix(request.Header.Get("Authorization"), "OAuth ")
	answer := `{"id":"` + person + `","login":"` + person + `"}`
	if request.URL.Path == "/token" {
		body, _ := io.ReadAll(request.Body)
		form, _ := url.ParseQuery(string(body))
		answer = `{"access_token":"` + form.Get("code") + `"}`
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(answer)), Request: request}, nil
}

func TestSignInToDraw(test *testing.T) {
	original := http.DefaultTransport
	http.DefaultTransport = provider{}
	test.Cleanup(func() { http.DefaultTransport = original })

	index, err := loadHouses()
	if err != nil {
		test.Fatal(err)
	}
	house, _ := index.Find("проспект Медиков10 к2")
	target := illustrationPath + house.ID()
	visitors, err := auth.New([]auth.Provider{auth.Yandex("id", "secret")},
		"https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if err != nil {
		test.Fatal(err)
	}
	fake := &drawer{now: pictures.Absent}
	handler := New(index, fake, nil, nil, "", visitors)
	checkJSON(test, request(handler, "GET", "/v1/auth", ""), 200, `{"providers":["yandex"]}`)
	if response := request(handler, "OPTIONS", target, ""); !strings.Contains(response.Header().Get("Access-Control-Allow-Headers"), "Authorization") {
		test.Error("browsers cannot send the session")
	}

	signIn := func(person string) string {
		sum := sha256.Sum256([]byte("verifier"))
		start := request(handler, "GET", "/v1/auth/start?provider=yandex&challenge="+base64.RawURLEncoding.EncodeToString(sum[:]), "")
		page, _ := url.Parse(start.Header().Get("Location"))
		if start.Code != 302 || page.Host != "oauth.yandex.ru" {
			test.Fatalf("start: %d %s", start.Code, page)
		}
		back := request(handler, "GET", CallbackPath+"?code="+person+"&state="+url.QueryEscape(page.Query().Get("state")), "")
		page, _ = url.Parse(back.Header().Get("Location"))
		if back.Code != 302 || page.Host != "app.example" {
			test.Fatalf("callback: %d %s", back.Code, page)
		}
		body, _ := json.Marshal(map[string]string{"ticket": page.Query().Get("signin"), "verifier": "verifier"})
		response := request(handler, "POST", "/v1/auth/session", string(body))
		var answer struct{ Session string }
		if json.Unmarshal(response.Body.Bytes(), &answer); response.Code != 200 || answer.Session == "" {
			test.Fatalf("session: %d %s", response.Code, response.Body)
		}
		return answer.Session
	}
	draw := func(session string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", target, nil)
		req.Header.Set(paidIntentHeader, explicitPaidIntent)
		if session != "" {
			req.Header.Set("Authorization", "Bearer "+session)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}

	for _, session := range []string{"", "forged", "a.b"} {
		if response := draw(session); response.Code != 401 || fake.started != 0 {
			test.Fatalf("%q: got %d, %d started", session, response.Code, fake.started)
		}
	}
	first := signIn("1")
	if response := draw(first); response.Code != 202 || fake.started != 1 {
		test.Fatalf("got %d, %d started", response.Code, fake.started)
	}
	// Joining a drawing in progress is free, with a session or without.
	fake.now = pictures.Drawing
	for _, session := range []string{"", first} {
		if response := draw(session); response.Code != 202 || fake.started != 1 {
			test.Errorf("got %d, %d started", response.Code, fake.started)
		}
	}
	if len(fake.followers) != 1 {
		test.Errorf("only the signed-in visitor gets the drawing in the list: %v", fake.followers)
	}
	mine := func(session string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/v1/illustrations/mine", nil)
		req.Header.Set("Authorization", "Bearer "+session)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	if response := mine("forged"); response.Code != 401 {
		test.Errorf("a list without a session: got %d", response.Code)
	}
	var list struct {
		Drawings []struct {
			House         struct{ Illustration string }
			Status, Stage string
		}
	}
	// A house that has left the dataset is skipped.
	if response := mine(first); response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &list) != nil ||
		len(list.Drawings) != 1 || !strings.Contains(list.Drawings[0].House.Illustration, house.ID()) ||
		list.Drawings[0].Status != "drawing" || list.Drawings[0].Stage != "studying" {
		test.Errorf("unexpected list: %d %s", response.Code, response.Body)
	}
	if response := mine(signIn("2")); strings.TrimSpace(response.Body.String()) != `{"drawings":[]}` {
		test.Errorf("another person sees %s", response.Body)
	}
	if response := request(New(index, fake, nil, nil, "", nil), "GET", "/v1/illustrations/mine", ""); response.Code != 404 {
		test.Errorf("a list without a sign-in: got %d", response.Code)
	}
	fake.now = pictures.Absent
	draw(first)
	if response := draw(signIn("1")); response.Code != 429 || !strings.Contains(response.Body.String(), `"limit":"visitor"`) || fake.started != 2 {
		test.Errorf("over the limit: got %d %s, %d started", response.Code, response.Body, fake.started)
	}
	if response := draw(signIn("2")); response.Code != 202 {
		test.Errorf("another person: got %d", response.Code)
	}

	owner := signIn("owner")
	for range 3 {
		if response := draw(owner); response.Code != 202 || !fake.unlimited {
			test.Errorf("the owner: got %d, unlimited %v", response.Code, fake.unlimited)
		}
	}
	stats := func(session string) string {
		req := httptest.NewRequest("GET", "/v1/illustrations/stats", nil)
		req.Header.Set("Authorization", "Bearer "+session)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response.Body.String()
	}
	if answer := stats(owner); !strings.Contains(answer, `"spent_usd":0.5`) {
		test.Errorf("the owner sees no costs: %s", answer)
	}
	for _, session := range []string{"", "forged", first} {
		if answer := stats(session); strings.Contains(answer, "owner") || !strings.Contains(answer, `"drawn":4`) {
			test.Errorf("unexpected statistics for a visitor: %s", answer)
		}
	}
	problems := func(session, suffix string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/v1/illustrations/problems"+suffix, nil)
		req.Header.Set("Authorization", "Bearer "+session)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		return out
	}
	for _, session := range []string{"", "forged"} {
		if got := problems(session, ""); got.Code != 401 || strings.Contains(got.Body.String(), "house_id") {
			test.Fatalf("%d %s", got.Code, got.Body)
		}
	}
	if got := problems(first, ""); got.Code != 403 || strings.Contains(got.Body.String(), "house_id") {
		test.Fatalf("%d %s", got.Code, got.Body)
	}
	if got := problems(owner, "?algorithm=beta&status=failed&offset=1&limit=20"); got.Code != 200 || !strings.Contains(got.Body.String(), "house_id") || got.Header().Get("Cache-Control") != "no-store" {
		test.Fatalf("%d %s", got.Code, got.Body)
	}
	for _, q := range []string{"?algorithm=x", "?status=x", "?from=x", "?offset=-1", "?limit=101"} {
		if got := problems(owner, q); got.Code != 400 {
			test.Fatalf("%s: %d %s", q, got.Code, got.Body)
		}
	}
	if got := request(New(index, fake, nil, nil, "", nil), "GET", "/v1/illustrations/problems", ""); got.Code != 401 {
		test.Fatalf("no auth: %d", got.Code)
	}

	if draw(signIn("3")); fake.unlimited {
		test.Error("a visitor has no limits")
	}

	if response := request(handler, "POST", "/v1/auth/session", `{"ticket":"x","verifier":"y"}`); response.Code != 403 {
		test.Errorf("got %d for a forged ticket", response.Code)
	}
	if response := request(handler, "GET", "/v1/auth/start?provider=other", ""); response.Code != 400 {
		test.Errorf("got %d for an unknown provider", response.Code)
	}
	checkJSON(test, request(New(index, fake, nil, nil, "", nil), "GET", "/v1/auth", ""), 200, `{"providers":[]}`)
}

// drawer has the state that the test gives it.
type drawer struct {
	fakeIllustrator
	now       pictures.Status
	unlimited bool
}

func (fake *drawer) Look(houses.House) (pictures.Picture, error) {
	return pictures.Picture{Status: fake.now, Stage: pictures.Queued}, nil
}

func (fake *drawer) Start(house houses.House, user string, unlimited bool) (pictures.Picture, error) {
	fake.unlimited = unlimited
	fake.orders = map[string][]pictures.Order{user: {{House: house.ID(), Status: pictures.Drawing, Stage: pictures.Studying}, {House: "gone"}}}
	fake.started++
	return pictures.Picture{Status: pictures.Drawing, Stage: pictures.Queued}, nil
}

func (fake *drawer) Problems(filter pictures.ProblemFilter) pictures.ProblemPage {
	if filter.Algorithm != "beta" || filter.Status != "failed" || filter.Offset != 1 || filter.Limit != 20 {
		panic("filter not conveyed")
	}
	return pictures.ProblemPage{Problems: []pictures.Problem{{HouseID: "safe-id"}}, Total: 1}
}

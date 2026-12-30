package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	callback = "https://api.example/v1/auth/callback"
	app      = "https://app.example/steria-ui/"
	verifier = "a long secret of the app"
)

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// newService signs in with a fake provider that knows one code.
func newService(test *testing.T, provider Provider, header, person string) *Service {
	test.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/token":
			if request.Method != "POST" || request.FormValue("client_id") != "id" || request.FormValue("client_secret") != "secret" ||
				request.FormValue("redirect_uri") != callback || request.FormValue("grant_type") != "authorization_code" {
				test.Errorf("unexpected request %v", request.Form)
			}
			if request.FormValue("code") != "good" {
				writer.WriteHeader(400)
				writer.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			writer.Write([]byte(`{"access_token":"granted"}`))
		case "/info":
			if request.Header.Get("Authorization") != header+" granted" {
				test.Errorf("unexpected header %q", request.Header.Get("Authorization"))
			}
			writer.Write([]byte(person))
		}
	}))
	test.Cleanup(server.Close)
	provider.token, provider.info = server.URL+"/token", server.URL+"/info"
	service, err := New([]Provider{provider}, callback, app, 2, " Some.One@yandex.ru")
	if err != nil {
		test.Fatal(err)
	}
	return service
}

func begin(test *testing.T, service *Service, name string) (state string) {
	test.Helper()
	page, err := service.Start(name, challenge(verifier))
	if err != nil {
		test.Fatal(err)
	}
	address, _ := url.Parse(page)
	query := address.Query()
	if query.Get("client_id") != "id" || query.Get("redirect_uri") != callback || query.Get("response_type") != "code" {
		test.Errorf("unexpected page %s", page)
	}
	return query.Get("state")
}

func finish(service *Service, query url.Values) (key, value string, err error) {
	target, err := service.Finish(context.Background(), query)
	address, _ := url.Parse(target)
	if !strings.HasPrefix(target, app+"?") {
		return "", target, err
	}
	for key := range address.Query() {
		return key, address.Query().Get(key), err
	}
	return "", "", err
}

func TestSignIn(test *testing.T) {
	for _, one := range []struct {
		provider       Provider
		header, person string
	}{
		{Google("id", "secret"), "Bearer", `{"sub":"42","email":"someone@example.com"}`},
		{Yandex("id", "secret"), "OAuth", `{"id":"42","login":"some-one"}`},
	} {
		service := newService(test, one.provider, one.header, one.person)
		state := begin(test, service, one.provider.Name)
		key, ticket, err := finish(service, url.Values{"code": {"good"}, "state": {state}})
		if key != "signin" || err != nil {
			test.Fatalf("%s: %s=%s, %v", one.provider.Name, key, ticket, err)
		}
		if _, err := service.Exchange(ticket, "another secret"); err == nil {
			test.Error("a ticket was accepted from another browser")
		}
		session, err := service.Exchange(ticket, verifier)
		if err != nil {
			test.Fatal(err)
		}
		user, ok := service.User(session)
		if !ok || user == "" || user == "42" {
			test.Errorf("unexpected user %q", user)
		}

		if owner := service.Owner(session); owner != (one.provider.Name == "yandex") {
			test.Errorf("%s: owner %v", one.provider.Name, owner)
		}
		for _, other := range []string{"", "another"} {
			service.owner = other
			if service.Owner(session) {
				test.Errorf("the owner is %q, not this visitor", other)
			}
		}

		// The same person gets the same limit after signing in again.
		_, second, _ := finish(service, url.Values{"code": {"good"}, "state": {begin(test, service, one.provider.Name)}})
		another, _ := service.Exchange(second, verifier)
		if same, _ := service.User(another); same != user {
			test.Errorf("got %q and %q for one person", user, same)
		}

		// Tokens for one purpose do not work for another.
		for _, wrong := range []string{"", ".", "x.y", ticket, state, session + "x", "x" + session} {
			if _, ok := service.User(wrong); ok {
				test.Errorf("accepted %q", wrong)
			}
		}
		if _, err := service.Exchange(session, verifier); err == nil {
			test.Error("a session was accepted as a ticket")
		}

		start := time.Now()
		service.now = func() time.Time { return start.Add(SessionLife - time.Minute) }
		if _, ok := service.User(session); !ok {
			test.Error("the session ended early")
		}
		if _, err := service.Exchange(ticket, verifier); err == nil {
			test.Error("an old ticket was accepted")
		}
		service.now = func() time.Time { return start.Add(SessionLife + time.Minute) }
		if _, ok := service.User(session); ok {
			test.Error("the session never ends")
		}
	}
}

func TestSignInProblems(test *testing.T) {
	service := newService(test, Google("id", "secret"), "Bearer", `{}`)
	state := begin(test, service, "google")
	for want, query := range map[string]url.Values{
		"expired": {"code": {"good"}, "state": {"forged"}},
		"denied":  {"error": {"access_denied"}, "state": {state}},
		"failed":  {"code": {"bad"}, "state": {state}},
	} {
		if key, value, err := finish(service, query); key != "signin_error" || value != want || err == nil {
			test.Errorf("%s: got %s=%s, %v", want, key, value, err)
		}
	}
	// The provider did not say who it is.
	if key, _, err := finish(service, url.Values{"code": {"good"}, "state": {state}}); key != "signin_error" || err == nil {
		test.Errorf("got %s, %v", key, err)
	}
	for _, one := range [][2]string{{"yandex", challenge("x")}, {"google", ""}, {"google", "short"}} {
		if page, err := service.Start(one[0], one[1]); err == nil {
			test.Errorf("%v: got %s", one, page)
		}
	}
}

func TestLimit(test *testing.T) {
	service := newService(test, Google("id", "secret"), "", "")
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	for range 2 {
		if !service.Allowed("a") {
			test.Fatal("refused too early")
		}
		service.Count("a")
	}
	if service.Allowed("a") || !service.Allowed("b") {
		test.Error("the limit is not per person")
	}
	now = now.Add(24 * time.Hour)
	if !service.Allowed("a") {
		test.Error("still refused the next day")
	}
}

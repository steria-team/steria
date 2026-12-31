package auth

import (
	"context"
	"net/url"
	"testing"
	"time"
)

func TestOwnerOnlyTicketAndSessionExpiry(t *testing.T) {
	s := newService(t, Yandex("id", "secret"), "OAuth", `{"id":"42","login":"some-one"}`)
	page, e := s.StartOwnerOnly("yandex", challenge(verifier))
	if e != nil {
		t.Fatal(e)
	}
	u, _ := url.Parse(page)
	back, e := s.FinishOwnerOnly(context.Background(), url.Values{"code": {"good"}, "state": {u.Query().Get("state")}})
	if e != nil {
		t.Fatal(e)
	}
	u, _ = url.Parse(back)
	token, e := s.ExchangeOwnerOnly(u.Query().Get("signin"), verifier)
	if e != nil || !s.Owner(token) {
		t.Fatal(e)
	}
	s.owner = "other"
	if s.Owner(token) {
		t.Fatal("stale owner")
	}
	if _, e = s.ExchangeOwnerOnly(u.Query().Get("signin"), verifier); e == nil {
		t.Fatal("old owner ticket accepted")
	}
	s.owner = "some-one"
	start := time.Now()
	s.now = func() time.Time { return start.Add(SessionLife + time.Hour) }
	if s.Owner(token) {
		t.Fatal("expired owner")
	}
	if _, ok := s.User(token); ok {
		t.Fatal("expired user")
	}
	s.owner = ""
	if _, e = s.StartOwnerOnly("yandex", challenge(verifier)); e == nil {
		t.Fatal("missing owner allowed")
	}
}

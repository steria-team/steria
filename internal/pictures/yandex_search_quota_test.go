package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

func TestWebSearchQuotaPacingAndCircuit(t *testing.T) {
	var mu sync.Mutex
	var starts []time.Time
	var firstEnd time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		starts = append(starts, time.Now())
		if len(starts) == 1 {
			time.Sleep(50 * time.Millisecond)
			json.NewEncoder(w).Encode(map[string]any{"rawData": []byte(`<yandexsearch><response><error code="15">no result</error></response></yandexsearch>`)})
			firstEnd = time.Now()
			return
		}
		if len(starts) != 2 {
			t.Errorf("unexpected provider request %s", r.URL.Path)
		}
		w.Header().Set("Retry-After", "180")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"code":8,"message":"not logged"}`)
	}))
	defer srv.Close()
	y := NewYandex("folder", "mock")
	y.url = srv.URL
	y.searchURL = srv.URL
	y.client = srv.Client()
	if docs, e := y.SearchWebRussian(context.Background(), "first"); e != nil || len(docs) != 0 {
		t.Fatal(docs, e)
	}
	_, e := y.SearchWeb(context.Background(), "second")
	var status *statusError
	if !errors.As(e, &status) || status.code != 429 || status.providerCode != "resource_exhausted" {
		t.Fatal(e)
	}
	mu.Lock()
	if len(starts) != 2 || starts[1].Sub(firstEnd) < webSearchSpacing-5*time.Millisecond {
		t.Errorf("insufficient completion headroom: %v", starts[1].Sub(firstEnd))
	}
	mu.Unlock()
	if time.Until(y.webBlockedUntil) < 179*time.Second {
		t.Fatal("long Retry-After ignored")
	}
	if _, e := y.SearchWebRussian(context.Background(), "third"); !errors.Is(e, errWebSearchCooldown) {
		t.Fatal(e)
	}
	if _, _, e := y.Research(context.Background(), "legacy tools"); !errors.Is(e, errWebSearchCooldown) {
		t.Fatal(e)
	}
	tr := citymap.TraceRetrieval{}
	if searchFailure(errWebSearchCooldown, &tr) || tr.Reason != "rate_limited" || tr.HTTPStatus != 0 || tr.ProviderCode != "" {
		t.Fatal(tr)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(starts) != 2 {
		t.Fatal(starts)
	}
}

func TestWebSearchQuotaBlocksConcurrentResponsesAndRespectsCancellation(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		if r.URL.Path != "/responses" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		close(entered)
		<-release
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"error":{"code":"rate_limit_exceeded"}}`)
	}))
	defer srv.Close()
	y := NewYandex("folder", "mock")
	y.url = srv.URL
	y.searchURL = srv.URL
	y.client = srv.Client()
	ended := make(chan error, 1)
	go func() { _, _, e := y.Research(context.Background(), "legacy"); ended <- e }()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	if _, e := y.SearchWebRussian(ctx, "waiting"); !errors.Is(e, context.DeadlineExceeded) {
		t.Error(e)
	}
	close(release)
	if e := <-ended; category(e) != "rate_limited" {
		t.Fatal(e)
	}
	if _, e := y.SearchWebRussian(context.Background(), "new"); !errors.Is(e, errWebSearchCooldown) {
		t.Fatal(e)
	}
	if time.Until(y.webBlockedUntil) < 59*time.Second {
		t.Fatal("no default cooldown")
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestWebSearchQuotaXMLAndExpiry(t *testing.T) {
	y := NewYandex("folder", "mock")
	finish, e := y.acquireWebSearch(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	finish(&searchXMLFailure{32})
	if _, e = y.acquireWebSearch(context.Background()); !errors.Is(e, errWebSearchCooldown) {
		t.Fatal(e)
	}
	// Simulate elapsed time without sleeping for a production cooldown.
	y.webBlockedUntil = time.Now().Add(-time.Second)
	y.webNext = time.Now().Add(-time.Second)
	finish, e = y.acquireWebSearch(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	finish(nil)
	if y.webBlockedUntil.After(time.Now()) {
		t.Fatal("expired cooldown reset without a quota rejection")
	}
}

func TestWebRetryAfter(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, tc := range []struct {
		raw  string
		want time.Duration
	}{{"120", 120 * time.Second}, {now.Add(3 * time.Minute).Format(http.TimeFormat), 3 * time.Minute}, {"-2", 0}, {"invalid", 0}} {
		if got := webRetryAfter(tc.raw, now); got != tc.want {
			t.Errorf("%q got %v want %v", tc.raw, got, tc.want)
		}
	}
}

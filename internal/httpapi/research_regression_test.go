package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func localVisitors(t *testing.T) *auth.Service {
	t.Helper()
	s, err := auth.New([]auth.Provider{auth.Yandex("fixture", "fixture-secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func visitorSession(t *testing.T, s *auth.Service, person string) string {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = provider{}
	defer func() { http.DefaultTransport = original }()
	const verifier = "fixture-verifier"
	sum := sha256.Sum256([]byte(verifier))
	start, err := s.Start("yandex", base64.RawURLEncoding.EncodeToString(sum[:]))
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(start)
	if err != nil {
		t.Fatal(err)
	}
	redirect, err := s.Finish(t.Context(), url.Values{"state": {u.Query().Get("state")}, "code": {person}})
	if err != nil {
		t.Fatal(err)
	}
	u, err = url.Parse(redirect)
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.Exchange(u.Query().Get("signin"), verifier)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func sessionRequest(app http.Handler, method, path, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w
}

func TestResearchReservationAndRestartOverHTTP(t *testing.T) {
	data, journal := t.TempDir(), t.TempDir()
	writeFixture(t, data, "samui.geojson", `{"type":"FeatureCollection","features":[
		{"type":"Feature","id":"samui-osm-way-7","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Fixture Hotel","source":"OpenStreetMap"}}]}`)
	const feature = "/v1/feature/samui-osm-way-7"
	const public = feature + "?city=samui"
	const start = feature + "/research?city=samui"
	const traces = feature + "/research/traces?city=samui"
	s := localVisitors(t)
	visitor, owner := visitorSession(t, s, "guest"), visitorSession(t, s, "owner")
	var calls atomic.Int32
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	research := func(ctx context.Context, req citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
		calls.Add(1)
		stage("research")
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-ctx.Done():
			return citymap.ResearchResult{}, ctx.Err()
		}
		return citymap.ResearchResult{Facts: map[string]citymap.Fact{"purpose": {Value: "Hotel", Source: citymap.Source{URL: "https://fixture.example/hotel"}, CheckedAt: "2026-12-29T00:00:00Z"}}, PhotoAttempted: true}, nil
	}
	open := func(t *testing.T, dir string) http.Handler {
		t.Helper()
		m, err := citymap.Load(data, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		if err := m.EnableFullResearch(dir, 1, 1, research); err != nil {
			t.Fatal(err)
		}
		return New(nil, &fakeIllustrator{}, nil, nil, "", s, m)
	}
	app := open(t, journal)
	remaining := func(t *testing.T, app http.Handler, want int) {
		t.Helper()
		q := readAPIResponse[citymap.ResearchQuota](t, sessionRequest(app, "GET", "/v1/research/quota", visitor), 200)
		if !q.Enabled || q.Unlimited || q.PersonalRemaining == nil || *q.PersonalRemaining != want || q.GlobalRemaining == nil || *q.GlobalRemaining != want {
			t.Fatalf("expected %d remaining, got %+v", want, q)
		}
	}

	// Break only the atomic journal replacement. This works even when tests
	// run as root and leaves the trace directory usable.
	path := filepath.Join(journal, "research.json")
	if err := os.Rename(path, path+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	failed := sessionRequest(app, "POST", start, visitor)
	checkAPIError(t, failed, 500, "research unavailable")
	remaining(t, app, 1)
	d := readAPIResponse[citymap.Detail](t, request(app, "GET", public, ""), 200)
	if d.Status != "metadata_only" || calls.Load() != 0 {
		t.Fatalf("rejected reservation: status %s, calls %d", d.Status, calls.Load())
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".bak", path); err != nil {
		t.Fatal(err)
	}

	reqCtx, disconnect := context.WithCancel(t.Context())
	req := httptest.NewRequestWithContext(reqCtx, "POST", start, nil)
	req.Header.Set("Authorization", "Bearer "+visitor)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	disconnect()
	d = readAPIResponse[citymap.Detail](t, w, 202)
	if d.Status != "researching" || w.Header().Get("Retry-After") != "3" {
		t.Fatalf("accepted: %s, %v", w.Body, w.Header())
	}
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("research worker never started")
	}
	d = readAPIResponse[citymap.Detail](t, request(app, "GET", public, ""), 200)
	if d.Status != "researching" || d.Stage != "research" {
		t.Fatalf("reopened card: %+v", d)
	}
	d = readAPIResponse[citymap.Detail](t, sessionRequest(app, "POST", start, visitor), 202)
	if d.Status != "researching" || calls.Load() != 1 {
		t.Fatalf("duplicate start: %+v, calls %d", d, calls.Load())
	}
	remaining(t, app, 0)

	t.Run("restart with only a reservation on disk", func(t *testing.T) {
		// The worker is paused after a durable stage, giving the new instance
		// exactly the files it would see following an abrupt shutdown.
		snapshot := t.TempDir()
		if err := os.CopyFS(snapshot, os.DirFS(journal)); err != nil {
			t.Fatal(err)
		}
		restarted := open(t, snapshot)
		for _, r := range []*httptest.ResponseRecorder{request(restarted, "GET", public, ""), sessionRequest(restarted, "POST", start, visitor)} {
			d := readAPIResponse[citymap.Detail](t, r, 200)
			if d.Status != "failed" || d.Reason != "interrupted" || len(d.Info) != 0 {
				t.Fatalf("interrupted reservation: %s", r.Body)
			}
		}
		remaining(t, restarted, 0)
		if calls.Load() != 1 {
			t.Fatalf("replayed interrupted work: %d calls", calls.Load())
		}
	})

	finish()
	deadline := time.Now().Add(3 * time.Second)
	for {
		d = readAPIResponse[citymap.Detail](t, request(app, "GET", public, ""), 200)
		if d.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker did not finish after disconnect: %+v", d)
		}
		time.Sleep(time.Millisecond)
	}
	restarted := open(t, journal)
	for _, r := range []*httptest.ResponseRecorder{request(restarted, "GET", public, ""), sessionRequest(restarted, "POST", start, visitor)} {
		d := readAPIResponse[citymap.Detail](t, r, 200)
		if d.Status != "partial" || d.PhotoStatus != "not_tried" || d.Info["purpose"].Value != "Hotel" {
			t.Fatalf("restored card: %s", r.Body)
		}
	}
	remaining(t, restarted, 0)
	card := readAPIResponse[houses.House](t, request(restarted, "GET", "/v1/house?city=samui&address=Fixture+Hotel", ""), 200)
	if card.FeatureID != "samui-osm-way-7" || card.Photo != nil || card.Illustration == "" {
		t.Fatalf("reopened card without a photo: %+v", card)
	}
	checkAPIError(t, request(restarted, "GET", houses.PhotoPath+card.ID(), ""), 404, "No such photo")
	// The drawing is found without a photo.
	if r := sessionRequest(restarted, "POST", card.Illustration, visitor); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if calls.Load() != 1 {
		t.Fatalf("replayed completed work: %d calls", calls.Load())
	}

	// The failed reservation and the successful retry are distinct attempts.
	first := readAPIResponse[citymap.TracePage](t, sessionRequest(restarted, "GET", traces+"&offset=0&limit=1", owner), 200)
	second := readAPIResponse[citymap.TracePage](t, sessionRequest(restarted, "GET", traces+"&offset=1&limit=100", owner), 200)
	if first.Total != 2 || len(first.Runs) != 1 || first.NextOffset == nil || *first.NextOffset != 1 || second.Total != 2 || len(second.Runs) != 1 || second.NextOffset != nil {
		t.Fatalf("trace pages: %+v %+v", first, second)
	}
	if first.Runs[0].Status != "partial" || second.Runs[0].Status != "failed" || first.Runs[0].RunID == second.Runs[0].RunID {
		t.Fatalf("trace history after restart: %+v %+v", first, second)
	}
	for _, tc := range []struct {
		path    string
		code    int
		message string
	}{
		{traces + "&offset=-1", 400, "invalid offset"}, {traces + "&limit=101", 400, "invalid limit"},
		{feature + "/research/traces?city=unknown", 400, "unsupported city"}, {"/v1/feature/missing/research/traces?city=samui", 404, "feature not found"},
	} {
		checkAPIError(t, sessionRequest(restarted, "GET", tc.path, owner), tc.code, tc.message)
	}
	checkAPIError(t, sessionRequest(restarted, "POST", start, "expired-session"), 401, "sign in to research")
	t.Run("private trace store unavailable", func(t *testing.T) {
		unavailable := t.TempDir()
		writeFixture(t, unavailable, "research-traces", "occupied")
		degraded := open(t, unavailable)
		checkAPIError(t, sessionRequest(degraded, "GET", traces, owner), 503, "Research trace unavailable")
		if d := readAPIResponse[citymap.Detail](t, request(degraded, "GET", public, ""), 200); d.Status != "metadata_only" {
			t.Fatalf("public card: %+v", d)
		}
	})
}

package pictures

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

func TestProblemsPersistence(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir, Cities["spb"], nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	s.now = func() time.Time { return now }
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.mutex.Lock()
			defer s.mutex.Unlock()
			if err := s.recordProblems("abcd", []diagnostic{noteDiagnostic("поиск фото", errors.New("secret TOKEN hidden"))}, "recovered"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if err := s.recordProblems("abcd"+betaSuffix, []diagnostic{{stage: "painting", category: category(context.DeadlineExceeded)}}, "failed"); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(s.problemsPath()); err != nil || strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "TOKEN") {
		t.Fatalf("unsafe journal: %s %v", raw, err)
	}
	if _, err := s.Reset(); err != nil {
		t.Fatal(err)
	}
	s, err = NewService(dir, Cities["spb"], nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	page := s.Problems(ProblemFilter{Algorithm: "classic", Status: "recovered", Limit: 1})
	if page.Total != 1 || len(page.Problems) != 1 || page.Problems[0].Count != 20 || page.Problems[0].Category != "other" {
		t.Fatalf("%+v", page)
	}
	page = s.Problems(ProblemFilter{Limit: 1})
	if page.Total != 2 || page.NextOffset == nil || *page.NextOffset != 1 {
		t.Fatalf("%+v", page)
	}
	page = s.Problems(ProblemFilter{Algorithm: "beta", Status: "failed", Limit: 1})
	if page.Total != 1 || page.Problems[0].HouseID != "abcd" || page.Problems[0].Category != "timeout" {
		t.Fatalf("%+v", page)
	}
	if page := s.Problems(ProblemFilter{From: now.Add(time.Second)}); page.Total != 0 {
		t.Fatalf("%+v", page)
	}
	s.now = func() time.Time { return now.Add(problemRetention + time.Second) }
	if page := s.Problems(ProblemFilter{}); page.Total != 0 {
		t.Fatalf("old data: %+v", page)
	}
}

func TestProblemsBetaIsolated(t *testing.T) {
	s, err := NewService(t.TempDir(), Cities["spb"], &betaStudio{failBeta: true}, 10)
	if err != nil {
		t.Fatal(err)
	}
	s.load = loadAll
	house := houses.House{Address: "a"}
	if _, err := s.StartPair(house, "private-session", false); err != nil {
		t.Fatal(err)
	}
	classic, beta := waitVariants(t, s, house)
	if classic.Status != Ready || beta.Status != Failed {
		t.Fatalf("classic %v beta %v", classic.Status, beta.Status)
	}
	page := s.Problems(ProblemFilter{Status: "failed"})
	if page.Total != 1 || page.Problems[0].Algorithm != "beta" || page.Problems[0].Stage != "painting" || page.Problems[0].HouseID != house.ID() {
		t.Fatalf("%+v", page)
	}
	raw, err := os.ReadFile(s.problemsPath())
	if err != nil || strings.Contains(string(raw), "private-session") || strings.Contains(string(raw), "paint failed") {
		t.Fatalf("%s %v", raw, err)
	}
}

func TestProblemsBoundsAndCategories(t *testing.T) {
	now := time.Now().UTC()
	items := make([]Problem, maxProblems+5)
	for i := range items {
		items[i].LastAt = now.Add(time.Duration(-i) * time.Second)
	}
	items[0].LastAt = now.Add(-problemRetention - time.Second)
	if result := trimProblems(items, now); len(result) != maxProblems || result[0].LastAt != now.Add(-time.Second) {
		t.Fatalf("retention/order: %d %+v", len(result), result[0])
	}
	for _, item := range []struct {
		err  error
		want string
	}{
		{&statusError{code: 429}, "rate_limited"},
		{&statusError{code: 401}, "provider_auth"},
		{&statusError{code: 503}, "provider_unavailable"},
		{invalidAnswer{errors.New("private payload")}, "invalid_response"},
		{ErrRefused, "refused"},
		{context.Canceled, "cancelled"},
	} {
		if got := category(item.err); got != item.want {
			t.Errorf("category %s != %s", got, item.want)
		}
	}
}

func TestProblemGroupsKeepSafeHTTPDetails(t *testing.T) {
	s, err := NewService(t.TempDir(), Cities["spb"], nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"invalid_argument", "invalid_argument", "invalid_prompt"} {
		d := diagnose("painting", &statusError{code: 400, providerCode: code, operation: "paint"})
		if err := s.recordProblems("house", []diagnostic{d}, "failed"); err != nil {
			t.Fatal(err)
		}
	}
	page := s.Problems(ProblemFilter{})
	if page.Total != 2 {
		t.Fatal(page)
	}
	for _, p := range page.Problems {
		if p.HTTPStatus != 400 || p.Operation != "paint" || p.ProviderCode == "" {
			t.Fatal(p)
		}
		if p.ProviderCode == "invalid_argument" && p.Count != 2 {
			t.Fatal(p)
		}
	}
}

package aiauto

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestCombinedMoscowBudgetAndNoReplay(t *testing.T) {
	dir := t.TempDir()
	g, e := Open(dir, true)
	if e != nil {
		t.Fatal(e)
	}
	// Midnight Moscow = 21:00 UTC; 200000 / 3000 = 66 admitted jobs.
	now := time.Date(2026, 12, 31, 20, 59, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	if g.Available("msk", "a", "facts", 3000) {
		t.Fatal("default enabled")
	}
	if _, e = g.Configure(true, false); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 66; i++ {
		id := fmt.Sprint(i)
		kind := "facts"
		if i%2 == 1 {
			kind = "image"
		}
		if e = g.Reserve("msk", id, kind, 3000); e != nil {
			t.Fatal(i, e)
		}
		if g.Available("msk", "new", "facts", 3000) {
			t.Fatal("second in-flight")
		}
		if !g.CanDispatch("msk", id, kind) {
			t.Fatal("reservation unavailable")
		}
		if e = g.Finish("msk", id, kind, "completed"); e != nil {
			t.Fatal(e)
		}
	}
	s, e := g.Status()
	if e != nil || s.Day != "2026-12-31" || s.ReservedMilliRub != 198000 || s.RemainingMilliRub != 2000 || s.FactsCount != 33 || s.ImageCount != 33 || s.ActualMilliRub != nil {
		t.Fatal(s, e)
	}
	if e = g.Reserve("msk", "new", "facts", 3000); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	now = now.Add(time.Minute)
	s, e = g.Status()
	if e != nil || s.Day != "2027-01-01" || s.ReservedMilliRub != 0 || s.RemainingMilliRub != 200000 {
		t.Fatal(s, e)
	}
	if g.Available("msk", "0", "facts", 3000) {
		t.Fatal("day reset repeated exact building")
	}
	if e = g.Reserve("nyc", "new", "image", 3000); e != nil {
		t.Fatal(e)
	}
	g.Close()
	g, e = Open(dir, true)
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	g.now = func() time.Time { return now }
	s, e = g.Status()
	if e != nil || !s.Halted || s.UnknownExposureMilliRub != 3000 || s.Enabled {
		t.Fatal(s, e)
	}
	if _, e = g.Configure(true, true); e != nil {
		t.Fatal(e)
	}
	if g.Available("nyc", "new", "image", 3000) {
		t.Fatal("unknown replay")
	}
}
func TestConcurrentSharedAutoSingleAdmissionAndDisabled(t *testing.T) {
	dir := t.TempDir()
	g, e := Open(dir, true)
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	if _, e = g.Configure(true, false); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	wg.Add(2)
	go func() { defer wg.Done(); results <- g.Reserve("spb", "id", "facts", 3000) }()
	go func() { defer wg.Done(); results <- g.Reserve("spb", "id", "image", 3000) }()
	wg.Wait()
	close(results)
	ok := 0
	for e := range results {
		if e == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatal(ok)
	}
	other, _ := Open(dir, true)
	defer other.Close()
	if _, e = other.Status(); !errors.Is(e, ErrUnavailable) {
		t.Fatal(e)
	}
	if _, e = g.Configure(false, false); e != nil {
		t.Fatal(e)
	}
	if g.CanDispatch("spb", "id", "facts") || g.CanDispatch("spb", "id", "image") {
		t.Fatal("dispatch after disable")
	}
	if g.AttemptStatus("spb", "id", "facts") == "reserved" {
		if e = g.Finish("spb", "id", "facts", "failed"); e != nil {
			t.Fatal(e)
		}
	} else {
		if e = g.Finish("spb", "id", "image", "failed"); e != nil {
			t.Fatal(e)
		}
	}
	s, e := g.Status()
	if e != nil || !s.Halted || s.ReservedMilliRub != 3000 {
		t.Fatal(s, e)
	}
}

func TestInitialApprovalDoesNotOverrideLaterPause(t *testing.T) {
	dir := t.TempDir()
	g, e := Open(dir, false, true)
	if e != nil {
		t.Fatal(e)
	}
	s, e := g.Status()
	if e != nil || s.Enabled || s.OwnerEnabled {
		t.Fatal(s, e)
	}
	g.Close()
	g, e = Open(dir, true, true)
	if e != nil {
		t.Fatal(e)
	}
	s, e = g.Status()
	if e != nil || !s.Enabled || !s.OwnerEnabled {
		t.Fatal(s, e)
	}
	s, e = g.Configure(false, false)
	if e != nil || s.Enabled || s.OwnerEnabled {
		t.Fatal(s, e)
	}
	g.Close()
	g, e = Open(dir, true, true)
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	s, e = g.Status()
	if e != nil || s.Enabled || s.OwnerEnabled {
		t.Fatal("initial config overrode owner pause", s, e)
	}
}

func TestStagedExplicitPauseSurvivesPrivateDefaultActivation(t *testing.T) {
	dir := t.TempDir()
	off, e := Open(dir, false, false)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = off.Status(); e != nil {
		t.Fatal(e)
	}
	if s, e := off.Configure(false, false); e != nil || s.Enabled || s.OwnerEnabled || s.ReservedMilliRub != 0 {
		t.Fatal(s, e)
	}
	off.Close()
	on, e := Open(dir, true, true)
	if e != nil {
		t.Fatal(e)
	}
	defer on.Close()
	if s, e := on.Status(); e != nil || s.Enabled || s.OwnerEnabled || !s.Configured || s.ReservedMilliRub != 0 {
		t.Fatal("owner pause overwritten", s, e)
	}
	if on.Available("msk", "fixture", "facts", JobMilliRub) {
		t.Fatal("paused guard admitted paid")
	}
	if s, e := on.Configure(true, false); e != nil || !s.Enabled || s.ReservedMilliRub != 0 {
		t.Fatal("explicit resume should not dispatch", s, e)
	}
}

func TestEntryIntentEpochPauseResumeAndRestart(t *testing.T) {
	dir := t.TempDir()
	g, e := Open(dir, true, true)
	if e != nil {
		t.Fatal(e)
	}
	initial := g.Intent()
	if initial == 0 {
		t.Fatal("missing initial intent")
	}
	if _, e = g.Configure(false, false); e != nil {
		t.Fatal(e)
	}
	if g.Intent() != 0 || g.IntentValid(initial) {
		t.Fatal("paused intent still authorized")
	}
	if _, e = g.Configure(true, false); e != nil {
		t.Fatal(e)
	}
	resumed := g.Intent()
	if resumed == 0 || resumed == initial || g.IntentValid(initial) || g.ReserveIntent("msk", "stale", "facts", JobMilliRub, initial) == nil {
		t.Fatal("old free callback resurrected")
	}
	if e = g.ReserveIntent("msk", "fresh", "facts", JobMilliRub, resumed); e != nil {
		t.Fatal(e)
	}
	if !g.CanDispatch("msk", "fresh", "facts") {
		t.Fatal("fresh accepted denied")
	}
	if _, e = g.Configure(false, false); e != nil {
		t.Fatal(e)
	}
	if _, e = g.Configure(true, false); e != nil {
		t.Fatal(e)
	}
	if g.CanDispatch("msk", "fresh", "facts") {
		t.Fatal("previous accepted work resumed after pause")
	}
	if g.ReserveIntent("msk", "second-tab", "image", JobMilliRub, g.Intent()) == nil {
		t.Fatal("simultaneous admission despite reserved")
	}
	stale := g.Intent()
	g.Close()
	g, e = Open(dir, true, true)
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	s, e := g.Status()
	if e != nil || !s.Halted || s.UnknownExposureMilliRub != JobMilliRub || g.IntentValid(stale) || g.CanDispatch("msk", "fresh", "facts") {
		t.Fatal("interrupted work replayed", s, e)
	}
	if _, e = g.Configure(true, true); e != nil {
		t.Fatal(e)
	}
	if g.IntentValid(stale) || g.ReserveIntent("msk", "fresh", "facts", JobMilliRub, g.Intent()) == nil {
		t.Fatal("previous lifetime attempt replayed")
	}
}

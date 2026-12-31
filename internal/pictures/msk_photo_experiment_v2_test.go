package pictures

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

func v1TerminalFixture(t *testing.T, dir string) []byte {
	t.Helper()
	ids := []string{"msk-osm-way-31251336", "msk-osm-way-39690142", "msk-osm-way-503287431", "msk-osm-relation-15540951", "msk-osm-way-31793990"}
	s := MskPhotoExperimentStatus{Version: 1, ReservedMilliRub: 5000, MaxMilliRub: 5000}
	for _, id := range ids {
		s.Attempts = append(s.Attempts, MskPhotoAttempt{ID: id, Variant: 1, At: time.Now().UTC(), State: "complete_unverified"})
	}
	if e := mskPhotoExperimentSave(dir, s); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(dir, "msk-photo-experiment-v1.ledger"))
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestMskPhotoV2PairedGuard(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	run := func(id string, v int, ready bool) (MskPhotoExperimentStatus, error) {
		return mskPhotoV2Run(context.Background(), dir, id, citymap.MoscowPhotoDevAddress(id), v, func() bool { return ready }, func(ctx context.Context, q string) ([]WebPhoto, error) {
			calls++
			if aiExpenseWorkflow(ctx) != "msk_photo_experiment_v2" || !strings.Contains(q, `Москва "`) || !strings.HasSuffix(q, `" фасад здания`) {
				t.Fatal(q)
			}
			s, e := mskPhotoV2Load(dir)
			if e != nil || s.ReservedMilliRub != calls*1000 || s.Attempts[len(s.Attempts)-1].State != "reserved" {
				t.Fatal(s, e)
			}
			return []WebPhoto{{Page: "https://commons.wikimedia.org/wiki/File:Candidate.jpg"}, {Page: "https://evil.example/photo.jpg", Thumbnail: "https://protected.example/raw.jpg"}}, nil
		})
	}
	first := mskPhotoV2Targets[0].ID
	if _, e := run(first, 2, true); !errors.Is(e, ErrMskPhotoExperimentLimit) {
		t.Fatal("v1 incomplete admitted", e)
	}
	old := v1TerminalFixture(t, dir)
	if _, e := run("msk-osm-way-31251336", 2, true); !errors.Is(e, ErrMskPhotoExperimentDenied) {
		t.Fatal(e)
	}
	if _, e := run(first, 1, true); !errors.Is(e, ErrMskPhotoExperimentDenied) {
		t.Fatal(e)
	}
	if _, e := run(first, 2, false); !errors.Is(e, ErrMskPhotoExperimentUnavailable) {
		t.Fatal(e)
	}
	for _, target := range mskPhotoV2Targets {
		s, e := run(target.ID, 2, true)
		if e != nil || !s.Attempts[len(s.Attempts)-1].Diagnostics.valid(1) {
			t.Fatal(s, e)
		}
	}
	if _, e := run(first, 2, true); !errors.Is(e, ErrMskPhotoExperimentLimit) {
		t.Fatal(e)
	}
	s, e := mskPhotoV2Load(dir)
	if e != nil || s.ReservedMilliRub != 4000 || len(s.Attempts) != 4 || calls != 4 {
		t.Fatal(s, e, calls)
	}
	current, e := os.ReadFile(filepath.Join(dir, "msk-photo-experiment-v1.ledger"))
	if e != nil || string(current) != string(old) {
		t.Fatal("v1 changed", e)
	}
	b, e := os.ReadFile(filepath.Join(dir, mskPhotoV2File))
	if e != nil || strings.Contains(string(b), "protected.example") || strings.Contains(string(b), "evil.example") {
		t.Fatal("raw provider info retained", e)
	}
	service, e := NewService(dir, Cities["spb"], NewYandex("fixture", "fixture"), 20)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = service.Reset(); e != nil {
		t.Fatal(e)
	}
	s, e = mskPhotoV2Load(dir)
	if e != nil || s.ReservedMilliRub != 4000 {
		t.Fatal("reset lost v2 reservations", s, e)
	}
}
func TestMskPhotoV2UnknownCorrupt(t *testing.T) {
	dir := t.TempDir()
	v1TerminalFixture(t, dir)
	calls := 0
	run := func(id string) (MskPhotoExperimentStatus, error) {
		return mskPhotoV2Run(context.Background(), dir, id, citymap.MoscowPhotoDevAddress(id), 2, func() bool { return true }, func(context.Context, string) ([]WebPhoto, error) { calls++; return nil, errors.New("429 or unknown") })
	}
	s, e := run(mskPhotoV2Targets[0].ID)
	if e != nil || s.Attempts[0].State != "unknown" || s.ReservedMilliRub != 1000 {
		t.Fatal(s, e)
	}
	if _, e = run(mskPhotoV2Targets[1].ID); !errors.Is(e, ErrMskPhotoExperimentLimit) {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, mskPhotoV2File), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = run(mskPhotoV2Targets[1].ID); !errors.Is(e, ErrMskPhotoExperimentUnavailable) {
		t.Fatal(e)
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
func TestMskPhotoV2ConservativeTitleFilterAndDiagnostics(t *testing.T) {
	t5, _ := mskPhotoV2TargetFor("msk-osm-way-503287431")
	t10, _ := mskPhotoV2TargetFor("msk-osm-way-31793990")
	if !mskPhotoV2TitleConflict(t5, "File:Moscow, Malaya Molchanovka 6.jpg") || !mskPhotoV2TitleConflict(t5, "File:Малая Молчановка 7 строение 3.jpg") || !mskPhotoV2TitleConflict(t10, "File:Moscow, Pechatnikov Lane 16.jpg") {
		t.Fatal("explicit mismatch not filtered")
	}
	for _, title := range []string{"File:M Molchanovka 8 June 2009 08.JPG", "File:Малая Молчановка 7.jpg", "File:Малая Молчановка 7 строение 4.jpg", "File:Malaya Molchanovka 8 June 2009.jpg", "File:Malaya Molchanovka 2025.jpg", "File:generic.jpg"} {
		if mskPhotoV2TitleConflict(t5, title) {
			t.Fatal("inconclusive title incorrectly rejected", title)
		}
	}
	safe := WebPhoto{Page: "https://commons.wikimedia.org/wiki/File:Candidate.jpg", Thumbnail: "https://evil.example/image.jpg"}
	candidates, d := mskPhotoV2Candidates(t5, []WebPhoto{safe, safe, {Page: "https://commons.wikimedia.org/wiki/File:Moscow,_Malaya_Molchanovka_6.jpg"}, {Page: "https://other.example/article"}, {Page: "https://commons.wikimedia.org/wiki/File:bad.jpg?q=1"}, {}})
	if len(candidates) != 1 || d.DuplicateCandidates != 1 || d.FilteredIdentityHint != 1 || d.FilteredHost != 1 || d.FilteredUnsafe != 2 || !d.valid(1) {
		t.Fatal(candidates, d)
	}
}

func TestMskPhotoV2StatusDisabledPrerequisiteAndExpenseJournal(t *testing.T) {
	dir := t.TempDir()
	l, e := OpenAIExpenseLedger(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	y := NewYandex("fixture", "fixture")
	y.RequireAIExpenseLedger(l)
	s, e := NewService(dir, Cities["spb"], y, 20)
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("MAP_MSK_PHOTO_EXPERIMENT_V2_ENABLED", "false")
	got, e := s.MskPhotoExperimentV2Status()
	if e != nil || got.Enabled || got.MaxMilliRub != 4000 || len(got.AllowedIDs) != 0 || got.Version != 2 {
		t.Fatal(got, e)
	}
	t.Setenv("MAP_MSK_PHOTO_EXPERIMENT_V2_ENABLED", "true")
	got, e = s.MskPhotoExperimentV2Status()
	if e != nil || got.Enabled || len(got.AllowedIDs) != 4 || got.MaxVariant != 2 {
		t.Fatal(got, e)
	}
	v1TerminalFixture(t, dir)
	got, e = s.MskPhotoExperimentV2Status()
	if e != nil || !got.Enabled || got.ReservedMilliRub != 0 {
		t.Fatal(got, e)
	}
	l.Close()
	got, e = s.MskPhotoExperimentV2Status()
	if e != nil || got.Enabled {
		t.Fatal(got, e)
	}
}
func TestMskPhotoV2ConcurrentAdmission(t *testing.T) {
	dir := t.TempDir()
	v1TerminalFixture(t, dir)
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	id := mskPhotoV2Targets[0].ID
	go func() {
		_, e := mskPhotoV2Run(context.Background(), dir, id, citymap.MoscowPhotoDevAddress(id), 2, func() bool { return true }, func(context.Context, string) ([]WebPhoto, error) { close(started); <-release; return nil, nil })
		done <- e
	}()
	select {
	case <-started:
	case e := <-done:
		t.Fatal("first call not reserved", e)
	case <-time.After(5 * time.Second):
		t.Fatal("wait for mocked dispatch")
	}
	other := mskPhotoV2Targets[1].ID
	_, e := mskPhotoV2Run(context.Background(), dir, other, citymap.MoscowPhotoDevAddress(other), 2, func() bool { return true }, func(context.Context, string) ([]WebPhoto, error) {
		t.Error("concurrent dispatch admitted")
		return nil, nil
	})
	close(release)
	if !errors.Is(e, ErrMskPhotoExperimentUnavailable) {
		t.Fatal(e)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	got, e := mskPhotoV2Load(dir)
	if e != nil || got.ReservedMilliRub != 1000 || len(got.Attempts) != 1 {
		t.Fatal(got, e)
	}
}

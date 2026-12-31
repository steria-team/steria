package pictures

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func TestMskPhotoExperimentGuard(t *testing.T) {
	dir := t.TempDir()
	ids := []string{"msk-osm-way-31251336", "msk-osm-way-39690142", "msk-osm-way-503287431", "msk-osm-relation-15540951", "msk-osm-way-31793990"}
	c := mskPhotoExperimentConfig{IDs: map[string]bool{}, MaxVariant: 1}
	for _, id := range ids {
		c.IDs[id] = true
	}
	calls := 0
	discover := func(ctx context.Context, q string) ([]WebPhoto, error) {
		calls++
		if aiExpenseWorkflow(ctx) != "msk_photo_experiment" || !strings.Contains(q, "Москва") {
			t.Fatal("wrong workflow/query")
		}
		s, e := mskPhotoExperimentLoad(dir)
		if e != nil || s.Attempts[len(s.Attempts)-1].State != "reserved" || s.ReservedMilliRub != calls*1000 {
			t.Fatal("dispatch not durably reserved", s, e)
		}
		return []WebPhoto{{Page: "https://commons.wikimedia.org/wiki/File:Exact_candidate.jpg", Thumbnail: "https://protected.example/raw.jpg"}, {Page: "https://pastvu.com/p/42"}, {Page: "https://protected.example/raw.jpg"}}, nil
	}
	run := func(id, address string, variant int, ready bool) (MskPhotoExperimentStatus, error) {
		return mskPhotoExperimentRun(context.Background(), dir, id, address, variant, c, func() bool { return ready }, discover)
	}
	if _, e := run(ids[0], "wrong", 1, true); !errors.Is(e, ErrMskPhotoExperimentDenied) {
		t.Fatal(e)
	}
	if _, e := run(ids[0], citymap.MoscowPhotoDevAddress(ids[0]), 4, true); !errors.Is(e, ErrMskPhotoExperimentDenied) {
		t.Fatal(e)
	}
	if _, e := run(ids[0], citymap.MoscowPhotoDevAddress(ids[0]), 1, false); !errors.Is(e, ErrMskPhotoExperimentUnavailable) {
		t.Fatal(e)
	}
	for _, id := range ids {
		for v := 1; v <= 1; v++ {
			s, e := run(id, citymap.MoscowPhotoDevAddress(id), v, true)
			if e != nil || len(s.Attempts[len(s.Attempts)-1].Candidates) != 2 {
				t.Fatal(s, e)
			}
		}
	}
	if calls != 5 {
		t.Fatal(calls)
	}
	if _, e := run(ids[0], citymap.MoscowPhotoDevAddress(ids[0]), 1, true); !errors.Is(e, ErrMskPhotoExperimentLimit) {
		t.Fatal(e)
	}
	// Reconfigured sixth ID cannot reset the lifetime budget.
	other := "msk-osm-way-218601510"
	c.IDs = map[string]bool{other: true}
	if _, e := run(other, citymap.MoscowPhotoDevAddress(other), 1, true); !errors.Is(e, ErrMskPhotoExperimentDenied) {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(dir, "msk-photo-experiment-v1.ledger"))
	if e != nil || strings.Contains(string(b), "protected.example") || strings.Contains(string(b), "thumbnail") {
		t.Fatal("unsafe output", e)
	}
}
func TestMskPhotoExperimentUnknownAndCorruption(t *testing.T) {
	dir := t.TempDir()
	id := "msk-osm-way-31251336"
	c := mskPhotoExperimentConfig{map[string]bool{id: true}, 1}
	calls := 0
	run := func(v int) (MskPhotoExperimentStatus, error) {
		return mskPhotoExperimentRun(context.Background(), dir, id, citymap.MoscowPhotoDevAddress(id), v, c, func() bool { return true }, func(context.Context, string) ([]WebPhoto, error) {
			calls++
			return nil, errors.New("unknown raw response")
		})
	}
	s, e := run(1)
	if e != nil || s.Attempts[0].State != "unknown" || s.ReservedMilliRub != 1000 {
		t.Fatal(s, e)
	}
	if _, e = run(1); !errors.Is(e, ErrMskPhotoExperimentLimit) {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "msk-photo-experiment-v1.ledger"), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = run(1); !errors.Is(e, ErrMskPhotoExperimentUnavailable) {
		t.Fatal(e)
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
func TestMskPhotoExperimentConfig(t *testing.T) {
	t.Setenv("MAP_MSK_PHOTO_EXPERIMENT_ENABLED", "false")
	t.Setenv("MAP_MSK_PHOTO_EXPERIMENT_IDS", "msk-osm-way-31251336")
	t.Setenv("MAP_MSK_PHOTO_EXPERIMENT_MAX_VARIANT", "1")
	if _, ok := mskPhotoConfig(); ok {
		t.Fatal("not disabled")
	}
	t.Setenv("MAP_MSK_PHOTO_EXPERIMENT_ENABLED", "true")
	if c, ok := mskPhotoConfig(); !ok || c.MaxVariant != 1 {
		t.Fatal(c)
	}
	t.Setenv("MAP_MSK_PHOTO_EXPERIMENT_IDS", "msk-osm-way-525472146")
	if _, ok := mskPhotoConfig(); ok {
		t.Fatal("addressless accepted")
	}
	t.Setenv("MAP_MSK_PHOTO_EXPERIMENT_IDS", "msk-osm-way-31251336")
	t.Setenv("MAP_MSK_PHOTO_EXPERIMENT_MAX_VARIANT", "4")
	if _, ok := mskPhotoConfig(); ok {
		t.Fatal("invalid cap accepted")
	}
}

func TestMskPhotoExperimentSurvivesDrawingReset(t *testing.T) {
	dir := t.TempDir()
	id := "msk-osm-way-31251336"
	c := mskPhotoExperimentConfig{map[string]bool{id: true}, 1}
	s, e := mskPhotoExperimentRun(context.Background(), dir, id, citymap.MoscowPhotoDevAddress(id), 1, c, func() bool { return true }, func(context.Context, string) ([]WebPhoto, error) { return nil, nil })
	if e != nil || s.ReservedMilliRub != 1000 {
		t.Fatal(s, e)
	}
	service, e := NewService(dir, Cities["spb"], NewYandex("fixture", "fixture"), 20)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = service.Reset(); e != nil {
		t.Fatal(e)
	}
	s, e = mskPhotoExperimentLoad(dir)
	if e != nil || s.ReservedMilliRub != 1000 {
		t.Fatal(s, e)
	}
}

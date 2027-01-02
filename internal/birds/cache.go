package birds

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const day = 24 * time.Hour
const observationTTL = 30 * time.Minute

type snapshot[T any] struct {
	Data  T         `json:"data"`
	At    time.Time `json:"updated_at"`
	Stale bool      `json:"-"`
}
type flight struct {
	done  chan struct{}
	value any
	err   error
}

// One immutable JSON table per scope. No global rewrite of the entire
// catalogue on each media update. Publish only after a successful rename.
func save(dir, key string, v any) error {
	f, err := os.CreateTemp(dir, ".birds-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(v)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, key+".json"))
}
func read[T any](dir, key string) (T, error) {
	var v T
	data, err := os.ReadFile(filepath.Join(dir, key+".json"))
	if err == nil {
		err = json.Unmarshal(data, &v)
	}
	if err != nil {
		var zero T
		return zero, err
	}
	return v, nil
}
func cached[T any](ctx context.Context, s *Service, key string, ttl time.Duration, load func() (T, error)) (snapshot[T], error) {
	old, _ := read[snapshot[T]](s.dir, key)
	age := time.Since(old.At)
	kind, _, _ := strings.Cut(key, "_")
	if age >= 0 && age < ttl {
		s.stats.record("ebird", kind, 200, 0, true, recordCount(&old.Data))
		return old, nil
	}
	s.mu.Lock()
	if f := s.flights[key]; f != nil {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return snapshot[T]{}, ctx.Err()
		case <-f.done:
			return f.value.(snapshot[T]), f.err
		}
	}
	f := &flight{done: make(chan struct{})}
	s.flights[key] = f
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.flights, key); close(f.done); s.mu.Unlock() }()
	result := snapshot[T]{}
	// A previous writer may have committed between the disk read and admission.
	if last, _ := read[snapshot[T]](s.dir, key); last.At.After(old.At) && time.Since(last.At) < ttl {
		f.value = last
		return last, nil
	}
	value, err := load()
	if err == nil {
		result = snapshot[T]{Data: value, At: time.Now().UTC()}
		err = save(s.dir, key, result)
	}
	if err != nil && !old.At.IsZero() && age >= 0 && !errors.Is(err, errMissing) && (!strings.HasPrefix(key, "obs_") || age < day) {
		old.Stale = true
		result = old
		err = nil
	}
	f.value = result
	f.err = err
	return result, err
}
func (s *Service) prune() {
	files, _ := os.ReadDir(s.dir)
	for _, f := range files {
		if (!strings.HasPrefix(f.Name(), "obs_") && !strings.HasPrefix(f.Name(), "geo_")) || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		if info, err := f.Info(); err == nil && time.Since(info.ModTime()) > day {
			_ = os.Remove(filepath.Join(s.dir, f.Name()))
		}
	}
}

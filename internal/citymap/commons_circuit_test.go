package citymap

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCommonsCircuitDurableManualProbe(t *testing.T) {
	now := time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	dir := t.TempDir()
	c := OpenCommonsCircuit(dir, clock)
	c.seedRecent(nil)
	finish, blocked := c.Acquire(context.Background(), false)
	if blocked.Code != "" {
		t.Fatal(blocked)
	}
	f := finish(PhotoFailure{Code: "commons_maxlag", Status: 200, APICode: "maxlag", RetryAt: now.Add(5 * time.Minute)}, false)
	if !f.RetryAt.Equal(now.Add(5 * time.Minute)) {
		t.Fatal(f)
	}
	c = OpenCommonsCircuit(dir, clock)
	if b := c.Availability(true); b.Detail != "circuit_open" || !b.RetryAt.Equal(f.RetryAt) {
		t.Fatal(b)
	}
	now = now.Add(5 * time.Minute)
	if b := c.Availability(false); b.Detail != "manual_probe_required" {
		t.Fatal(b)
	}
	finish, blocked = c.Acquire(context.Background(), true)
	if blocked.Code != "" {
		t.Fatal(blocked)
	}
	if _, b := c.Acquire(context.Background(), true); b.Detail != "probe_busy" {
		t.Fatal(b)
	}
	finish(PhotoFailure{}, true)
	c = OpenCommonsCircuit(dir, clock)
	if c.Availability(false).Code != "" {
		t.Fatal("valid empty response did not restore health")
	}
	finish, _ = c.Acquire(context.Background(), false)
	finish(PhotoFailure{Code: "commons_request_invalid", Status: 200, APICode: "badvalue"}, false)
	if c.Availability(false).Code != "" {
		t.Fatal("invalid request is not outage")
	}
}

func TestCommonsCircuitBackoffRestartAndCorruption(t *testing.T) {
	now := time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	dir := t.TempDir()
	c := OpenCommonsCircuit(dir, clock)
	for i := 0; i < 8; i++ {
		finish, b := c.Acquire(context.Background(), true)
		if b.Code != "" {
			t.Fatal(b)
		}
		f := finish(PhotoFailure{Code: "photo_network", Detail: "dns"}, false)
		expected := time.Minute * time.Duration(1<<i)
		if expected > 30*time.Minute {
			expected = 30 * time.Minute
		}
		if !f.RetryAt.Equal(now.Add(expected)) {
			t.Fatalf("step %d: %v", i, f)
		}
		now = f.RetryAt
	}
	_, b := c.Acquire(context.Background(), true)
	if b.Code != "" {
		t.Fatal(b)
	}
	c = OpenCommonsCircuit(dir, clock)
	if b := c.Availability(true); b.Detail != "circuit_open" || b.RetryAt.Before(now.Add(time.Minute)) {
		t.Fatal(b)
	}
	if err := os.WriteFile(filepath.Join(dir, "commons-circuit.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	c = OpenCommonsCircuit(dir, clock)
	if b := c.Availability(true); b.Detail != "storage" {
		t.Fatal(b)
	}
}
func TestCommonsCircuitMigrationAndSanitization(t *testing.T) {
	now := time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	dir := t.TempDir()
	c := OpenCommonsCircuit(dir, clock)
	records := map[string]record{"old": {PhotoFailureCode: "commons_api_error", PhotoFailureStatus: 200, PhotoFailureAt: now.Add(-20 * time.Minute)}, "recent": {PhotoFailureCode: "photo_search_other", PhotoFailureAt: now}}
	c.seedRecent(records)
	if b := c.Availability(false); b.Detail != "manual_probe_required" {
		t.Fatal(b)
	}
	finish, _ := c.Acquire(context.Background(), true)
	finish(PhotoFailure{}, true)
	c = OpenCommonsCircuit(dir, clock)
	c.seedRecent(records)
	if c.Availability(false).Code != "" {
		t.Fatal("reseeded historical failure")
	}
	f := sanitizePhotoFailure(PhotoFailure{Code: "commons_api_error", APICode: "secret", Operation: "secret", Detail: "secret", Status: 1000})
	if f.APICode != "other" || f.Operation != "" || f.Detail != "other" || f.Status != 0 {
		t.Fatal(f)
	}
}

func TestCommonsSearchCodeKeepsOnlyKnownShapes(t *testing.T) {
	for code, want := range map[string]string{
		"cirrussearch-too-busy-error":          "cirrussearch-too-busy-error",
		"internal_api_error_DBQueryError":      "internal_api_error_DBQueryError",
		"cirrussearch-<b>token</b>":            "other",
		"private-secret":                       "other",
		"cirrussearch-too-busy-error\nTOKEN=1": "other",
	} {
		if f := sanitizePhotoFailure(PhotoFailure{Code: "commons_api_error", APICode: code}); f.APICode != want {
			t.Errorf("%q: got %q", code, f.APICode)
		}
	}
}

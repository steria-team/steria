package citymap

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestOwnerUnlimitedQuotaAndDurableReservation(t *testing.T) {
	dir := t.TempDir()
	features := ""
	for i := 1; i <= 8; i++ {
		if i > 1 {
			features += ","
		}
		features += fmt.Sprintf(`{"type":"Feature","id":"samui-osm-way-%d","geometry":{"type":"Point","coordinates":[100.0%d,9.5]},"properties":{"name":"Heritage Center %d","source":"OpenStreetMap"}}`, i, i, i)
	}
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(`{"type":"FeatureCollection","features":[`+features+`]}`), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	gate := make(chan struct{}, 8)
	fn := func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		calls.Add(1)
		<-gate
		return ResearchResult{}, nil
	}
	store := t.TempDir()
	if err = m.EnableFullResearch(store, 2, 1, fn); err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 12, 30, 23, 59, 59, 0, time.UTC)
	m.research.now = func() time.Time { return fixed }
	start := func(i int, user string, owner bool, want int, reason string) {
		t.Helper()
		d, code, e := m.StartAuthenticated(context.Background(), "samui", fmt.Sprintf("samui-osm-way-%d", i), user, owner)
		if e != nil || code != want || reason != "" && d.Reason != reason {
			t.Fatalf("%d %s %v %d %v", i, d.Reason, e, code, d)
		}
	}
	drain := func(n int32) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for calls.Load() < n || len(m.research.slots) > 0 {
			if time.Now().After(deadline) {
				t.Fatal("workers did not drain", calls.Load())
			}
			time.Sleep(time.Millisecond)
		}
	}
	// Owner usage must not consume visitor quota.
	start(1, "owner", true, 202, "")
	q := m.Quota("visitor", false)
	if *q.PersonalRemaining != 1 || *q.GlobalRemaining != 2 || q.ResetAt != nextUTCReset(fixed) {
		t.Fatal(q)
	}
	gate <- struct{}{}
	drain(1)
	start(2, "visitor", false, 202, "")
	start(3, "visitor", false, 429, "daily_limit")
	gate <- struct{}{}
	drain(2)
	start(3, "visitor2", false, 202, "")
	gate <- struct{}{}
	drain(3)
	start(4, "visitor3", false, 429, "daily_limit")
	// Owner after both visitor quotas exhausted, with a busy snapshot and dedup.
	start(4, "owner", true, 202, "")
	start(4, "visitor", false, 202, "")
	start(5, "owner", true, 202, "")
	start(6, "owner", true, 429, "busy")
	q = m.Quota("owner", true)
	if !q.Unlimited || !q.Busy || q.PersonalRemaining != nil || q.GlobalRemaining != nil {
		t.Fatal(q)
	}
	data, e := os.ReadFile(m.research.filename)
	if e != nil {
		t.Fatal(e)
	}
	var saved journal
	if e = json.Unmarshal(data, &saved); e != nil || saved.OwnerTotal != 3 || saved.Total != 2 || len(saved.Users) != 2 || saved.Records[key("samui", "samui-osm-way-4")].Status != "researching" {
		t.Fatal(e, saved)
	}
	// Restart from a snapshot of durable reservation file, no replay.
	copied := t.TempDir()
	if e = os.WriteFile(filepath.Join(copied, "research.json"), data, 0600); e != nil {
		t.Fatal(e)
	}
	m2, e := Load(dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = m2.EnableFullResearch(copied, 2, 1, fn); e != nil {
		t.Fatal(e)
	}
	m2.research.now = func() time.Time { return fixed }
	d, _ := m2.Detail("samui", "samui-osm-way-4")
	if d.Status != "failed" || d.Reason != "interrupted" {
		t.Fatal(d)
	}
	q = m2.Quota("visitor3", false)
	if *q.GlobalRemaining != 0 || m2.research.db.OwnerTotal != 3 {
		t.Fatal(q)
	}
	gate <- struct{}{}
	gate <- struct{}{}
	drain(5)
	if calls.Load() != 5 {
		t.Fatal(calls.Load())
	}
	// Read-only rollover: reset without mutating stored counters.
	m2.research.now = func() time.Time { return fixed.Add(time.Second) }
	q = m2.Quota("visitor", false)
	if *q.GlobalRemaining != 2 || *q.PersonalRemaining != 1 || q.ResetAt.Day() != 1 || q.ResetAt.Month() != time.January || m2.research.db.OwnerTotal != 3 {
		t.Fatal(q)
	}
}

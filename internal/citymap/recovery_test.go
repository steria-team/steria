package citymap

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestInterruptedResearchSurvivesReload(t *testing.T) {
	const id = "samui-osm-way-123"
	for _, photoOnly := range []bool{false, true} {
		dir := t.TempDir()
		initial := record{Status: "researching", Stage: "research", PhotoOnly: photoOnly, AlgorithmVersion: researchAlgorithmVersion}
		if photoOnly {
			initial.Info = map[string]Fact{"purpose": {Value: "Hotel", Source: Source{URL: "https://example.org/about"}}}
		}
		data, err := json.Marshal(journal{Version: 1, Day: time.Now().UTC().Format(time.DateOnly), Total: 1, Users: map[string]int{"visitor": 1}, Records: map[string]record{key("samui", id): initial}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "research.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
		var calls atomic.Int32
		for range 2 {
			catalog := loadFixture(t)
			if err := catalog.EnableFullResearch(dir, 1, 1, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
				calls.Add(1)
				return ResearchResult{}, errors.New("unexpected external call")
			}); err != nil {
				t.Fatal(err)
			}
			detail, status, err := catalog.Start(t.Context(), "samui", id, "visitor")
			if err != nil || status != 200 || calls.Load() != 0 || catalog.research.db.Total != 1 {
				t.Fatalf("status=%d calls=%d err=%v", status, calls.Load(), err)
			}
			if photoOnly {
				if detail.Status != "partial" || detail.Reason != "photo_search_interrupted" || detail.Info["purpose"].Value != "Hotel" {
					t.Fatal(detail)
				}
			} else if detail.Status != "failed" || detail.Reason != "interrupted" {
				t.Fatal(detail)
			}
			catalog.Close()
		}
	}
}

func TestResearchDoesNotSpendOnFailureToReserve(t *testing.T) {
	catalog := loadFixture(t)
	defer catalog.Close()
	dir := t.TempDir()
	var calls atomic.Int32
	if err := catalog.EnableFullResearch(dir, 1, 1, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		calls.Add(1)
		return ResearchResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	store := catalog.research
	if err := os.Mkdir(filepath.Join(dir, "cannot-replace"), 0700); err != nil {
		t.Fatal(err)
	}
	store.filename = filepath.Join(dir, "cannot-replace")
	const id = "samui-osm-way-123"
	_, status, err := catalog.Start(t.Context(), "samui", id, "visitor")
	if status != 500 || err == nil || calls.Load() != 0 || store.db.Total != 0 || store.db.Users["visitor"] != 0 || len(store.slots) != 0 {
		t.Fatalf("reservation leaked: %d %v %+v", status, err, store.db)
	}
	if detail, _ := catalog.Detail("samui", id); detail.Status != "metadata_only" {
		t.Fatal(detail)
	}
}

func TestResearchFailureAndNoMatchCooldown(t *testing.T) {
	const id = "samui-osm-way-123"
	for _, scenario := range []struct {
		name           string
		err            error
		status, reason string
		delay          time.Duration
	}{
		{"no match", nil, "not_found", "no_verified_facts", 30 * 24 * time.Hour},
		{"failed", errors.New("provider unavailable"), "failed", "research_failed", 10 * time.Minute},
		{"timeout", context.DeadlineExceeded, "failed", "research_timeout", 10 * time.Minute},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			catalog := loadFixture(t)
			defer catalog.Close()
			var calls atomic.Int32
			if err := catalog.EnableFullResearch(t.TempDir(), 2, 2, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
				calls.Add(1)
				return ResearchResult{}, scenario.err
			}); err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
			catalog.research.now = func() time.Time { return now }
			for attempt := int32(1); attempt <= 2; attempt++ {
				_, status, err := catalog.Start(t.Context(), "samui", id, "visitor")
				if err != nil || status != 202 {
					t.Fatalf("start: %v %v", status, err)
				}
				deadline := time.Now().Add(2 * time.Second)
				for {
					detail, _ := catalog.Detail("samui", id)
					if detail.Status == scenario.status && detail.Reason == scenario.reason {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal(detail)
					}
					time.Sleep(time.Millisecond)
				}
				_, status, err = catalog.Start(t.Context(), "samui", id, "visitor")
				if err != nil || status != 200 || calls.Load() != attempt {
					t.Fatalf("unexpected retry: %v %v %d", status, err, calls.Load())
				}
				now = now.Add(scenario.delay)
			}
		})
	}
}

func TestInvalidSnapshotDoesNotPublishPartialCity(t *testing.T) {
	for name, body := range map[string]string{
		"unreadable":           "not JSON",
		"wrong envelope":       `{"type":"FeatureCollection","features":{}}`,
		"duplicate collection": `{"type":"FeatureCollection","features":[],"features":[]}`,
		"trailing collection":  fixture + " {}",
		"invalid source":       strings.Replace(fixture, "https://www.openstreetmap.org/way/123", "unavailable", 1),
		"missing credit":       strings.Replace(fixture, `"source":"OpenStreetMap"`, `"source":""`, 1),
		"duplicate feature":    strings.Replace(fixture, "samui-osm-way-124", "samui-osm-way-123", 1),
		"invalid latitude":     strings.Replace(fixture, "[[[99.99,9.5]", "[[[99.99,91]", 1),
		"empty polygon":        strings.Replace(fixture, `"type":"Point","coordinates":[100.01,9.51]`, `"type":"Polygon","coordinates":[]`, 1),
		"empty multipolygon":   strings.Replace(fixture, `"type":"Point","coordinates":[100.01,9.51]`, `"type":"MultiPolygon","coordinates":[]`, 1),
		"short ring":           strings.Replace(fixture, `"type":"Point","coordinates":[100.01,9.51]`, `"type":"Polygon","coordinates":[[[100,9.5],[100,9.51]]]`, 1),
		"open ring":            strings.Replace(fixture, "99.99,9.52],[99.99,9.5]", "99.99,9.52],[99.98,9.5]", 1),
		"invalid feature":      strings.Replace(fixture, `"coordinates":[100.01,9.51]`, `"coordinates":"unknown"`, 1),
		"oversized label":      strings.Replace(fixture, "Test Building", strings.Repeat("x", 4097), 1),
		"unsupported geometry": strings.Replace(fixture, `"Polygon"`, `"LineString"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			catalog, err := Load(dir, nil, t.TempDir())
			defer catalog.Close()
			if err == nil || catalog.Cities()[1].Footprints || len(catalog.Features("samui", Bounds{99.98, 9.49, 100.02, 9.53}, 17).Features) != 0 {
				t.Fatalf("published incomplete snapshot: %v", err)
			}
		})
	}
}

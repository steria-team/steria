package citymap

import (
	"context"
	"github.com/steria-team/steria/internal/houses"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCanonicalGlobalRestartConflictAndNoSiteLeak(t *testing.T) {
	dir := t.TempDir()
	const data = `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Example Pavilion","address":"25 Shore Road","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}},{"type":"Feature","id":"samui-osm-way-2","geometry":{"type":"Point","coordinates":[100.01,9.5]},"properties":{"name":"B","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/2"}}]}`
	if e := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(data), 0600); e != nil {
		t.Fatal(e)
	}
	call := make(chan ResearchRequest, 2)
	source := func(v, url string, verified bool) Fact {
		return Fact{Value: v, Source: Source{URL: url}, CheckedAt: "2026-12-30T00:00:00Z"}.WithProvenance(verified)
	}
	fake := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		call <- req
		return ResearchResult{PhotoAttempted: true, Facts: map[string]Fact{"purpose": source("Museum", "https://example.org/a", true)}, Claims: map[string][]Fact{"purpose": {source("Museum", "https://example.org/a", true), source("Hotel", "https://example.org/b", false)}, "years": {source("1900", "https://example.org/a", true), source("1920", "https://example.org/b", true)}, "site_info": {source("Tenant", "https://example.org/tenant", true)}}}, nil
	}
	open := func() *Map {
		m, e := Load(dir, nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(filepath.Join(dir, "research"), 5, 2, fake); e != nil {
			t.Fatal(e)
		}
		return m
	}
	m := open()
	id := "samui-osm-way-1"
	// Generic source label stays in legacy h.Name but is not accepted identity.
	generic, _ := m.Detail("samui", "samui-osm-way-2")
	if generic.House.(houses.House).Name != "B" || generic.BuildingFacts["name"].Confidence != "unknown" {
		t.Fatal(generic)
	}
	if _, code, e := m.Start(context.Background(), "samui", id, "user-one"); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	<-call
	deadline := time.Now().Add(3 * time.Second)
	for {
		d, _ := m.Detail("samui", id)
		if d.BuildingFacts["purpose"].Value == "Museum" {
			if d.BuildingFacts["purpose"].Confidence != "verified" || !d.BuildingFacts["purpose"].Conflict || d.BuildingFacts["years"].Confidence != "conflict" || d.BuildingFacts["site_info"].Value != "" {
				t.Fatal(d)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	if _, code, _ := m.Start(context.Background(), "samui", id, "user-two"); code != 200 {
		t.Fatal(code)
	}
	m.Close()
	m = open()
	defer m.Close()
	d, _ := m.Detail("samui", id)
	if d.BuildingFacts["purpose"].Value != "Museum" || !d.BuildingFacts["purpose"].Conflict || d.BuildingFacts["years"].Confidence != "conflict" {
		t.Fatal(d)
	}
	if len(call) != 0 {
		t.Fatal("paid replay or per-user lookup")
	}
	// Even directly stored site-scoped fact records are never joined.
	m.research.mu.Lock()
	m.research.db.Records[siteKey("samui", id)] = record{Status: "known", Info: map[string]Fact{"purpose": source("Tenant only", "https://example.org/site", true)}}
	m.research.mu.Unlock()
	d, _ = m.Detail("samui", id)
	if d.BuildingFacts["purpose"].Value != "Museum" || len(d.BuildingFacts["purpose"].Sources) != 2 {
		t.Fatal(d)
	}
	t.Setenv("MAP_CANONICAL_FACTS_ENABLED", "false")
	legacy, _ := m.Detail("samui", id)
	if legacy.BuildingFacts != nil || legacy.House.(houses.House).Purpose.Now != "Museum" {
		t.Fatal(legacy)
	}
	t.Setenv("MAP_CANONICAL_FACTS_ENABLED", "true")
	if _, ok := m.Detail("msk", id); ok {
		t.Fatal("wrong city lookup")
	}
}

package pictures

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

// The real page reader must leave the owner a line for every found address:
// opened or not, why, and with which quote.
func TestUnifiedReaderTracesEveryCandidate(t *testing.T) {
	const good, denied = "https://museum.example.org/a", "https://museum.example.org/b"
	const quote = "Koh Samui, 23 Shore Road. Pavilion year built: 1972."
	dir := t.TempDir()
	geo := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Pavilion","address":"23 Shore Road","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}}]}`
	if e := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(geo), 0600); e != nil {
		t.Fatal(e)
	}
	m, e := citymap.Load(dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(m.Close)
	if e = m.EnableFullResearch(dir, 5, 5, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		return citymap.ResearchResult{}, errors.New("unused")
	}); e != nil {
		t.Fatal(e)
	}
	fake := &unifiedFixtureSearch{docs: []webSearchResult{{URL: "https://other.example.org/x", Title: "Other"}, {URL: denied}, {URL: good, Title: "Pavilion"}},
		facts: []proposedFact{{Field: "years", Value: "1972", URL: good, Excerpt: quote}, {Field: "style", Value: "Modernism", URL: good, Excerpt: "Not on the page."}}}
	r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"museum.example.org": true}, wait: func(context.Context) error { return nil }, read: func(_ context.Context, target string) (string, error) {
		if target == denied {
			return "", sourceReadFailure(errRetrievalPolicy, "robots_disallow")
		}
		return "<article>" + quote + "</article>", nil
	}}
	if e = m.EnableUnifiedResearch(dir, 5, 100, 600000, true, r.unifiedBuilding); e != nil {
		t.Fatal(e)
	}
	if _, code, e := m.UnifiedStart("samui", "samui-osm-way-1", "user", false, nil, nil); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	var run citymap.TraceRun
	for end := time.Now().Add(3 * time.Second); run.FinishedAt == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no trace")
		}
		if page, _ := m.TraceList("samui", "samui-osm-way-1", 0, 5); len(page.Runs) > 0 {
			run, _ = m.TraceDetail("samui", "samui-osm-way-1", page.Runs[0].RunID)
		}
	}
	rows := run.Retrieval[0].Results
	if len(rows) != 3 || rows[0].Reason != "source_not_approved" || rows[1].Reason != "robots_disallow" || rows[2].Decision != "selected" || rows[2].Title != "Pavilion" {
		t.Fatalf("%+v", rows)
	}
	if len(run.Facts) != 2 || run.Facts[0].Decision != "ai_found" || run.Facts[0].Excerpt != quote || run.Facts[1].Decision != "rejected" || run.Facts[1].Reason != "literal_excerpt_mismatch" {
		t.Fatalf("%+v", run.Facts)
	}
	if run.RawAIAnswer == "" || run.ExtractionModel == "" || run.Diagnostics == nil || run.Diagnostics.PageReads == 0 {
		t.Fatalf("%+v", run)
	}
}

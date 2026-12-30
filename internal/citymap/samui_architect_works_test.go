package citymap

import (
	"context"
	"sync/atomic"
	"testing"
)

func TestSamuiArchitectWorksUsesOnlySavedEligibleFacts(t *testing.T) {
	m := loadFixture(t)
	defer m.Close()
	var calls atomic.Int32
	if e := m.EnableResearch(t.TempDir(), 1, 1, func(context.Context, string, string, string) (map[string]Fact, error) {
		calls.Add(1)
		return nil, nil
	}); e != nil {
		t.Fatal(e)
	}
	id := "samui-osm-way-123"
	fact := Fact{Value: "Architect Example", Source: Source{URL: "https://example.org/architect"}}
	for _, verified := range []bool{false, true} {
		m.research.mu.Lock()
		m.research.db.Records[key("samui", id)] = record{Status: "partial", Info: map[string]Fact{"architect": fact.WithProvenance(verified)}}
		m.research.mu.Unlock()
		got, e := m.ArchitectWorks("samui", "Architect Example")
		if e != nil || (len(got.Works) == 1) != verified || calls.Load() != 0 {
			t.Fatal(verified, got, e, calls.Load())
		}
		if verified && (got.Works[0].FeatureID != id || !got.Works[0].ResearchInfo["architect"].IsVerified()) {
			t.Fatal(got)
		}
	}
	// A cached fact attached to an unnamed/ambiguous building cannot become
	// a source credit merely because the raw record has the same string.
	m.research.mu.Lock()
	m.research.db.Records[key("samui", "samui-osm-way-124")] = record{Status: "partial", Info: map[string]Fact{"architect": fact.WithProvenance(true)}}
	m.research.mu.Unlock()
	if got, e := m.ArchitectWorks("samui", "Architect Example"); e != nil || len(got.Works) != 1 || calls.Load() != 0 {
		t.Fatal(got, e, calls.Load())
	}
}

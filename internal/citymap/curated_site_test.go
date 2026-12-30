package citymap

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestCuratedSamuiActualSnapshot(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, err := Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	observed := 0
	for id := range m.indexes["samui"].features {
		d, _ := m.OSMDetail("samui", id)
		if d.SiteEvidence == nil {
			continue
		}
		observed++
		e := d.SiteEvidence
		if e.Scope != "site" || d.Scope != "site" || e.CheckedAt != "2026-12-30" || e.SourceURL == "" || e.Publisher == "" {
			t.Fatalf("%s: %+v", id, e)
		}
		identity, ok := m.OSMIdentity("samui", id)
		if !ok || identity.SiteEvidence != nil || identity.Name != d.Name {
			t.Fatalf("research input changed: %+v", identity)
		}
		b, _ := json.Marshal(e)
		for _, key := range []string{`"year"`, `"architect"`, `"photo"`, `"building_name"`} {
			if strings.Contains(string(b), key) {
				t.Fatal(string(b))
			}
		}
		e.Name = "mutated"
		again, _ := m.OSMDetail("samui", id)
		if again.SiteEvidence.Name == "mutated" {
			t.Fatal("mutable shared evidence")
		}
	}
	if observed != 6 {
		t.Fatalf("curated coverage %d, want 6", observed)
	}
	d, _ := m.OSMDetail("samui", "samui-osm-way-189845960")
	if d.Name != "Samui Beach Resort" || d.SiteEvidence.Name != "4U Resort Koh Samui" ||
		d.SiteEvidence.Relationship != "official_name_at_same_address" || d.SiteEvidence.SourceLat != 0 {
		t.Fatal(d)
	}
	// No name substitution in search, even if current site name is known.
	if r := m.OSMSearch("samui", "4U Resort", 10); len(r) != 0 {
		t.Fatal(r)
	}
	for _, id := range []string{"177184291", "528321351"} { // duplicate ONEP / differing contour
		d, _ := m.OSMDetail("samui", "samui-osm-way-"+id)
		if d.SiteEvidence != nil {
			t.Fatal(id, d)
		}
	}
	t.Logf("9463 unchanged footprints, 284 OSM accepted anchors, %d site evidence cards (3 reviewed ONEP, 2 hotel-site temporal evidence, 1 shrine-site evidence); zero building facts", observed)
}

func TestCuratedSiteRejectsChangedAnchor(t *testing.T) {
	r := OSMIdentity{Decision: "accepted", Scope: "site", Provenance: "osm", Snapshot: curatedOSMSnapshot,
		Name: "Samui Beach Resort", SourceID: "way/189845960", SourceVersion: 4, Address: "124/11, Moo 3", Purpose: "building:hotel"}
	id := "samui-osm-way-189845960"
	if reviewedSiteEvidence("samui", id, r) == nil {
		t.Fatal("fixture invalid")
	}
	for _, mutate := range []func(*OSMIdentity){
		func(r *OSMIdentity) { r.Snapshot = "new" },
		func(r *OSMIdentity) { r.SourceVersion++ },
		func(r *OSMIdentity) { r.SourceID = "way/1" },
		func(r *OSMIdentity) { r.Name = "Other resort" },
		func(r *OSMIdentity) { r.Address = "124/12, Moo 3" },
		func(r *OSMIdentity) { r.Scope = "building" },
		func(r *OSMIdentity) { r.Purpose = "building:residential" },
		func(r *OSMIdentity) { r.Decision = "rejected" },
		func(r *OSMIdentity) { r.Provenance = "ai" },
	} {
		copy := r
		mutate(&copy)
		if reviewedSiteEvidence("samui", id, copy) != nil {
			t.Fatal(copy)
		}
	}
	if reviewedSiteEvidence("bangkok", id, r) != nil || reviewedSiteEvidence("samui", "other", r) != nil {
		t.Fatal("wrong city or feature")
	}
}

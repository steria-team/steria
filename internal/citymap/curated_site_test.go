package citymap

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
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
	if observed != 8 {
		t.Fatalf("curated coverage %d, want 8", observed)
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
	t.Logf("9463 unchanged footprints, 284 OSM accepted anchors, %d site evidence cards (3 reviewed ONEP, 2 hotel-site temporal evidence, 1 shrine-site evidence, 2 operator-site evidence); zero building facts", observed)
}

func TestCuratedSiteRejectsChangedAnchor(t *testing.T) {
	r := OSMIdentity{Decision: "accepted", Scope: "site", Provenance: "osm", Snapshot: curatedOSMSnapshot,
		Name: "Samui Beach Resort", SourceID: "way/189845960", SourceVersion: 4, Address: "124/11, Moo 3", Purpose: "building:hotel"}
	id := "samui-osm-way-189845960"
	if reviewedSiteEvidence("samui", id, r, "") == nil {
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
		if reviewedSiteEvidence("samui", id, copy, "") != nil {
			t.Fatal(copy)
		}
	}
	if reviewedSiteEvidence("bangkok", id, r, "") != nil || reviewedSiteEvidence("samui", "other", r, "") != nil {
		t.Fatal("wrong city or feature")
	}
}

func TestReviewedOperatorSitesActualSnapshot(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, err := Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	if m.osm.footprintsSHA256 != reviewedOperatorFootprintsSHA256 {
		t.Fatal("incorrect digest", m.osm.footprintsSHA256)
	}
	var calls atomic.Int32
	if err = m.EnableFullResearch(t.TempDir(), 20, 10, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		calls.Add(1)
		return ResearchResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	m.EnableManagedRetrieval(true)
	for _, tc := range []struct {
		id, anchor, name, purpose, query, evidenceName, category, address, publisher string
		version                                                                      int
	}{
		{"samui-osm-way-528060872", "node/1561597753", "Crystal Bay Beach Resort", "tourism:hotel", "Crystal Bay", "Crystal Bay Beach Resort", "hotel", "", "Sembo", 4},
		{"samui-osm-way-532746570", "node/9789821918", "Phensiri เพ็ญศิริ อาหารไทยพื้นบ้าน เกาะสมุย", "amenity:restaurant", "Phensiri", "Phensiri (เพ็ญศิริ)", "restaurant", "80/30 Moo 3, Suan Uthit Road, Chaweng Beach, Bo Phut, Ko Samui 84320", "Tourism Authority of Thailand (TAT)", 1},
	} {
		t.Run(tc.id, func(t *testing.T) {
			d, ok := m.OSMDetail("samui", tc.id)
			if !ok || d.Name != tc.name || d.Address != "" || d.Purpose != tc.purpose || d.SourceID != tc.anchor || d.SourceVersion != tc.version || d.Scope != "site" || d.Decision != "accepted" {
				t.Fatal("source anchor", d)
			}
			e := d.SiteEvidence
			if e == nil || e.Scope != "site" || e.Relationship != "reviewed_operator_site" || e.Name != tc.evidenceName || e.Category != tc.category || e.Address != tc.address || e.CorroboratingPublisher != tc.publisher || e.CorroboratingPublisher == e.Publisher || e.CorroboratingSourceURL == e.SourceURL || !strings.HasPrefix(e.SourceURL, "https://") || !strings.HasPrefix(e.CorroboratingSourceURL, "https://") || e.CheckedAt != "2026-12-30" || e.MappedNameStatus != "" || e.SourceLat != 0 || e.SourceLon != 0 || e.DistanceM != 0 || (e.Address != "") != (e.AddressSourceURL != "") {
				t.Fatal("site evidence", e)
			}
			m.research.db.Records[siteKey("samui", tc.id)] = record{AnchorID: tc.anchor, AnchorVersion: tc.version, Status: "partial", Info: map[string]Fact{"name": {Value: tc.name, Source: Source{URL: "https://example.com/old"}}}}
			if err := m.research.save(); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(m.research.filename)
			if err != nil {
				t.Fatal(err)
			}
			state := func() []any {
				f, ok := m.Feature("samui", tc.id)
				if !ok {
					t.Fatal("missing footprint")
				}
				fb, _ := json.Marshal(f)
				i, ok := m.OSMIdentity("samui", tc.id)
				if !ok || i.SiteEvidence != nil {
					t.Fatal("leaked evidence", i)
				}
				a, aok := m.managedAnchor("samui", tc.id)
				detail, ok := m.Detail("samui", tc.id)
				if !ok {
					t.Fatal("detail missing")
				}
				enriched, ok := m.EnrichedDetail("samui", tc.id)
				if !ok {
					t.Fatal("enriched missing")
				}
				pr, reason := m.photoIdentity(detail)
				approx, approxOK := m.ApproximateCandidate(detail)
				matches := m.OSMSearch("samui", tc.query, 100)
				if len(matches) == 0 {
					t.Fatal("no old search results")
				}
				for j := range matches {
					matches[j].Identity.SiteEvidence = nil
				}
				return []any{fb, i, a, aok, detail, enriched, pr, reason, approx, approxOK, matches}
			}
			with := state()
			m.osm.footprintsSHA256 = "incorrect-digest"
			t.Cleanup(func() { m.osm.footprintsSHA256 = reviewedOperatorFootprintsSHA256 })
			off, _ := m.OSMDetail("samui", tc.id)
			if off.SiteEvidence != nil {
				t.Fatal("bad digest allowed")
			}
			if !reflect.DeepEqual(with, state()) {
				t.Fatal("display observation changed other projections")
			}
			for _, hit := range m.OSMSearch("samui", tc.query, 100) {
				if hit.FeatureID == tc.id && hit.Identity.SiteEvidence != nil {
					t.Fatal("digest mismatch leaked into search")
				}
			}
			m.osm.footprintsSHA256 = reviewedOperatorFootprintsSHA256
			f, _ := m.Feature("samui", tc.id)
			originalType := f.Geometry.Type
			f.Geometry.Type = "Point"
			badGeometry, _ := m.OSMDetail("samui", tc.id)
			f.Geometry.Type = originalType
			if badGeometry.SiteEvidence != nil {
				t.Fatal("changed loaded polygon accepted")
			}
			for _, q := range []string{tc.address, tc.publisher} {
				for _, hit := range m.OSMSearch("samui", q, 100) {
					if hit.FeatureID == tc.id {
						t.Fatal("new search alias", q)
					}
				}
			}
			after, err := os.ReadFile(m.research.filename)
			if err != nil || !reflect.DeepEqual(before, after) || calls.Load() != 0 {
				t.Fatal("read modified journal/called provider", err)
			}
		})
	}
}
func TestReviewedOperatorSiteRejectsChangedAnchor(t *testing.T) {
	for _, entry := range curatedSamuiSites {
		if entry.evidence.Relationship != "reviewed_operator_site" {
			continue
		}
		r := OSMIdentity{Decision: "accepted", Scope: "site", Provenance: "osm", Snapshot: curatedOSMSnapshot, Name: entry.osmName, SourceID: entry.osmID, SourceVersion: entry.osmVersion, Address: entry.osmAddress, Purpose: entry.osmPurpose}
		if reviewedSiteEvidence("samui", entry.featureID, r, reviewedOperatorFootprintsSHA256) == nil {
			t.Fatal("missing evidence")
		}
		for _, hash := range []string{"", "wrong", strings.Repeat("a", 64)} {
			if reviewedSiteEvidence("samui", entry.featureID, r, hash) != nil {
				t.Fatal("changed digest accepted")
			}
		}
		for _, mutate := range []func(*OSMIdentity){
			func(r *OSMIdentity) { r.Snapshot = "new" }, func(r *OSMIdentity) { r.SourceVersion++ }, func(r *OSMIdentity) { r.SourceID = "node/1" }, func(r *OSMIdentity) { r.Name = "other site" }, func(r *OSMIdentity) { r.Address = "other address" }, func(r *OSMIdentity) { r.Scope = "building" }, func(r *OSMIdentity) { r.Purpose = "tourism:attraction" }, func(r *OSMIdentity) { r.Decision = "rejected" }, func(r *OSMIdentity) { r.Provenance = "ai" },
		} {
			copy := r
			mutate(&copy)
			if reviewedSiteEvidence("samui", entry.featureID, copy, reviewedOperatorFootprintsSHA256) != nil {
				t.Fatal(copy)
			}
		}
		if reviewedSiteEvidence("bangkok", entry.featureID, r, reviewedOperatorFootprintsSHA256) != nil || reviewedSiteEvidence("samui", "other", r, reviewedOperatorFootprintsSHA256) != nil {
			t.Fatal("wrong city/contour")
		}
	}
}

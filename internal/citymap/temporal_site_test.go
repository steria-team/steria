package citymap

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestReviewedTemporalAndGenericSiteEvidence(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, err := Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	if err = m.EnableFullResearch(t.TempDir(), 2, 1, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		requests.Add(1)
		return ResearchResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	m.EnableManagedRetrieval(true)
	for _, tc := range []struct{ feature, raw, current, status, relationship, history string }{
		{"samui-osm-way-291067428", "Nora Chaweng", "Best Western Chaweng Samui", "former_site_name", "operator_confirmed_former_site_name", "Nora Chaweng Hotel"},
		{"samui-osm-way-189845960", "Samui Beach Resort", "4U Resort Koh Samui", "historical_site_label", "official_name_at_same_address", "Samui Beach Resort"},
		{"samui-osm-way-201742910", "Chinese Temple", "ศาลเจ้าจาวเอ่งแซะแม่น้ำ", "generic_site_descriptor", "reviewed_public_shrine_site", ""},
	} {
		t.Run(tc.feature, func(t *testing.T) {
			raw, ok := m.OSMDetail("samui", tc.feature)
			if !ok || raw.Scope != "site" || raw.Name != tc.raw || raw.SiteEvidence == nil {
				t.Fatal(raw)
			}
			e := raw.SiteEvidence
			if e.Name != tc.current || e.Relationship != tc.relationship || e.MappedNameStatus != tc.status || e.HistoricalName != tc.history {
				t.Fatal(e)
			}
			if tc.history != "" && e.HistoricalNameSourceURL == "" {
				t.Fatal("missing historic source")
			}
			if tc.status == "former_site_name" && (e.AddressSourceURL == "" || e.SourceLat != 0 || e.SourceLon != 0) {
				t.Fatal("viewport cannot become a pin", e)
			}
			if tc.status == "generic_site_descriptor" && (e.LocationEvidenceKind != "published_plus_code_pointer" || e.LocationEvidenceURL == "" || e.SourceLat != 0 || e.SourceLon != 0) {
				t.Fatal(e)
			}
			anchor, ok := m.OSMIdentity("samui", tc.feature)
			if !ok || anchor.SiteEvidence != nil || anchor.Name != tc.raw {
				t.Fatal(anchor)
			}
			for _, name := range []string{tc.current, tc.history} {
				if name == "" || name == tc.raw {
					continue
				}
				for _, hit := range m.OSMSearch("samui", name, 10) {
					if hit.FeatureID == tc.feature {
						t.Fatal("curated display name became an alias", hit)
					}
				}
			}
			exists := false
			for _, hit := range m.OSMSearch("samui", tc.raw, 10) {
				if hit.FeatureID == tc.feature {
					exists = true
					if hit.Identity.Name != tc.raw || hit.Identity.SiteEvidence == nil || hit.Identity.SiteEvidence.MappedNameStatus != tc.status {
						t.Fatal(hit)
					}
				}
			}
			if !exists {
				t.Fatal("lost raw source-label search")
			}
			d, ok := m.Detail("samui", tc.feature)
			if !ok || d.ResearchBlockReason != "site_identity_label_unresolved" || d.ManagedSiteAvailable || d.ManagedRefreshAvailable || d.ResearchRefreshAvailable == nil || *d.ResearchRefreshAvailable || d.Reason == "site_identity_label_unresolved" {
				t.Fatal(d)
			}
			enriched, ok := m.EnrichedDetail("samui", tc.feature)
			if !ok || enriched.ResearchBlockReason != d.ResearchBlockReason || enriched.ManagedSiteAvailable || enriched.ManagedRefreshAvailable || enriched.ResearchRefreshAvailable == nil || *enriched.ResearchRefreshAvailable {
				t.Fatal(enriched)
			}
			if fact, ok := d.BuildingFacts["name"]; ok && fact.Value != "" {
				t.Fatal("promoted site label to building", fact)
			}
			for _, algo := range []string{"classic", "managed"} {
				result, status, e := m.StartAlgorithm(context.Background(), "samui", tc.feature, "owner", true, algo)
				if e != nil || status != 200 || result.Reason != "site_identity_label_unresolved" || requests.Load() != 0 {
					t.Fatal(algo, status, e, result.Reason)
				}
			}
			m.research.mu.Lock()
			paid := m.research.db.OwnerTotal
			reserved := len(m.research.db.PilotReservations)
			records := len(m.research.db.Records)
			m.research.mu.Unlock()
			if paid != 0 || reserved != 0 || records != 0 {
				t.Fatal(paid, reserved, records)
			}
			// Evidence is pinned to the exact source state.
			raw.SourceVersion++
			if reviewedSiteEvidence("samui", tc.feature, raw, "") != nil {
				t.Fatal("stale reviewed anchor")
			}
		})
	}
	// A previously accepted site job remains readable after the narrow
	// guard is deployed, even though the generic label cannot start anew.
	id := "samui-osm-way-201742910"
	m.research.mu.Lock()
	m.research.db.Records[siteKey("samui", id)] = record{Status: "researching", Stage: "sources", AnchorID: "node/1896107238", AnchorVersion: 3}
	m.research.mu.Unlock()
	previous, ok := m.EnrichedDetail("samui", id)
	if !ok || previous.SiteStatus != "researching" || previous.Status != "researching" || previous.ManagedSiteAvailable || previous.ResearchBlockReason != "site_identity_label_unresolved" {
		t.Fatal(previous)
	}
	// Include a prior saved site fact and verify ordinary read leaves it
	// visible with the capability flag without journal mutation.
	m.research.mu.Lock()
	rec := m.research.db.Records[siteKey("samui", id)]
	rec.Info = map[string]Fact{"purpose": (Fact{Value: "religious_site", Source: Source{URL: "https://example.org/source"}}).WithProvenance(true)}
	m.research.db.Records[siteKey("samui", id)] = rec
	m.research.mu.Unlock()
	plain, ok := m.Detail("samui", id)
	if !ok || plain.ResearchBlockReason != "site_identity_label_unresolved" || plain.SiteInfo["purpose"].Value != "religious_site" || plain.SiteStatus != "researching" {
		t.Fatal(plain)
	}
	got, status, err := m.StartAlgorithm(context.Background(), "samui", id, "owner", true, "managed")
	if err != nil || status != 202 || got.SiteStatus != "researching" || requests.Load() != 0 {
		t.Fatal(got, status, err)
	}
}

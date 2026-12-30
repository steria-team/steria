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

	"github.com/steria-team/steria/internal/houses"
)

func TestSamuiReviewedPagodaActual(t *testing.T) {
	t.Setenv("MAP_CANONICAL_FACTS_ENABLED", "true")
	for _, spool := range []bool{false, true} {
		name := "memory"
		if spool {
			name = "spool"
		}
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("..", "..", "map-data")
			cache := ""
			if spool {
				cache = t.TempDir()
			}
			m, err := Load(dir, nil, cache)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err = m.EnableOSMEnrichment(dir); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			if err = m.EnableFullResearch(t.TempDir(), 20, 10, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
				calls.Add(1)
				return ResearchResult{}, nil
			}); err != nil {
				t.Fatal(err)
			}
			m.EnableManagedRetrieval(true)
			journalBefore, err := os.ReadFile(m.research.filename)
			if err != nil {
				t.Fatal(err)
			}
			d, ok := m.Detail("samui", samuiReviewedPagodaID)
			if !ok {
				t.Fatal("missing exact contour")
			}
			h := d.House.(houses.House)
			p, style := d.BuildingFacts["purpose"], d.BuildingFacts["style"]
			if p.Value != "Буддийская пагода-реликварий" || p.Confidence != "verified" || p.Conflict || len(p.Sources) != 2 ||
				style.Value != "Архитектура Шривиджая" || style.Confidence != "source_reported" || style.Conflict || len(style.Sources) != 1 ||
				d.BuildingFacts["years"].Confidence != "unknown" || d.BuildingFacts["architect"].Confidence != "unknown" ||
				h.Photo != nil || h.Years != nil || h.Architect != nil || h.Style != nil || h.Purpose != nil || len(d.SiteInfo) != 0 || d.SiteSourceID != "" {
				t.Fatalf("unexpected exact physical fact projection %+v / %+v", d.BuildingFacts, h)
			}
			for _, f := range append(append([]Fact{}, p.Sources...), style.Sources...) {
				if f.Source.Match != "mapped physical building" || f.Evidence != "reviewed_public_facts" || !strings.HasPrefix(f.Source.SourceID, samuiReviewedVersion+"/") || f.CheckedAt != "2026-12-30" || f.Source.License != "" || f.Source.LicenseURL != "" {
					t.Fatal(f)
				}
			}
			if p.Sources[0].Source.URL == p.Sources[1].Source.URL || !p.Sources[0].IsVerified() || !p.Sources[1].IsVerified() || style.Sources[0].IsVerified() {
				t.Fatal("incorrect independent sources/confidence")
			}
			if !reflect.DeepEqual(d.BuildingFacts, h.BuildingFacts) {
				t.Fatal("house/detail canonical mismatch")
			}
			if a, accepted := m.OSMIdentity("samui", d.ID); accepted || a != nil {
				t.Fatal("review created OSM alias or anchor")
			}
			approx, ok := m.ApproximateCandidate(d)
			if !ok || !approx.ApproximateIdentity {
				t.Fatalf("existing approximate identity gate blocked exact building: %+v", approx)
			}
			if d2, ok := m.EnrichedDetail("samui", d.ID); !ok || !reflect.DeepEqual(d.BuildingFacts, d2.BuildingFacts) {
				t.Fatal("enrichment changed canonical fields", d2)
			}
			for _, id := range []string{"samui-osm-way-169779893", "samui-osm-way-252409960", "samui-osm-way-179791389"} {
				other, ok := m.Detail("samui", id)
				if !ok || other.BuildingFacts["purpose"].Confidence != "unknown" || other.BuildingFacts["style"].Confidence != "unknown" {
					t.Fatal("neighbor inherited facts", id, other)
				}
			}
			idx := m.indexes["samui"]
			f := idx.features[d.ID]
			if samuiReviewedGeometryHash(idx, f) != samuiReviewedPagodaGeometrySHA256 || idx.reviewedSamuiSource.Version != 5 {
				t.Fatal("actual raw geometry/version mismatch")
			}
			strip := func(d Detail) Detail {
				d.BuildingFacts = nil
				h := d.House.(houses.House)
				h.BuildingFacts = nil
				d.House = h
				return d
			}
			searchWith := m.OSMSearch("samui", samuiReviewedPagodaName, 100)
			featureWith, _ := json.Marshal(f)
			if strings.Contains(string(featureWith), `"source_version"`) || strings.Contains(string(featureWith), `"source_id"`) {
				t.Fatal("raw version leaked into old public schema", string(featureWith))
			}
			m.osm.footprintsSHA256 = "wrong"
			off, _ := m.Detail("samui", d.ID)
			if off.BuildingFacts["purpose"].Confidence != "unknown" || off.BuildingFacts["style"].Confidence != "unknown" || !reflect.DeepEqual(strip(d), strip(off)) {
				t.Fatal("digest mismatch or unrelated fields changed", off)
			}
			if !reflect.DeepEqual(searchWith, m.OSMSearch("samui", samuiReviewedPagodaName, 100)) {
				t.Fatal("new search identity")
			}
			featureOff, _ := json.Marshal(f)
			if !reflect.DeepEqual(featureWith, featureOff) {
				t.Fatal("map feature changed")
			}
			m.osm.footprintsSHA256 = reviewedOperatorFootprintsSHA256
			for _, mutation := range []func() func(){
				func() func() {
					old := idx.reviewedSamuiSource.Version
					idx.reviewedSamuiSource.Version = 6
					return func() { idx.reviewedSamuiSource.Version = old }
				},
				func() func() {
					old := idx.reviewedSamuiSource.ID
					idx.reviewedSamuiSource.ID = "way/1"
					return func() { idx.reviewedSamuiSource.ID = old }
				},
				func() func() {
					old := f.Properties.SourceURL
					f.Properties.SourceURL = "https://www.openstreetmap.org/way/1"
					return func() { f.Properties.SourceURL = old }
				},
				func() func() {
					old := f.Properties.Name
					f.Properties.Name = "other pagoda"
					return func() { f.Properties.Name = old }
				},
				func() func() {
					old := f.Geometry.Type
					f.Geometry.Type = "Point"
					return func() { f.Geometry.Type = old }
				},
				func() func() { old := m.osm.snapshot; m.osm.snapshot = "new"; return func() { m.osm.snapshot = old } },
			} {
				restore := mutation()
				if m.reviewedSamuiClaims(d) != nil {
					restore()
					t.Fatal("accepted changed exact binding")
				}
				restore()
			}
			if !spool {
				old := f.Geometry.Coordinates
				f.Geometry.Coordinates = json.RawMessage("[[[99.9689406,9.4117457],[99.9689463,9.4116652],[99.9690307,9.4116709],[99.9690251,9.4117524],[99.9689406,9.4117457]]]")
				if m.reviewedSamuiClaims(d) != nil {
					t.Fatal("changed polygon accepted")
				}
				f.Geometry.Coordinates = old
			}
			bad := d
			bad.ID = "samui-osm-way-169779893"
			if m.reviewedSamuiClaims(bad) != nil {
				t.Fatal("wrong id")
			}
			bad = d
			bad.SiteSourceID = "node/1"
			if m.reviewedSamuiClaims(bad) != nil {
				t.Fatal("site claim mixed into building")
			}
			oldAnchor, had := m.osm.results[d.ID]
			m.osm.results[d.ID] = OSMIdentity{Decision: "accepted", Scope: "site", Name: d.Name}
			if m.reviewedSamuiClaims(d) != nil {
				t.Fatal("accepted competing site anchor")
			}
			if had {
				m.osm.results[d.ID] = oldAnchor
			} else {
				delete(m.osm.results, d.ID)
			}
			journalAfter, err := os.ReadFile(m.research.filename)
			if err != nil || !reflect.DeepEqual(journalBefore, journalAfter) || calls.Load() != 0 {
				t.Fatal("read generated or changed journal", err)
			}
			// A prior, weaker different building claim survives as a conflict.
			m.research.db.Records[key("samui", d.ID)] = record{Status: "partial", Info: map[string]Fact{"purpose": {Value: "Склад", Source: Source{URL: "https://example.com/old"}, Confidence: "ai_found"}}}
			prior, _ := m.Detail("samui", d.ID)
			pf := prior.BuildingFacts["purpose"]
			if pf.Value != "Буддийская пагода-реликварий" || pf.Confidence != "verified" || !pf.Conflict || len(pf.Sources) != 3 || prior.Info["purpose"].Value != "Склад" {
				t.Fatal("older source not retained as conflict", pf, prior.Info)
			}
		})
	}
}

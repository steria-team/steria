package citymap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/steria-team/steria/internal/houses"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func osmFixture(t *testing.T) (*Map, string) {
	t.Helper()
	dir := t.TempDir()
	var features []Feature
	var pois []osmPOI
	types := map[string]string{}
	add := func(n int, x float64, name, typ string) {
		id := fmt.Sprintf("samui-osm-way-%d", n)
		geom, _ := json.Marshal([][][]float64{{{x, 9.5}, {x + 0.0005, 9.5}, {x + 0.0005, 9.5005}, {x, 9.5005}, {x, 9.5}}})
		features = append(features, Feature{Type: "Feature", ID: id, Geometry: Geometry{Type: "Polygon", Coordinates: geom}, Properties: Properties{Name: name, Source: "OpenStreetMap", SourceURL: fmt.Sprintf("https://www.openstreetmap.org/way/%d", n)}})
		types[id] = typ
	}
	point := func(n int, x, y float64, name, kind string) {
		pois = append(pois, osmPOI{SourceID: fmt.Sprintf("node/%d", n), SourceVersion: 1, Lat: y, Lon: x, Name: name, Kind: kind, Aliases: []string{"ชื่อจริง"}})
	}
	add(1, 100.001, "", "yes")
	point(1, 100.0012, 9.5002, "Island Coffee", "amenity:cafe")
	add(2, 100.002, "", "yes")
	point(2, 100.0022, 9.5002, "A", "amenity:cafe")
	point(3, 100.0023, 9.5002, "B", "amenity:restaurant")
	add(3, 100.003, "", "yes")
	point(4, 100.0036, 9.5002, "Near only", "tourism:hotel")
	add(4, 100.004, "Different Name", "yes")
	point(5, 100.0042, 9.5002, "Wrong", "amenity:cafe")
	add(5, 100.005, "", "residential")
	point(6, 100.0052, 9.5002, "Private", "tourism:hotel")
	add(6, 100.006, "Ocean Hotel", "hotel")
	point(7, 100.0062, 9.5002, "Ocean Hotel", "tourism:hotel")
	add(7, 100.007, "", "warehouse")
	point(8, 100.0072, 9.5002, "Cafe", "amenity:cafe")
	add(8, 100.008, "", "yes")
	add(9, 100.0081, "", "yes")
	point(9, 100.0082, 9.5002, "Overlap", "amenity:cafe")
	add(10, 100.010, "", "yes")
	point(10, 100.010, 9.5002, "Edge", "amenity:cafe")
	add(11, 100.011, "Explicit", "supermarket")
	raw, _ := json.Marshal(FeatureCollection{Type: "FeatureCollection", Features: features})
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	sc := osmSidecar{Version: 1, City: "samui", MaskID: "osm:relation:16507025", Snapshot: "2026-12-29T21:22:51Z", License: "ODbL-1.0", BuildingCount: len(features), BuildingsSHA256: hex.EncodeToString(sum[:]), BuildingTypes: types, POIs: pois, BuildingMetadata: map[string]osmBuildingMeta{"samui-osm-way-11": {Name: "Explicit", SourceID: "way/11", SourceVersion: 1, Aliases: []string{"ชื่อ"}}}}
	b, _ := json.Marshal(sc)
	if err := os.WriteFile(filepath.Join(dir, "samui-osm-enrichment.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m, dir
}

func TestOSMEnrichmentClassificationAndIsolation(t *testing.T) {
	m, dir := osmFixture(t)
	if m.OSMEnabled() {
		t.Fatal("must be disabled by default")
	}
	if err := m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		n                       int
		decision, reason, scope string
	}{
		{1, "accepted", "unique_public_poi_inside", "site"},
		{2, "rejected", "ambiguous_poi", "site"},
		{3, "rejected", "no_unique_public_poi", "site"},
		{4, "rejected", "name_conflict", "site"},
		{5, "rejected", "private_or_residential", "site"},
		{6, "accepted", "unique_public_poi_inside", "site"},
		{7, "rejected", "incompatible_building_type", "site"},
		{8, "rejected", "ambiguous_footprint", "site"},
		{9, "rejected", "ambiguous_footprint", "site"},
		{10, "rejected", "ambiguous_footprint", "site"},
		{11, "accepted", "explicit_named_public_footprint", "building"},
	}
	for _, tc := range tests {
		id := fmt.Sprintf("samui-osm-way-%d", tc.n)
		d, ok := m.OSMDetail("samui", id)
		if !ok || d.Decision != tc.decision || d.Reason != tc.reason || d.Scope != tc.scope {
			t.Errorf("%d: %+v", tc.n, d)
		}
		anchor, accepted := m.OSMIdentity("samui", id)
		if accepted != (tc.decision == "accepted") {
			t.Errorf("wrong anchor %d", tc.n)
		}
		if !accepted && (anchor != nil || d.Name != "" || d.Address != "" || d.SourceID != "") {
			t.Errorf("rejected identity leaked %+v", d)
		}
		if accepted && (d.SourceURL == "" || d.Provenance != "osm" || d.Snapshot == "") {
			t.Errorf("missing source %+v", d)
		}
	}
	d, _ := m.Detail("samui", "samui-osm-way-1")
	if d.Name != "" || d.Address != "" || d.Reason != "unidentified_building" {
		t.Fatalf("classic changed: %+v", d)
	}
	if _, ok := m.OSMDetail("spb", "samui-osm-way-1"); ok {
		t.Fatal("cross city")
	}
	if _, ok := m.OSMDetail("samui", "missing"); ok {
		t.Fatal("missing")
	}
	// Modify the footprint snapshot: old sidecar must fail closed.
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.EnableOSMEnrichment(dir); err == nil || m.OSMEnabled() {
		t.Fatal("stale sidecar accepted")
	}
}

func TestOSMActualSnapshot(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, err := Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	byCategory := map[string]int{}
	acceptedUnnamed := 0
	for id, r := range m.osm.results {
		count[r.Reason]++
		if r.Decision == "accepted" {
			byCategory[r.Purpose]++
		}
		if r.Decision == "accepted" && m.indexes["samui"].features[id].Properties.Name == "" {
			acceptedUnnamed++
		}
	}
	t.Logf("actual %d buildings, results %d, accepted formerly unnamed %d, reasons %v, accepted categories %v", len(m.indexes["samui"].features), len(m.osm.results), acceptedUnnamed, count, byCategory)
	if len(m.indexes["samui"].features) != 9463 || acceptedUnnamed != 262 || count["unique_public_poi_inside"] != 267 || count["anonymous_building_label"] != 3 || count["ambiguous_poi"] != 103 || count["name_conflict"] != 4 || count["private_or_residential"] != 4 || count["explicit_named_public_footprint"] != 17 {
		t.Fatal(count)
	}
}

func TestManagedSiteSeparateFromBuildingCache(t *testing.T) {
	m, dir := osmFixture(t)
	if e := m.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	id := "samui-osm-way-1"
	store := t.TempDir()
	var calls atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{})
	fn := func(_ context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls.Add(1)
		if !req.Managed || req.Scope != "site" || req.Name != "Island Coffee" || req.AnchorID != "node/1" || req.RetrievalIdentity == nil || !req.SkipPhoto || req.Accuracy != "strict" {
			t.Errorf("wrong site scope %+v", req)
		}
		stage("searching_web")
		close(started)
		<-gate
		return ResearchResult{Facts: map[string]Fact{"name": {Value: "Island Coffee", Source: Source{URL: "https://example.org"}}, "purpose": {Value: "Cafe", Source: Source{URL: "https://example.org"}}, "years": {Value: "1999", Source: Source{URL: "https://example.org"}}, "architect": {Value: "Fake", Source: Source{URL: "https://example.org"}}}, PhotoAttempted: true, Photo: &LicensedPhoto{Source: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a1/F.jpg/960px-F.jpg", Page: "https://commons.wikimedia.org/wiki/File:F.jpg", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", CheckedAt: "2026-12-30T10:00:00Z", Author: "Public Photographer", Lat: req.Lat, Lon: req.Lon}}, nil
	}
	if e := m.EnableFullResearch(store, 2, 1, fn); e != nil {
		t.Fatal(e)
	}
	m.EnableManagedRetrieval(true)
	d, _ := m.Detail("samui", id)
	if !d.ManagedSiteAvailable || d.SiteSourceID != "node/1" || d.Name != "" || d.Reason != "unidentified_building" || d.SiteStatus != "metadata_only" {
		t.Fatal(d)
	}
	if _, c, _ := m.Start(context.Background(), "samui", id, "visitor"); c != 200 || calls.Load() != 0 {
		t.Fatal(c, calls.Load())
	}
	if _, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "visitor", false, "managed", "strict"); c != 403 {
		t.Fatal(c)
	}
	if _, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "strict"); c != 202 {
		t.Fatal(c)
	}
	<-started
	if d, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "expanded"); c != 202 || d.ResearchScope != "site" || d.SiteStatus != "researching" || d.ResearchAccuracy != "strict" {
		t.Fatal(d, c)
	}
	close(gate)
	deadline := time.Now().Add(time.Second)
	for {
		d, _ = m.EnrichedDetail("samui", id)
		if d.SiteStatus == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	h, ok := d.House.(houses.House)
	if !ok || h.Name != "" || h.Photo != nil || len(d.Info) != 0 || len(d.SiteInfo) != 2 || d.SiteInfo["purpose"].Value != "Cafe" || d.ResearchScope != "site" || d.PhotoStatus != "not_tried" || d.ManagedSiteAvailable {
		t.Fatal(d, h)
	}
	if classic, _ := m.Detail("samui", id); classic.Status != "metadata_only" || classic.Reason != "unidentified_building" || len(classic.SiteInfo) != 2 {
		t.Fatal(classic)
	}
	if feed, total, _ := m.HouseFeed("samui", 0, 20); total != 0 || len(feed) != 0 {
		t.Fatal(feed, total)
	}
	page, _ := m.TraceList("samui", id, 0, 10)
	run, _ := m.TraceDetail("samui", id, page.Runs[0].RunID)
	if run.ResearchScope != "site" || len(run.SavedSiteFacts) != 2 || len(run.SavedFacts) != 0 {
		t.Fatal(run)
	}
	if _, c, _ := m.Start(context.Background(), "samui", id, "visitor"); c != 200 || calls.Load() != 1 {
		t.Fatal(c, calls.Load())
	}
	// Simulate a crash after the site journal commit but before trace completion.
	// Recovery must use the site key and exact run, not the building record.
	active := run
	active.Status = "researching"
	active.Stage = "saving"
	active.FinishedAt = nil
	active.DurationMS = nil
	active.SavedSiteFacts = nil
	raw, _ := json.Marshal(active)
	if e := os.WriteFile(filepath.Join(store, "research-traces", run.RunID+".json"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	restarted, e := Load(dir, nil, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer restarted.Close()
	if e = restarted.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	if e = restarted.EnableFullResearch(store, 2, 1, fn); e != nil {
		t.Fatal(e)
	}
	restarted.EnableManagedRetrieval(true)
	recovered, _ := restarted.TraceDetail("samui", id, run.RunID)
	if recovered.Status != "partial" || len(recovered.SavedSiteFacts) != 2 || len(recovered.SavedFacts) != 0 {
		t.Fatal(recovered)
	}
	if d, c, _ := restarted.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "expanded"); c != 200 || len(d.SiteInfo) != 2 || calls.Load() != 1 {
		t.Fatal(d, c, calls.Load())
	}
	q := restarted.Quota("visitor", false)
	if *q.GlobalRemaining != 2 || *q.PersonalRemaining != 1 {
		t.Fatal(q)
	}
	results := restarted.OSMSearch("samui", "island coffee", 20)
	if len(results) != 1 || results[0].FeatureID != id || results[0].Identity.Scope != "site" {
		t.Fatal(results)
	}
	if results := restarted.OSMSearch("samui", "private", 20); len(results) != 0 {
		t.Fatal(results)
	}
}

func TestManagedSitePreservesExistingNamedBuilding(t *testing.T) {
	m, dir := osmFixture(t)
	if e := m.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	id := "samui-osm-way-6"
	var calls atomic.Int32
	fn := func(_ context.Context, req ResearchRequest, _ func(string)) (ResearchResult, error) {
		calls.Add(1)
		if req.Scope != "site" || req.Name != "Ocean Hotel" || !req.SkipPhoto {
			t.Error(req)
		}
		return ResearchResult{Facts: map[string]Fact{"purpose": {Value: "Hotel", Source: Source{URL: "https://hotel.example"}}}}, nil
	}
	if e := m.EnableFullResearch(t.TempDir(), 2, 1, fn); e != nil {
		t.Fatal(e)
	}
	m.EnableManagedRetrieval(true)
	r := m.research
	r.db.Records[key("samui", id)] = record{Status: "partial", Stage: "done", Info: map[string]Fact{"years": {Value: "1990", Source: Source{URL: "https://example.org"}}}, AlgorithmVersion: researchAlgorithmVersion, At: time.Now().Add(-time.Hour), PhotoCheckedAt: time.Now()}
	if e := r.save(); e != nil {
		t.Fatal(e)
	}
	if _, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "balanced"); c != 202 {
		t.Fatal(c)
	}
	deadline := time.Now().Add(time.Second)
	for {
		d, _ := m.EnrichedDetail("samui", id)
		if d.SiteStatus == "partial" {
			if d.ResearchScope != "site" || d.BuildingStatus != "partial" || d.Info["years"].Value != "1990" || d.SiteInfo["purpose"].Value != "Hotel" {
				t.Fatal(d)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	if d, c, _ := m.Start(context.Background(), "samui", id, "visitor"); c != 200 || d.Info["years"].Value != "1990" || calls.Load() != 1 {
		t.Fatal(d, c)
	}
	feed, total, _ := m.HouseFeed("samui", 0, 20)
	if total != 1 || len(feed) != 1 || feed[0].Name != "Ocean Hotel" {
		t.Fatal(feed, total)
	}
}
func TestManagedRejectsGenericOSMLabels(t *testing.T) {
	m, dir := osmFixture(t)
	if e := m.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	id := "samui-osm-way-1"
	for _, label := range []string{"A", "B", "AB", "Hotel", "Resort", "Coffee", "Building"} {
		x := m.osm.results[id]
		x.Name = label
		x.Address = ""
		m.osm.results[id] = x
		if _, ok := m.OSMIdentity("samui", id); ok == anonymousOSMName(label) {
			t.Fatal("anonymous labels must not be published as accepted names; ordinary source categories unchanged", label)
		}
		if _, ok := m.managedAnchor("samui", id); ok {
			t.Fatal("unsafe generic label", label)
		}
	}
	x := m.osm.results[id]
	x.Name = "A"
	x.Address = "124/119 Lamai Beach"
	x.Locality = "Maret"
	m.osm.results[id] = x
	if _, ok := m.managedAnchor("samui", id); ok {
		t.Fatal("address of anonymous POI is not a verified public site identity")
	}
	x.Name = "Hotel"
	m.osm.results[id] = x
	if _, ok := m.managedAnchor("samui", id); !ok {
		t.Fatal("distinctive address not accepted for a generic public category")
	}

	x.Name = "วัด"
	x.Address = ""
	x.Locality = ""
	m.osm.results[id] = x
	if _, ok := m.managedAnchor("samui", id); !ok {
		t.Fatal("real Thai multi-character name rejected")
	}
}

func TestManagedPilotDurableDistinctReservations(t *testing.T) {
	m, dir := osmFixture(t)
	if e := m.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	store := t.TempDir()
	var paid, classic atomic.Int32
	fn := func(_ context.Context, req ResearchRequest, _ func(string)) (ResearchResult, error) {
		if req.Managed {
			paid.Add(1)
			return ResearchResult{}, context.DeadlineExceeded
		}
		classic.Add(1)
		return ResearchResult{Facts: map[string]Fact{"purpose": {Value: "Hotel", Source: Source{URL: "https://example.org"}}}}, nil
	}
	if e := m.EnableFullResearch(store, 20, 3, fn); e != nil {
		t.Fatal(e)
	}
	m.ConfigureManagedRetrievalPilot(true, 10)
	r := m.research
	fixed := time.Date(2026, 12, 30, 23, 50, 0, 0, time.UTC)
	r.now = func() time.Time { return fixed }
	r.mu.Lock()
	for n := 0; n < 9; n++ {
		r.db.PilotReservations[fmt.Sprintf("samui/previous-%d", n)] = true
	}
	if e := r.save(); e != nil {
		t.Fatal(e)
	}
	r.mu.Unlock()
	q := m.Quota("owner", true)
	if q.PilotRemaining == nil || *q.PilotRemaining != 1 || !q.ManagedRetrievalAvailable {
		t.Fatal(q)
	}
	if q := m.Quota("visitor", false); q.PilotRemaining != nil || q.ManagedRetrievalAvailable {
		t.Fatal(q)
	}
	id := "samui-osm-way-11"
	if _, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "balanced"); c != 202 {
		t.Fatal(c)
	}
	deadline := time.Now().Add(time.Second)
	for {
		d, _ := m.Detail("samui", id)
		if d.Status == "failed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	if paid.Load() != 1 {
		t.Fatal(paid.Load())
	}
	q = m.Quota("owner", true)
	if *q.PilotRemaining != 0 || !q.ManagedRetrievalAvailable {
		t.Fatal(q)
	}
	if d, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", "samui-osm-way-1", "owner", true, "managed", "balanced"); c != 429 || d.Reason != "managed_pilot_limit" {
		t.Fatal(d, c)
	}
	// A restart/day rollover cannot restore the one-time pilot budget or
	// permit a second paid attempt after a failed/unknown provider outcome.
	restarted, e := Load(dir, nil, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer restarted.Close()
	if e = restarted.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	if e = restarted.EnableFullResearch(store, 20, 3, fn); e != nil {
		t.Fatal(e)
	}
	restarted.ConfigureManagedRetrievalPilot(true, 10)
	restarted.research.now = func() time.Time { return fixed.Add(24 * time.Hour) }
	if d, c, _ := restarted.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "expanded"); c != 429 || d.Reason != "managed_pilot_already_used" {
		t.Fatal(d, c)
	}
	if q = restarted.Quota("owner", true); *q.PilotRemaining != 0 {
		t.Fatal(q)
	}
	if _, c, _ := restarted.StartAuthenticated(context.Background(), "samui", "samui-osm-way-6", "owner", true); c != 202 {
		t.Fatal(c)
	}
	deadline = time.Now().Add(time.Second)
	for {
		d, _ := restarted.Detail("samui", "samui-osm-way-6")
		if d.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	if classic.Load() != 1 || paid.Load() != 1 {
		t.Fatal(classic.Load(), paid.Load())
	}
}

func TestOSMAnonymousNamePrecision(t *testing.T) {
	for _, name := range []string{"A", "B", "a", "B.", "1", "99", "１２３", "#12", "A1", "B-2", "01A", "Building A", "Block C", "Unit 34", "Villa 12", "อาคาร A", "ตึก ก", "ห้อง 2", "A/B", "---"} {
		if publicOSMName(name) {
			t.Errorf("accepted anonymous label %q", name)
		}
	}
	for _, name := range []string{"J&Ariya Hotel", "J&Ariya", "KFC", "Wat Lamai", "วัดศิลางู", "Fai", "4U Resort", "Samui Beach Resort", "The Sea Koh Samui"} {
		if !publicOSMName(name) {
			t.Errorf("rejected real name %q", name)
		}
	}
	if got := publicOSMAliases([]string{"A", "B-2", "J&Ariya"}); len(got) != 1 || got[0] != "J&Ariya" {
		t.Fatal(got)
	}
}
func TestOSMActualAnonymousLabelsNotSearchableOrResearchable(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, err := Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	if e := m.EnableFullResearch(t.TempDir(), 10, 3, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		calls.Add(1)
		return ResearchResult{}, nil
	}); e != nil {
		t.Fatal(e)
	}
	m.EnableManagedRetrieval(true)
	for id, name := range map[string]string{"samui-osm-way-1356858371": "B", "samui-osm-way-1356858372": "A"} {
		f, ok := m.Feature("samui", id)
		if !ok || f.Properties.Name != name || f.Geometry.Type == "Point" {
			t.Fatal("original footprint/label lost", f)
		}
		d, ok := m.OSMDetail("samui", id)
		if !ok || d.Decision != "rejected" || d.Reason != "anonymous_building_label" || d.Name != "" || d.BuildingType != "hotel" || d.Purpose != "building:hotel" {
			t.Fatal(d)
		}
		if _, ok = m.OSMIdentity("samui", id); ok {
			t.Fatal("anonymous label returned as identity")
		}
		if _, ok = m.Lookup("samui", name); ok {
			t.Fatal("anonymous canonical search resolves")
		}
		for _, s := range m.Suggest("samui", name) {
			if s.FeatureID == id {
				t.Fatal("anonymous suggestion", s)
			}
		}
		for _, algorithm := range []string{"classic", "managed"} {
			got, code, e := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, algorithm, "")
			if code != 200 || e != nil || got.Reason != "unidentified_building" || calls.Load() != 0 {
				t.Fatal(got, code, e, calls.Load())
			}
		}
		if m.research.db.PilotReservations[key("samui", id)] {
			t.Fatal("paid reservation for anonymous label")
		}
	}
}

func TestAnonymousFootprintDoesNotEraseDistinctPublicPOIOrAddress(t *testing.T) {
	m, dir := osmFixture(t)
	id := "samui-osm-way-1"
	f, _ := m.Feature("samui", id)
	f.Properties.Name = "A"
	f.Properties.Address = "12 Shore Road Koh Samui"
	m.samuiSearch = buildSearch(m.indexes["samui"])
	if _, ok := m.Lookup("samui", "A"); ok {
		t.Fatal("anonymous name searchable")
	}
	if d, ok := m.Lookup("samui", f.Properties.Address); !ok || d.ID != id {
		t.Fatal(d, ok)
	}
	// Fixture POI has no conflicting numbered address and is independently
	// named, so it is still a site-only anchor, not the name of the footprint.
	if err := m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	x, ok := m.OSMIdentity("samui", id)
	if !ok || x.Name != "Island Coffee" || x.Scope != "site" || f.Properties.Name != "A" {
		t.Fatal(x, ok, f.Properties)
	}
}

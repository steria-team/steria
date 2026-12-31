package citymap

import (
	"context"
	"github.com/steria-team/steria/internal/houses"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestAutomaticOwnerPhotoSingleTerminalProof(t *testing.T) {
	dir := t.TempDir()
	src := writeMetroSynthetic(t, dir, "msk", 5)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	release := make(chan struct{})
	if e = m.EnableFullResearch(filepath.Join(dir, "r"), 10, 10, func(_ context.Context, req ResearchRequest, _ func(string)) (ResearchResult, error) {
		calls.Add(1)
		if req.AllowYandexPhotoDiscovery || !req.ExplicitPhoto || !req.PhotoOnly {
			t.Error("not bounded free lookup", req)
		}
		<-release
		return ResearchResult{PhotoAttempted: true}, nil
	}); e != nil {
		t.Fatal(e)
	}
	id := "msk-osm-way-3"
	if h, status := m.AutomaticApproximateCandidate("msk", id); status != "photo_lookup_pending" || h.AutoApproximateEligible || h.ApproximateFingerprint == "" {
		t.Fatal(status, h)
	}
	if _, code, _ := m.StartAutomaticOwnerPhoto("msk", id, "visitor", false, func() { t.Error("unauthorized callback") }); code != 403 {
		t.Fatal(code)
	}
	if calls.Load() != 0 {
		t.Fatal("read/visitor sent")
	}
	done := make(chan struct{}, 2)
	if _, code, e := m.StartAutomaticOwnerPhoto("msk", id, "owner", true, func() { done <- struct{}{} }); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	if _, code, e := m.StartAutomaticOwnerPhoto("msk", id, "owner", true, func() { done <- struct{}{} }); e != nil || code != 202 {
		t.Fatal(code, e)
	}
	close(release)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("callback not delivered")
	}
	h, status := m.AutomaticApproximateCandidate("msk", id)
	if status != "photo_not_found" || !h.AutoApproximateEligible || calls.Load() != 1 {
		t.Fatal(status, h, calls.Load())
	}
	if _, code, e := m.StartAutomaticOwnerPhoto("msk", id, "owner", true, func() { done <- struct{}{} }); e != nil || code != 200 {
		t.Fatal(code, e)
	}
	if calls.Load() != 1 || len(done) != 0 {
		t.Fatal("duplicate")
	}
	m.research.mu.Lock()
	rec := m.research.db.Records[photoKey("msk", id)]
	rec.FreePhotoCompleted = false
	m.research.db.Records[photoKey("msk", id)] = rec
	m.research.mu.Unlock()
	if h, status = m.AutomaticApproximateCandidate("msk", id); status != "photo_lookup_failed" || h.AutoApproximateEligible {
		t.Fatal(status, h)
	}
	if _, status = m.AutomaticApproximateCandidate("bangkok", id); status != "unavailable" {
		t.Fatal(status)
	}
}
func TestApproximateGeometryNYCAndLegacy(t *testing.T) {
	t.Setenv("MAP_NYC_PAID_DRAWINGS_ENABLED", "false")
	m := nycFixture(t)
	h, status := m.AutomaticApproximateCandidate("nyc", "nyc-oti-397738")
	if status != "photo_lookup_not_supported" || !h.AutoApproximateEligible || h.ApproximateFingerprint == "" || !h.CanGenerateIllustration() || h.ApproximateIdentity {
		t.Fatal(status, h)
	}
	if _, ok := m.ApproximateHouse("nyc", h.FeatureID, "wrong"); ok {
		t.Fatal("wrong ID")
	}
	s, status := LegacyAutomaticApproximateCandidate(houses.House{Address: "Невский проспект, 28"})
	if status != "photo_lookup_not_supported" || !s.AutoApproximateEligible || s.ApproximateGeometry != "legacy_catalog" {
		t.Fatal(status, s)
	}
	s.Photo = &houses.Photo{Usage: houses.PhotoDisplayOnly}
	if _, status = LegacyAutomaticApproximateCandidate(s); status != "ready_photo" {
		t.Fatal(status)
	}
}

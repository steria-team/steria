package citymap

import (
	"context"
	"github.com/steria-team/steria/internal/houses"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOwnerPhotoReferencePersistedExactAndRejected(t *testing.T) {
	dir := t.TempDir()
	src := writeMetroSynthetic(t, dir, "msk", 5)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	ref := houses.NewCommonsReference("File:Exact house.jpg", "https://commons.wikimedia.org/wiki/File:Exact_house.jpg", "strict_commons_identity_coordinates", "")
	fake := func(_ context.Context, _ ResearchRequest, _ func(string)) (ResearchResult, error) {
		return ResearchResult{PhotoAttempted: true, PhotoReference: ref}, nil
	}
	open := func() *Map {
		m, e := Load("", nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(dir); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(filepath.Join(dir, "journal"), 10, 10, fake); e != nil {
			t.Fatal(e)
		}
		return m
	}
	m := open()
	id := "msk-osm-way-3"
	if _, code, e := m.StartPhoto("msk", id, "owner", true); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	deadline := time.Now().Add(time.Second * 3)
	for {
		d, _ := m.Detail("msk", id)
		h := d.House.(houses.House)
		if d.PhotoStatus == "not_found" {
			if h.Photo != nil || h.PhotoReference != nil || !m.OwnerPhotoReference(d, h).ValidDiscovery() {
				t.Fatal(d, h)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout")
		}
		time.Sleep(time.Millisecond)
	}
	m.Close()
	m = open()
	defer m.Close()
	d, _ := m.Detail("msk", id)
	h := d.House.(houses.House)
	if !m.OwnerPhotoReference(d, h).ValidDiscovery() {
		t.Fatal("missing durable reference")
	}
	if ref := m.OwnerPhotoReference(d, houses.House{CityID: "msk", FeatureID: "wrong"}); ref != nil {
		t.Fatal("wrong ID accepted")
	}
	actual := h
	actual.Photo = &houses.Photo{Page: "https://noncanonical.example/photo"}
	if got := m.OwnerPhotoReference(d, actual); got != nil {
		t.Fatal("candidate replaced actual photo original", got)
	}

	// Synthetic existing WLM row demonstrates reject precedence, not a real
	// source/visual verification. Journal lock already held in this fixture.
	lock, e := os.CreateTemp(dir, "mock-review-lock")
	if e != nil {
		t.Fatal(e)
	}
	m.mskPhotoReview = &mskPhotoReview{lock: lock, rows: []PhotoReviewCandidate{{CandidateID: "c", City: "msk", BuildingID: id, SourceTitle: ref.SourceTitle, SourcePage: ref.SourcePage, SourceRevisionURL: "https://ru.wikivoyage.org/wiki/Special:PermanentLink/123", IdentityState: "exact_unique", GeometryVerified: true, Decision: "pending"}}, current: map[string]reviewAudit{"c": {Decision: "rejected", Reason: "wrong_building"}}}
	if got := m.OwnerPhotoReference(d, h); got != nil {
		t.Fatal("rejected pointer leaked", got)
	}
	m.mskPhotoReview.current["c"] = reviewAudit{Decision: "unknown", Reason: "license_unverified"}
	if got := m.OwnerPhotoReference(d, h); !got.ValidDiscovery() {
		t.Fatal("rights unknown lost pointer")
	}
	m.research.mu.Lock()
	rec := m.research.db.Records[photoKey("msk", id)]
	rec.PhotoReference = nil
	m.research.db.Records[photoKey("msk", id)] = rec
	m.research.mu.Unlock()
	if got := m.OwnerPhotoReference(d, h); !got.ValidDiscovery() || got.Evidence != "wlm_exact_address_point" {
		t.Fatal("WLM independent pointer", got)
	}
	m.mskPhotoReview.current["c"] = reviewAudit{Decision: "unknown", Reason: "unclear_identity"}
	if got := m.OwnerPhotoReference(d, h); got != nil {
		t.Fatal("ambiguous WLM surfaced", got)
	}

}

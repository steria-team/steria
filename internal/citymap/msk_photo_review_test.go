package citymap

import (
	"errors"
	"github.com/steria-team/steria/internal/houses"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMskPhotoReviewPinnedQueueDecisions(t *testing.T) {
	// All three journal opens need only the pinned Moscow pack.
	root, dir := filepath.Join("..", "..", "map-data"), t.TempDir()
	assembleFreeMetroPacks(t, root, dir, "msk")
	src := filepath.Join(root, "msk-wlm-photo-review-v1.json")
	raw, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "msk-wlm-photo-review-v1.json"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	journal := t.TempDir()
	open := func() *Map {
		m, e := Load(dir, nil, t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(dir); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMskPhotoReview(dir, journal); e != nil {
			t.Fatal(e)
		}
		return m
	}
	m := open()
	p, e := m.MskPhotoReviewPage(0, 50)
	if e != nil || p.Total != 1214 || p.Pending != 1214 || p.CategoryOnlyCount != 407 || len(p.Candidates) != 50 || p.NextOffset == nil || *p.NextOffset != 50 {
		t.Fatal(p.Total, p.Pending, e)
	}
	c := p.Candidates[0]
	before, ok := m.Detail("msk", c.BuildingID)
	if !ok {
		t.Fatal("missing physical card")
	}
	beforePhoto := before.House.(houses.House).Photo
	if c.Priority != "exact_filename_address" || c.LicenseState != "unverified" || c.PreviewAllowed || !c.GeometryVerified {
		t.Fatal(c)
	}
	if _, _, e = m.MskPhotoReviewDecide(c.CandidateID, PhotoReviewInput{Decision: "accept", Confirm: true, VisualConfirmed: true, RightsConfirmed: true}); !errors.Is(e, ErrPhotoReviewConflict) {
		t.Fatal(e)
	}
	if _, _, e = m.MskPhotoReviewDecide(c.CandidateID, PhotoReviewInput{Decision: "reject", Confirm: true}); !errors.Is(e, ErrPhotoReviewInvalid) {
		t.Fatal(e)
	}
	c, p, e = m.MskPhotoReviewDecide(c.CandidateID, PhotoReviewInput{Decision: "skip", Confirm: true})
	if e != nil || c.Decision != "unknown" || p.Unknown != 1 {
		t.Fatal(c, p.Unknown, e)
	}
	if _, _, e = m.MskPhotoReviewDecide(c.CandidateID, PhotoReviewInput{Decision: "skip", Confirm: true}); e != nil {
		t.Fatal(e)
	}
	other := open()
	if _, e = other.MskPhotoReviewPage(0, 20); !errors.Is(e, ErrPhotoReviewUnavailable) {
		t.Fatal("second writer allowed", e)
	}
	m.Close()
	got, e := other.MskPhotoReviewDetail(c.CandidateID)
	if e != nil || got.Decision != "unknown" || got.ReviewedAt == nil || got.BuildingGeometry == nil {
		t.Fatal(got, e)
	}
	got, p, e = other.MskPhotoReviewDecide(c.CandidateID, PhotoReviewInput{Decision: "reject", Confirm: true, Reason: "wrong_building"})
	if e != nil || got.Decision != "rejected" || p.Rejected != 1 || p.Unknown != 0 {
		t.Fatal(got, p, e)
	}
	if _, _, e = other.MskPhotoReviewDecide(c.CandidateID, PhotoReviewInput{Decision: "skip", Confirm: true}); !errors.Is(e, ErrPhotoReviewConflict) {
		t.Fatal(e)
	}
	after, ok := other.Detail("msk", c.BuildingID)
	if !ok || !reflect.DeepEqual(after.House.(houses.House).Photo, beforePhoto) {
		t.Fatal("review modified published photo")
	}
	final, e := other.MskPhotoReviewPage(1210, 20)
	if e != nil || len(final.Candidates) != 4 || final.NextOffset != nil {
		t.Fatal(final, e)
	}
	other.Close()
	again := open()
	defer again.Close()
	got, e = again.MskPhotoReviewDetail(c.CandidateID)
	if e != nil || got.Decision != "rejected" || got.Reason != "wrong_building" {
		t.Fatal(got, e)
	}
}

func TestMskPhotoReviewCorruptJournalFailsClosed(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef"
	q := &mskPhotoReview{rows: []PhotoReviewCandidate{{CandidateID: id}}, index: map[string]int{id: 0}, digests: map[string]string{id: "expected"}, file: filepath.Join(t.TempDir(), "journal.json")}
	// Never infer an approval from unauthenticated or corrupted persisted data.
	if e := os.WriteFile(q.file, []byte(`{"version":1,"sidecar_sha256":"wrong","events":[]}`), 0600); e != nil {
		t.Fatal(e)
	}
	if e := q.ready(); !errors.Is(e, ErrPhotoReviewUnavailable) || !q.invalid || q.lock != nil {
		t.Fatal(e)
	}
	m := &Map{mskPhotoReview: q}
	if _, _, e := m.MskPhotoReviewDecide(id, PhotoReviewInput{Decision: "reject", Confirm: true, Reason: "wrong_building"}); !errors.Is(e, ErrPhotoReviewUnavailable) {
		t.Fatal(e)
	}
	if _, e := m.MskPhotoReviewPage(0, 1); !errors.Is(e, ErrPhotoReviewUnavailable) {
		t.Fatal(e)
	}
}

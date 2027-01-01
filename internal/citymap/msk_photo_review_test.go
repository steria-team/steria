package citymap

import (
	"context"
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
	ctx, total := t.Context(), 1214+len(mskMonuments.Photos)
	if total < 2500 {
		t.Fatal("no photos of Wikidata monuments", total)
	}
	m := open()
	p, e := m.MskPhotoReviewPage(0, 50)
	if e != nil || p.Total != total || p.Pending != total || p.CategoryOnlyCount != 407 || len(p.Candidates) != 50 || p.NextOffset == nil || *p.NextOffset != 50 {
		t.Fatal(p.Total, p.Pending, e)
	}
	c := p.Candidates[0]
	before, ok := m.Detail("msk", c.BuildingID)
	if !ok {
		t.Fatal("missing physical card")
	}
	beforePhoto := before.House.(houses.House).Photo
	if c.Priority != "exact_filename_address" || c.LicenseState != "unverified" || !c.PreviewAllowed || c.PreviewURL != "/v1/admin/msk-photo-review/"+c.CandidateID+"/preview" || !c.GeometryVerified {
		t.Fatal(c)
	}
	if _, _, e = m.MskPhotoReviewDecide(ctx, c.CandidateID, PhotoReviewInput{Decision: "accept", Confirm: true}, nil); !errors.Is(e, ErrPhotoReviewInvalid) {
		t.Fatal(e)
	}
	if _, _, e = m.MskPhotoReviewDecide(ctx, c.CandidateID, PhotoReviewInput{Decision: "reject", Confirm: true}, nil); !errors.Is(e, ErrPhotoReviewInvalid) {
		t.Fatal(e)
	}
	c, p, e = m.MskPhotoReviewDecide(ctx, c.CandidateID, PhotoReviewInput{Decision: "skip", Confirm: true}, nil)
	if e != nil || c.Decision != "unknown" || p.Unknown != 1 {
		t.Fatal(c, p.Unknown, e)
	}
	if _, _, e = m.MskPhotoReviewDecide(ctx, c.CandidateID, PhotoReviewInput{Decision: "skip", Confirm: true}, nil); e != nil {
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
	got, p, e = other.MskPhotoReviewDecide(ctx, c.CandidateID, PhotoReviewInput{Decision: "reject", Confirm: true, Reason: "wrong_building"}, nil)
	if e != nil || got.Decision != "rejected" || p.Rejected != 1 || p.Unknown != 0 {
		t.Fatal(got, p, e)
	}
	if _, _, e = other.MskPhotoReviewDecide(ctx, c.CandidateID, PhotoReviewInput{Decision: "skip", Confirm: true}, nil); !errors.Is(e, ErrPhotoReviewConflict) {
		t.Fatal(e)
	}
	after, ok := other.Detail("msk", c.BuildingID)
	if !ok || !reflect.DeepEqual(after.House.(houses.House).Photo, beforePhoto) {
		t.Fatal("review modified published photo")
	}
	final, e := other.MskPhotoReviewPage(total-4, 20)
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
	if _, _, e := m.MskPhotoReviewDecide(t.Context(), id, PhotoReviewInput{Decision: "reject", Confirm: true, Reason: "wrong_building"}, nil); !errors.Is(e, ErrPhotoReviewUnavailable) {
		t.Fatal(e)
	}
	if _, e := m.MskPhotoReviewPage(0, 1); !errors.Is(e, ErrPhotoReviewUnavailable) {
		t.Fatal(e)
	}
}

func TestMskPhotoReviewAcceptedPhotoOnCard(t *testing.T) {
	root, dir, journal, ctx := filepath.Join("..", "..", "map-data"), t.TempDir(), t.TempDir(), t.Context()
	assembleFreeMetroPacks(t, root, dir, "msk")
	raw, e := os.ReadFile(filepath.Join(root, "msk-wlm-photo-review-v1.json"))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "msk-wlm-photo-review-v1.json"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	open := func() *Map {
		m, e := Load(dir, nil, t.TempDir())
		if e == nil {
			e = m.EnableMetropolises(dir)
		}
		if e == nil {
			e = m.EnableMskPhotoReview(dir, journal)
		}
		if e != nil {
			t.Fatal(e)
		}
		return m
	}
	photo := func(m *Map, id string) *houses.Photo {
		d, ok := m.Detail("msk", id)
		if !ok {
			t.Fatal("no card")
		}
		h := d.House.(houses.House)
		if byID, ok := m.Photo(h.ID()); ok != (h.Photo != nil) || ok && byID.Source != h.Photo.Source {
			t.Fatal("the card and the photo itself differ")
		}
		return h.Photo
	}
	m := open()
	// Two from Wikidata: with an answer of Commons and without one.
	var found []PhotoReviewCandidate
	for _, c := range m.mskPhotoReview.rows {
		if c.Priority == "wikidata_monument_point" && len(found) < 2 {
			found = append(found, c)
		}
	}
	yes := PhotoReviewInput{Decision: "accept", Confirm: true, VisualConfirmed: true}
	if photo(m, found[0].BuildingID) != nil {
		t.Fatal("a photo before the review")
	}
	c, p, e := m.MskPhotoReviewDecide(ctx, found[0].CandidateID, yes, func(_ context.Context, title string) (*LicensedPhoto, error) {
		if title != found[0].SourceTitle {
			t.Fatal(title)
		}
		return &LicensedPhoto{Source: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/ab/A.jpg/960px-A.jpg", Author: "Автор", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/"}, nil
	})
	if e != nil || c.Decision != "accepted" || p.Accepted != 1 || p.Pending != p.Total-1 {
		t.Fatal(c, p.Accepted, e)
	}
	got := photo(m, found[0].BuildingID)
	if got == nil || got.Author != "Автор" || got.License != "CC BY 4.0" || got.Source != "https://upload.wikimedia.org/wikipedia/commons/thumb/a/ab/A.jpg/960px-A.jpg" || got.Page != found[0].SourcePage {
		t.Fatalf("%+v", got)
	}
	_, original := commonsPicture(found[1].SourceTitle)
	small := yes
	small.Picture = original
	if _, _, e = m.MskPhotoReviewDecide(ctx, found[1].CandidateID, small, func(context.Context, string) (*LicensedPhoto, error) { return nil, errors.New("busy") }); e != nil {
		t.Fatal(e)
	}
	if got = photo(m, found[1].BuildingID); got == nil || got.Source != original || got.Author != "" {
		t.Fatalf("%+v", got)
	}
	first := m.mskPhotoReview.rows[0].CandidateID
	if _, p, e = m.MskPhotoReviewDecide(ctx, first, PhotoReviewInput{Decision: "skip", Confirm: true}, nil); e != nil || p.FirstPending == nil || *p.FirstPending != 1 {
		t.Fatal(p.FirstPending, e)
	}
	m.Close()
	// After a restart the photo is there without opening the review.
	m = open()
	defer m.Close()
	if photo(m, found[0].BuildingID) == nil {
		t.Fatal("the decision was lost")
	}
	if _, _, e = m.MskPhotoReviewDecide(ctx, found[0].CandidateID, PhotoReviewInput{Decision: "reject", Confirm: true, Reason: "wrong_building"}, nil); e != nil {
		t.Fatal(e)
	}
	if photo(m, found[0].BuildingID) != nil {
		t.Fatal("a rejected photo stayed on the card")
	}
	if _, _, e = m.MskPhotoReviewDecide(ctx, found[0].CandidateID, yes, nil); !errors.Is(e, ErrPhotoReviewConflict) {
		t.Fatal(e)
	}
}

func TestCommonsPicture(t *testing.T) {
	wide, original := commonsPicture("File:Bardygin mansion.jpg")
	if original != "https://upload.wikimedia.org/wikipedia/commons/d/d6/Bardygin_mansion.jpg" ||
		wide != "https://upload.wikimedia.org/wikipedia/commons/thumb/d/d6/Bardygin_mansion.jpg/960px-Bardygin_mansion.jpg" {
		t.Fatal(wide, original)
	}
}

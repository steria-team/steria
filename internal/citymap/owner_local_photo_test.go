package citymap

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

func localSyntheticPhoto(t *testing.T, format string, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for x := 0; x < 64; x++ {
		for y := 0; y < 64; y++ {
			img.SetRGBA(x, y, color.RGBA{shade, uint8(x * 4), uint8(y * 4), 255})
		}
	}
	var b bytes.Buffer
	var e error
	if format == "png" {
		e = png.Encode(&b, img)
	} else {
		e = jpeg.Encode(&b, img, nil)
	}
	if e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func ownerLocalTestMap(t *testing.T, dir, journalDir string) *Map {
	t.Helper()
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	// Mock pack binding. Real production must have the exact immutable digest.
	m.metro["msk"].manifest.FootprintsSHA256 = mskReviewPackSHA
	if e = m.EnableOwnerLocalPhotos(journalDir); e != nil {
		m.Close()
		t.Fatal(e)
	}
	return m
}
func TestOwnerLocalPhotoStagePublishRestart(t *testing.T) {
	dir := t.TempDir()
	input := writeMetroSynthetic(t, dir, "msk", 4)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: input, OutputDir: dir, Snapshot: "2026-12-29T00:11:00Z"}); e != nil {
		t.Fatal(e)
	}
	journalDir := t.TempDir()
	id := "msk-osm-way-1"
	m := ownerLocalTestMap(t, dir, journalDir)
	target, e := m.OwnerLocalPhotoTarget(id)
	if e != nil || target.BuildingID != id || target.BuildingGeometry.Type != "Polygon" {
		t.Fatal(target, e)
	}
	raw := localSyntheticPhoto(t, "png", 120)
	in := OwnerLocalPhotoInput{RequestID: strings.Repeat("a", 32), TargetFingerprint: target.TargetFingerprint, Author: "Fixture photographer", RightsBasis: "owner_created", RightsAttested: true}
	if _, e = m.StageOwnerLocalPhoto(id, OwnerLocalPhotoInput{}, raw); !errors.Is(e, ErrOwnerLocalInvalid) {
		t.Fatal(e)
	}
	stage, e := m.StageOwnerLocalPhoto(id, in, raw)
	if e != nil || stage.State != "staged" || stage.SHA256 == ownerLocalHash(raw) {
		t.Fatal(stage, e)
	}
	if before, ok := m.Detail("msk", id); !ok || before.House.(houses.House).Photo != nil {
		t.Fatal("staged photo leaked")
	}
	if _, ok := m.Photo(target.houseID); ok {
		t.Fatal("preview became public")
	}
	preview, e := m.OwnerLocalPhotoPreview(id, stage.StageID)
	if e != nil || ownerLocalHash(preview) != stage.SHA256 || bytes.Equal(raw, preview) {
		t.Fatal(e)
	}
	if _, e = m.OwnerLocalPhotoPreview("msk-osm-way-2", stage.StageID); !errors.Is(e, ErrOwnerLocalNotFound) {
		t.Fatal(e)
	}
	again, e := m.StageOwnerLocalPhoto(id, in, raw)
	if e != nil || again.StageID != stage.StageID {
		t.Fatal(again, e)
	}
	changed := in
	changed.Author = "Different author"
	if _, e = m.StageOwnerLocalPhoto(id, changed, raw); !errors.Is(e, ErrOwnerLocalConflict) {
		t.Fatal(e)
	}
	other := ownerLocalTestMap(t, dir, journalDir)
	defer other.Close()
	if _, e = other.DecideOwnerLocalPhoto(id, OwnerLocalPhotoDecision{StageID: stage.StageID, TargetFingerprint: target.TargetFingerprint, SHA256: stage.SHA256, ConfirmRights: true, ConfirmVisual: true}, "published"); !errors.Is(e, ErrOwnerLocalDisabled) {
		t.Fatal("second writer", e)
	}
	m.Close()
	decision := OwnerLocalPhotoDecision{StageID: stage.StageID, TargetFingerprint: target.TargetFingerprint, SHA256: stage.SHA256, ConfirmRights: true, ConfirmVisual: true}
	bad := decision
	bad.ConfirmVisual = false
	if _, e = other.DecideOwnerLocalPhoto(id, bad, "published"); !errors.Is(e, ErrOwnerLocalInvalid) {
		t.Fatal(e)
	}
	bad = decision
	bad.SHA256 = strings.Repeat("f", 64)
	if _, e = other.DecideOwnerLocalPhoto(id, bad, "published"); !errors.Is(e, ErrOwnerLocalConflict) {
		t.Fatal(e)
	}
	pub, e := other.DecideOwnerLocalPhoto(id, decision, "published")
	if e != nil || pub.State != "published" {
		t.Fatal(pub, e)
	}
	d, ok := other.Detail("msk", id)
	if !ok {
		t.Fatal("missing detail")
	}
	h := d.House.(houses.House)
	if d.PhotoStatus != "ready" || h.Photo == nil || !h.Photo.DisplayOnly() || h.CanGenerateIllustration() || h.Photo.Source != "" || h.Photo.LocalContentID != stage.StageID || h.Photo.CaptureDate != "" || h.Photo.CurrentAppearanceVerified == nil || *h.Photo.CurrentAppearanceVerified {
		t.Fatal(h.Photo, d.PhotoStatus)
	}
	if h.Photo.Author != in.Author {
		t.Fatal("lost credit")
	}
	public, e := other.OwnerLocalPhotoBytes(h.ID(), stage.StageID)
	if e != nil || !bytes.Equal(public, preview) {
		t.Fatal(e)
	}
	if _, e = other.OwnerLocalPhotoBytes(h.ID(), strings.Repeat("f", 32)); !errors.Is(e, ErrOwnerLocalNotFound) {
		t.Fatal(e)
	}
	if _, e = other.OwnerLocalPhotoPreview(id, stage.StageID); !errors.Is(e, ErrOwnerLocalNotFound) {
		t.Fatal(e)
	}
	if again, e = other.DecideOwnerLocalPhoto(id, decision, "published"); e != nil || again.State != "published" {
		t.Fatal(e)
	}
	in.RequestID = strings.Repeat("b", 32)
	if _, e = other.StageOwnerLocalPhoto(id, in, localSyntheticPhoto(t, "jpeg", 130)); !errors.Is(e, ErrOwnerLocalConflict) {
		t.Fatal("overwrite", e)
	}
	other.Close()
	restart := ownerLocalTestMap(t, dir, journalDir)
	defer restart.Close()
	p, ok := restart.Photo(h.ID())
	if !ok || p.LocalContentID != stage.StageID || !p.DisplayOnly() {
		t.Fatal(p, ok)
	}
	if _, e = restart.OwnerLocalPhotoBytes(h.ID(), stage.StageID); e != nil {
		t.Fatal(e)
	}
	// Identical content must never be attached to another contour.
	target2, e := restart.OwnerLocalPhotoTarget("msk-osm-way-2")
	if e != nil {
		t.Fatal(e)
	}
	in.TargetFingerprint = target2.TargetFingerprint
	if _, e = restart.StageOwnerLocalPhoto(target2.BuildingID, in, raw); !errors.Is(e, ErrOwnerLocalConflict) {
		t.Fatal("cross-building duplicate", e)
	}
	// A changed map binding invalidates the preview and public byte path.
	restart.metro["msk"].manifest.Snapshot = "2027-01-01T00:00:00Z"
	if _, e = restart.OwnerLocalPhotoBytes(h.ID(), stage.StageID); !errors.Is(e, ErrOwnerLocalNotFound) {
		t.Fatal("stale photo still served", e)
	}
}

func TestOwnerLocalPhotoContentValidation(t *testing.T) {
	for _, tc := range []struct {
		raw  []byte
		want error
	}{
		{[]byte("<svg onload=alert(1)>"), ErrOwnerLocalInvalid},
		{make([]byte, OwnerLocalPhotoInputLimit+1), ErrOwnerLocalTooLarge},
		{[]byte{0xff, 0xd8, 0xff, 0}, ErrOwnerLocalInvalid},
	} {
		if _, _, _, e := normalizeOwnerLocalPhoto(tc.raw); !errors.Is(e, tc.want) {
			t.Fatal(e, tc.want)
		}
	}
	raw := localSyntheticPhoto(t, "jpeg", 40)
	// Decoder deliberately ignores trailing data, and clean reencoding must strip it.
	raw = append(raw, []byte("private filename / EXIF GPS marker")...)
	cleaned, w, h, e := normalizeOwnerLocalPhoto(raw)
	if e != nil || w != 64 || h != 64 || bytes.Contains(cleaned, []byte("EXIF GPS marker")) {
		t.Fatal(w, h, e)
	}
	// Header advertises huge PNG dimensions; reject before allocating decoded pixels.
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 4097, 32)))
	if _, _, _, e = normalizeOwnerLocalPhoto(b.Bytes()); !errors.Is(e, ErrOwnerLocalTooLarge) {
		t.Fatal(e)
	}
}
func TestOwnerLocalPhotoCorruptJournalAndBytes(t *testing.T) {
	q := &ownerLocalPhotoStore{dir: t.TempDir(), slots: make(chan struct{}, 1)}
	if e := os.WriteFile(q.journalPath(), []byte(`{"version":1,"stages":[],"events":[{"stage_id":"fake","decision":"published","at":"2026-12-31T00:00:00Z"}]}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := q.load(); !errors.Is(e, ErrOwnerLocalDisabled) || !q.invalid {
		t.Fatal(e)
	}
	stage := OwnerLocalPhotoStage{StageID: strings.Repeat("a", 32), SHA256: strings.Repeat("b", 64), Bytes: 3}
	if e := os.WriteFile(filepath.Join(q.dir, stage.StageID+".jpg"), []byte("bad"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := q.bytes(stage); !errors.Is(e, ErrOwnerLocalDisabled) {
		t.Fatal(e)
	}
	// No terminal decision can be restored without explicit confirmation.
	j := ownerLocalJournalEmpty()
	now := time.Now().UTC()
	in := OwnerLocalPhotoInput{RequestID: strings.Repeat("a", 32), TargetFingerprint: strings.Repeat("b", 64), Author: "Fixture", RightsBasis: "owner_created", RightsAttested: true}
	sha := strings.Repeat("c", 64)
	st := OwnerLocalPhotoStage{BuildingID: "msk-osm-way-1", HouseID: "msk-fixture", Input: in, SHA256: sha, Bytes: 10, Width: 32, Height: 32, CreatedAt: now}
	st.StageID = ownerLocalStageID(st.BuildingID, in, sha)
	j.Stages = append(j.Stages, st)
	j.Events = append(j.Events, ownerLocalPhotoEvent{StageID: st.StageID, Decision: "published", At: now})
	if ownerLocalJournalValid(j) {
		t.Fatal("published event missing confirmations accepted")
	}
	j.Events[0].RightsConfirmed = true
	j.Events[0].VisualConfirmed = true
	if !ownerLocalJournalValid(j) {
		t.Fatal("valid event rejected")
	}
}

func TestOwnerLocalPhotoRejectsExistingAndActiveProviderState(t *testing.T) {
	d := t.TempDir()
	input := writeMetroSynthetic(t, d, "msk", 3)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: input, OutputDir: d, Snapshot: "2026-12-29T00:11:00Z"}); e != nil {
		t.Fatal(e)
	}
	m := ownerLocalTestMap(t, d, t.TempDir())
	defer m.Close()
	id := "msk-osm-way-1"
	target, e := m.OwnerLocalPhotoTarget(id)
	if e != nil {
		t.Fatal(e)
	}
	raw := localSyntheticPhoto(t, "png", 75)
	in := OwnerLocalPhotoInput{RequestID: strings.Repeat("a", 32), TargetFingerprint: target.TargetFingerprint, Author: "Fixture", RightsBasis: "owner_created", RightsAttested: true}
	prior := &LicensedPhoto{Page: "https://commons.wikimedia.org/wiki/File:fixture.jpg"}
	m.research = &Research{db: journal{Records: map[string]record{photoKey("msk", id): {Photo: prior, Status: "known"}}}}
	if _, e = m.StageOwnerLocalPhoto(id, in, raw); !errors.Is(e, ErrOwnerLocalConflict) {
		t.Fatal("existing display photo overwritten", e)
	}
	if m.research.db.Records[photoKey("msk", id)].Photo != prior {
		t.Fatal("prior source mutated")
	}
	m.research.db.Records = map[string]record{}
	st, e := m.StageOwnerLocalPhoto(id, in, raw)
	if e != nil {
		t.Fatal(e)
	}
	m.research.db.Records[photoKey("msk", id)] = record{Status: "researching"}
	decision := OwnerLocalPhotoDecision{StageID: st.StageID, TargetFingerprint: target.TargetFingerprint, SHA256: st.SHA256, ConfirmRights: true, ConfirmVisual: true}
	if _, e = m.DecideOwnerLocalPhoto(id, decision, "published"); !errors.Is(e, ErrOwnerLocalConflict) {
		t.Fatal("in-flight provider replaced", e)
	}
	m.research.db.Records = map[string]record{}
	cancel := OwnerLocalPhotoDecision{StageID: st.StageID, TargetFingerprint: target.TargetFingerprint, SHA256: st.SHA256, Confirm: true}
	got, e := m.DecideOwnerLocalPhoto(id, cancel, "discarded")
	if e != nil || got.State != "discarded" {
		t.Fatal(got, e)
	}
	if _, e = m.DecideOwnerLocalPhoto(id, decision, "published"); !errors.Is(e, ErrOwnerLocalConflict) {
		t.Fatal("discarded stage published", e)
	}
	if _, e = m.OwnerLocalPhotoPreview(id, st.StageID); !errors.Is(e, ErrOwnerLocalNotFound) {
		t.Fatal(e)
	}
}

func TestOwnerLocalContentCannotBecomeGenerationEligible(t *testing.T) {
	yes := true
	h := houses.House{CityID: "msk", FeatureID: "msk-osm-way-1", Photo: &houses.Photo{LocalContentID: "fixture", GenerationEligible: &yes, Usage: "generation_allowed"}}
	if !h.Photo.DisplayOnly() || h.CanGenerateIllustration() {
		t.Fatal("local source kind must fail closed independent of flag")
	}
}

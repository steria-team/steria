package citymap

import (
	"github.com/steria-team/steria/internal/houses"
	"os"
	"testing"
)

func TestMediaInventoryStoredIdentityNoLazyReview(t *testing.T) {
	feature := "msk-osm-way-123"
	f := &Feature{ID: feature, Properties: Properties{Address: "Fixture 1", Source: "OpenStreetMap"}}
	id := houses.House{CityID: "msk", FeatureID: feature}.ID()
	m := &Map{indexes: map[string]*cityIndex{"msk": {features: map[string]*Feature{feature: f}}}}
	if h, ok := m.InventoryFeatureIdentity("msk", feature, id); !ok || h.ID() != id {
		t.Fatal(h, ok)
	}
	for _, bad := range []string{"not/id", "msk-osm-way-456"} {
		if _, ok := m.InventoryFeatureIdentity("msk", bad, id); ok {
			t.Fatal(bad)
		}
	}
	if _, ok := m.InventoryFeatureIdentity("msk", feature, "wrong"); ok {
		t.Fatal("wrong hash")
	}
	if _, ok := (*Map)(nil).InventoryKnownHouse(id); ok {
		t.Fatal("nil map")
	}
	if b := (*Map)(nil).InventoryPhotoBindings(id); b != nil {
		t.Fatal(b)
	}
	p := &LicensedPhoto{Source: "https://upload.wikimedia.org/wikipedia/commons/a/b/Fixture.jpg", Page: "https://commons.wikimedia.org/wiki/File:Fixture.jpg", Author: "Fixture author", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", CheckedAt: "2026-12-31T00:00:00Z"}
	m.research = &Research{photoIDs: map[string]string{id: "msk/" + feature}, db: journal{Records: map[string]record{photoKey("msk", feature): {Status: "known", Photo: p, PhotoAttemptOrigin: "manual"}}}}
	if h, ok := m.InventoryKnownHouse(id); !ok || h.FeatureID != feature {
		t.Fatal(h, ok)
	}
	if refs := m.InventoryPhotoBindings(id); len(refs) != 1 || refs[0].House.Photo == nil || refs[0].Provenance != "stored_photo_reference" {
		t.Fatal(refs)
	}
	m.research.db.Records[photoKey("msk", feature)] = record{Status: "known", Photo: p, PhotoAttemptOrigin: "night_discovery"}
	if refs := m.InventoryPhotoBindings(id); len(refs) != 0 {
		t.Fatal("night experiment leaked", refs)
	}
	// A not-yet-ready owner review journal must not be initialized during the audit.
	// Wrong subject is not the stored exact building even if the reverse ID matches.
	wrong := *p
	wrong.SubjectID = "msk-osm-way-456"
	m.research.db.Records[photoKey("msk", feature)] = record{Status: "known", Photo: &wrong, PhotoAttemptOrigin: "manual"}
	if refs := m.InventoryPhotoBindings(id); len(refs) != 0 {
		t.Fatal("neighbor", refs)
	}
	m.research = nil
	q := &mskPhotoReview{houses: map[string]string{id: feature}, building: map[string]int{feature: 0}, rows: []PhotoReviewCandidate{{CandidateID: "fixture"}}, current: map[string]reviewAudit{"fixture": {Decision: "accepted", Photo: p}}, file: t.TempDir() + "/missing.json"}
	m.mskPhotoReview = q
	if refs := m.InventoryPhotoBindings(id); len(refs) != 0 || q.lock != nil {
		t.Fatal("lazy review initialized", refs)
	}
	if _, e := os.Stat(q.file); !os.IsNotExist(e) {
		t.Fatal("journal created")
	}
	lock, e := os.Open(os.DevNull)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Close()
	q.lock = lock
	if refs := m.InventoryPhotoBindings(id); len(refs) != 1 || refs[0].Provenance != "owner_review_reference" {
		t.Fatal(refs)
	}
	// Same known identity in multiple already-existing indexes, not ambiguity.
	m.research = &Research{photoIDs: map[string]string{id: "msk/" + feature}, db: journal{Records: map[string]record{}}}
	if h, ok := m.InventoryKnownHouse(id); !ok || h.FeatureID != feature {
		t.Fatal(h, ok)
	}
	samFeature := "samui-osm-way-12"
	samID := houses.House{CityID: "samui", FeatureID: samFeature}.ID()
	m.indexes["samui"] = &cityIndex{features: map[string]*Feature{samFeature: {ID: samFeature, Properties: Properties{Address: "Fixture"}}}}
	m.samuiHouses = map[string]string{samID: samFeature}
	if h, ok := m.InventoryKnownHouse(samID); !ok || h.ID() != samID {
		t.Fatal(h, ok)
	}
	if (*Map)(nil).InventoryCuratedIDs() != nil {
		t.Fatal("nil curated")
	}
	f.Properties.DistrictID = MytishchiLocality
	if _, ok := m.InventoryKnownHouse(id); ok {
		t.Fatal("unsupported identity")
	}
	// Fixture lock is not owned by actual map lifecycle, don't close m.
}
func TestMediaInventoryActualImmutablePins(t *testing.T) {
	dir := os.Getenv("METRO_REAL_PACK_DIR")
	if dir == "" {
		t.Skip("actual committed data optional")
	}
	m, e := Load(dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	if e = m.EnableCuratedLandmarkPhotos(dir); e != nil {
		t.Fatal(e)
	}
	ids := m.InventoryCuratedIDs()
	if len(ids) != 15 {
		t.Fatal(len(ids))
	}
	for _, id := range ids {
		if h, ok := m.InventoryKnownHouse(id); !ok || h.ID() != id {
			t.Fatal("known curated identity", id)
		}
		found := false
		for _, r := range m.InventoryPhotoBindings(id) {
			if r.Provenance == "curated_reviewed_reference" {
				found = true
				if r.House.Photo == nil || r.House.Photo.SourceBytes < 1 || r.House.Photo.SourceSHA256 == "" {
					t.Fatal(r)
				}
			}
		}
		if !found {
			t.Fatal("pin missing", id)
		}
	}
	for _, p := range mskDatedPhotoPins {
		h := houses.House{CityID: "msk", FeatureID: p.ID}
		if known, ok := m.InventoryKnownHouse(h.ID()); !ok || known.ID() != h.ID() {
			t.Fatal("known dated ID", h.ID())
		}
		refs := m.InventoryPhotoBindings(h.ID())
		if len(refs) == 0 {
			t.Fatal("dated pin missing", p.ID)
		}
	}
}

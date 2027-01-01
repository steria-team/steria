package citymap

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

func mytishchiDrawingsMap(t *testing.T) *Map {
	t.Helper()
	dir := t.TempDir()
	makeLocalPack(t, dir, "улица Мира, 10", 1, 37.61, 55.75, "2026-12-29T00:11:00Z")
	makeLocalPack(t, filepath.Join(dir, "mytishchi"), "Мытищи, улица Мира, 10", 2, 37.73, 55.91, "2027-01-01T00:04:00Z")
	m, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	if err := m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMytishchiDrawingsResolveExactContourWithoutPhoto(t *testing.T) {
	m := mytishchiDrawingsMap(t)
	var candidates []houses.House
	for _, id := range []string{"msk-osm-way-1", "msk-osm-way-2"} {
		d, ok := m.Detail("msk", id)
		if !ok {
			t.Fatal("missing fixture", id)
		}
		h, ok := m.ApproximateCandidate(d)
		if !ok || !h.CanGenerateIllustration() || !h.ApproximateIdentity || h.ApproximateBlockReason != "" || h.ApproximateFingerprint == "" || h.Photo != nil {
			t.Fatalf("drawing capability: %+v, %t", h, ok)
		}
		found, ok := m.ApproximateHouse("msk", id, h.ID())
		if !ok || found.ID() != h.ID() || found.DistrictID != h.DistrictID || found.Address != h.Address || found.ApproximateFingerprint != h.ApproximateFingerprint {
			t.Fatalf("restored another house: %+v", found)
		}
		candidates = append(candidates, h)
	}
	moscow, mytishchi := candidates[0], candidates[1]
	if mytishchi.DistrictID != MytishchiLocality || !strings.HasPrefix(mytishchi.Address, mytishchiPrefix) || mytishchi.ID() == moscow.ID() || mytishchi.ApproximateFingerprint == moscow.ApproximateFingerprint {
		t.Fatal("locality or physical identity lost", candidates)
	}
	for _, tc := range []struct{ city, feature, id string }{
		{"msk", moscow.FeatureID, mytishchi.ID()},
		{"msk", mytishchi.FeatureID, moscow.ID()},
		{"mytishchi", mytishchi.FeatureID, mytishchi.ID()},
		{"msk", "", mytishchi.ID()},
	} {
		if _, ok := m.ApproximateHouse(tc.city, tc.feature, tc.id); ok {
			t.Fatal("accepted a mismatched catalogue identity", tc)
		}
	}
	d, _ := m.Detail("msk", mytishchi.FeatureID)
	for _, invalid := range []Detail{
		{City: "msk", ID: d.ID, House: "not a house"},
		{City: "mytishchi", ID: d.ID, House: d.House},
		{City: "bangkok", ID: d.ID, House: d.House},
		{City: "msk", ID: moscow.FeatureID, House: d.House},
	} {
		if _, ok := m.ApproximateCandidate(invalid); ok {
			t.Fatal("accepted an invalid drawing identity", invalid)
		}
	}
	if _, reason := m.photoIdentity(d); reason != "unsupported_locality" {
		t.Fatal("standalone photo search was opened", reason)
	}
	// Moscow's identically numbered house cannot prove a Mytishchi address.
	h := d.House.(houses.House)
	h.Address = moscow.Address
	d.House = h
	if got, ok := m.ApproximateCandidate(d); !ok || got.ApproximateIdentity || got.ApproximateBlockReason != "ambiguous_building" {
		t.Fatal("accepted unqualified address", got, ok)
	}
}

func TestMytishchiAutomaticSketchRequiresFreshUnsupportedContour(t *testing.T) {
	m := mytishchiDrawingsMap(t)
	const id = "msk-osm-way-2"
	assert := func(t *testing.T, want string, eligible bool) {
		t.Helper()
		h, status := m.AutomaticApproximateCandidate("msk", id)
		if status != want || h.AutoApproximateEligible != eligible || h.DistrictID != MytishchiLocality || h.ApproximateFingerprint == "" {
			t.Fatal(status, h)
		}
	}
	assert(t, "photo_lookup_not_supported", true)
	if err := m.EnableFullResearch(t.TempDir(), 10, 10, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		t.Error("unsupported photo lookup must never call a provider")
		return ResearchResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	assert(t, "photo_lookup_not_supported", true)
	if _, code, err := m.StartAutomaticOwnerPhoto("msk", id, "owner", true, func() { t.Error("no photo callback") }); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	for _, tc := range []struct {
		name string
		rec  record
		want string
	}{
		{"running", record{Status: "researching"}, "photo_searching"},
		{"failed", record{Status: "failed"}, "photo_lookup_failed"},
		{"unknown", record{Status: "unknown"}, "photo_lookup_failed"},
		{"previous miss", record{Status: "not_found", FreePhotoCompleted: true}, "photo_lookup_failed"},
		{"failure timestamp", record{PhotoFailureAt: time.Now()}, "photo_lookup_failed"},
		{"existing photo record", record{Photo: &LicensedPhoto{}}, "photo_lookup_failed"},
		{"attempt counter", record{PhotoAttemptCount: 1}, "photo_lookup_failed"},
		{"previous check", record{PhotoCheckedAt: time.Now()}, "photo_lookup_failed"},
		{"failure code", record{PhotoFailureCode: "commons_backoff"}, "photo_lookup_failed"},
		{"automatic attempt marker", record{AutoPhotoAttempt: true}, "photo_lookup_failed"},
		{"paid attempt marker", record{YandexPhotoAttempted: true}, "photo_lookup_failed"},
		{"completed lookup marker", record{FreePhotoCompleted: true}, "photo_lookup_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m.research.mu.Lock()
			m.research.db.Records[photoKey("msk", id)] = tc.rec
			m.research.mu.Unlock()
			assert(t, tc.want, false)
		})
	}
	m.research.mu.Lock()
	delete(m.research.db.Records, photoKey("msk", id))
	m.research.mu.Unlock()
	assert(t, "photo_lookup_not_supported", true)
	// A bogus/missing physical feature can never use the unsupported path.
	for _, city := range []string{"msk", "mytishchi", "bangkok"} {
		if h, status := m.AutomaticApproximateCandidate(city, "msk-osm-way-999"); status != "unavailable" || h.AutoApproximateEligible {
			t.Fatal(city, status, h)
		}
	}
}

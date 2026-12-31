package citymap

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

func TestMskDatedPhotoPins(t *testing.T) {
	now, _ := time.Parse(time.RFC3339, mskDatedPhotoCheckedAt)
	for _, pin := range mskDatedPhotoPins {
		req := ResearchRequest{City: "msk", ID: pin.ID, Address: pin.Address, Lat: pin.Lat, Lon: pin.Lon, Scope: "building", ExplicitPhoto: true, PhotoSourceURL: pin.SourceURL, PhotoSnapshot: mskDatedPhotoSnapshot, PhotoFootprintsSHA256: mskDatedPhotoPack}
		p := pin.Licensed(now)
		if !validLicensedPhoto(p) || !reviewedPhotoCurrent(req, p, now) || photoGenerationEligible(p) == nil || *photoGenerationEligible(p) {
			t.Fatal(p)
		}
		if reviewedPhotoCurrent(req, p, now.Add(31*24*time.Hour)) {
			t.Fatal("stale metadata accepted")
		}
		wrong := req
		wrong.PhotoFootprintsSHA256 = "wrong"
		if reviewedPhotoCurrent(wrong, p, now) {
			t.Fatal("wrong pack accepted")
		}
		wrong = req
		wrong.Address += " с2"
		if reviewedPhotoCurrent(wrong, p, now) {
			t.Fatal("wrong structure accepted")
		}
		bad := *p
		bad.CaptureDate = "2026-12-31"
		if validLicensedPhoto(&bad) {
			t.Fatal("changed date accepted")
		}
		bad = *p
		bad.SourceSHA256 = strings.Repeat("0", 64)
		if validLicensedPhoto(&bad) {
			t.Fatal("changed reviewed bytes accepted")
		}
	}
	if _, ok := FindMskDatedPhotoPin("msk-osm-way-40445939"); ok {
		t.Fatal("partial rank19 imported")
	}
}

func TestMskDatedPhotosActualPack(t *testing.T) {
	dir := os.Getenv("METRO_REAL_PACK_DIR")
	if dir == "" {
		t.Skip("actual packs not supplied")
	}
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	if m.metro["msk"] == nil {
		t.Skip("Moscow pack absent")
	}
	for _, pin := range mskDatedPhotoPins {
		checked, _ := time.Parse(time.RFC3339, pin.importCheckedAt())
		f, ok := m.Feature("msk", pin.ID)
		if !ok {
			t.Fatal(pin.ID)
		}
		raw := metroDetail("msk", f, m.metro["msk"].manifest.Snapshot)
		d, ok := m.attachMskDatedPhoto(raw, raw.House.(houses.House), checked)
		if !ok {
			t.Fatal("exact pack mismatch", pin.ID, f.Properties.Address, f.Properties.SourceURL, f.box, f.center)
		}
		h := d.House.(houses.House)
		if d.PhotoStatus != "ready" || h.Photo == nil || !h.Photo.DisplayOnly() || h.CanGenerateIllustration() || h.Photo.CaptureDate != pin.CaptureDate ||
			h.Photo.CurrentAppearanceVerified == nil || *h.Photo.CurrentAppearanceVerified || !strings.Contains(d.Sources[len(d.Sources)-1].Title, "актуальный вид не подтверждён") {
			t.Fatal(d)
		}
		if _, ok := m.attachMskDatedPhoto(raw, raw.House.(houses.House), checked.Add(31*24*time.Hour)); ok {
			t.Fatal("static import never expires")
		}
		req, why := m.photoIdentity(raw)
		if why != "" || !pin.Matches(req) {
			t.Fatal("explicit refresh not exact", why, req)
		}
		if time.Since(checked) < 30*24*time.Hour && time.Now().Add(time.Minute).After(checked) {
			looked, ok := m.Photo(h.ID())
			if !ok || looked.SourceSHA256 != pin.PreviewSHA256 {
				t.Fatal("direct known photo resolver failed", h.ID(), looked)
			}
			if got, ok := m.Detail("msk", pin.ID); !ok || got.PhotoStatus != "ready" {
				t.Fatal("detail projection failed", got)
			}
		}
		old := m.metro["msk"].manifest.FootprintsSHA256
		m.metro["msk"].manifest.FootprintsSHA256 = "wrong"
		if _, ok = m.attachMskDatedPhoto(raw, raw.House.(houses.House), checked); ok {
			t.Fatal("changed pack accepted")
		}
		m.metro["msk"].manifest.FootprintsSHA256 = old
	}
}

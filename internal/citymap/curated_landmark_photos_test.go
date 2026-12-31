package citymap

import (
	"github.com/steria-team/steria/internal/houses"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCuratedLandmarkActualPinnedSources(t *testing.T) {
	root := filepath.Join("..", "..", "map-data")
	dir := t.TempDir()
	assembleFreeMetroPacks(t, root, dir, "msk", "bangkok")
	nyc := unpackNYCTransport(t)
	if e := os.Symlink(filepath.Join(nyc, "nyc.pack"), filepath.Join(dir, "nyc.pack")); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"samui.geojson.gz", "samui-osm-enrichment.json"} {
		b, e := os.ReadFile(filepath.Join(root, name))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	m, e := Load(dir, nil, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	if e = m.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	if len(m.curatedLandmarkPins) != 0 {
		t.Fatal("implicit activation")
	}
	if e = m.EnableCuratedLandmarkPhotos(root); e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	counts := map[string]int{}
	for id, p := range m.curatedLandmarkPins {
		t.Run(id, func(t *testing.T) {
			d, ok := m.Detail(p.City, id)
			if !ok {
				t.Fatal("missing exact detail")
			}
			h, ok := d.House.(houses.House)
			if !ok || h.FeatureID != id {
				t.Fatal("wrong house")
			}
			h.Photo = nil
			d.House = h
			d, ok = m.attachCuratedLandmarkPhoto(d, h, now)
			if !ok || d.PhotoStatus != "ready" {
				t.Fatal("pin not projected")
			}
			h = d.House.(houses.House)
			ph := h.Photo
			if ph == nil || !ph.DisplayOnly() || ph.GenerationEligible == nil || *ph.GenerationEligible || ph.CurrentAppearanceVerified == nil || *ph.CurrentAppearanceVerified || ph.SourceBytes != p.Bytes || ph.SourceSHA256 != p.MediaSHA256 || ph.OriginalURL != p.OriginalURL || ph.Page != p.SourcePage || ph.SubjectID != id || ph.VisualScope == "" {
				t.Fatalf("unsafe projection %+v", ph)
			}
			if id == "nyc-oti-556382" && ph.CaptureDate != "" {
				t.Fatal("ambiguous NYPL date manufactured")
			}
			if _, ok = m.attachCuratedLandmarkPhoto(d, h, now); ok {
				t.Fatal("overwrote published")
			}
			h.Photo = nil
			h.FeatureID = "wrong"
			if _, ok = m.attachCuratedLandmarkPhoto(d, h, now); ok {
				t.Fatal("wrong building accepted")
			}
			h.FeatureID = id
			if _, ok = m.attachCuratedLandmarkPhoto(d, h, now.Add(31*24*time.Hour)); ok {
				t.Fatal("expired evidence accepted")
			}
			f, _ := m.Feature(p.City, id)
			changed := p
			changed.GeometrySHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			if m.curatedBinding(changed, f) {
				t.Fatal("wrong digest accepted")
			}
			counts[p.City]++
		})
	}
	for city, n := range map[string]int{"msk": 3, "bangkok": 5, "nyc": 6, "samui": 1} {
		if counts[city] != n {
			t.Fatalf("%s count %d", city, counts[city])
		}
	}
	other := t.TempDir()
	if e = os.WriteFile(filepath.Join(other, "curated-landmark-pins-v1.json"), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = m.EnableCuratedLandmarkPhotos(other); e == nil {
		t.Fatal("corrupt manifest loaded")
	}
}

package citymap

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	"path/filepath"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func TestMytishchiReviewedPhotosExactPack(t *testing.T) {
	dir := t.TempDir()
	makeLocalPack(t, dir, "улица Мира, 10", 1, 37.61, 55.75, mytishchiPhotoSnapshot)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: "../../map-data/mytishchi/mytishchi.geojson.gz", OutputDir: filepath.Join(dir, "mytishchi"), Snapshot: mytishchiPhotoSnapshot, Mytishchi: true}); e != nil {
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
	p0 := mytishchiPhotoPins[0]
	f0, _ := m.Feature("msk", p0.id)
	if p0.matchesFeature(nil) {
		t.Fatal("accepted nil footprint")
	}
	for _, mutate := range []func(*Feature){
		func(x *Feature) { x.ID = "bad" }, func(x *Feature) { x.Properties.DistrictID = "bad" }, func(x *Feature) { x.Properties.Source = "bad" }, func(x *Feature) { x.Properties.SourceURL = "bad" }, func(x *Feature) { x.Properties.Name = "bad" }, func(x *Feature) { x.Properties.Address = "bad" }, func(x *Feature) { x.Properties.SiteIdentity = &OSMIdentity{} }, func(x *Feature) { x.Properties.SiteScope = "site" }, func(x *Feature) { x.Geometry.Type = "Point" },
	} {
		x := *f0
		mutate(&x)
		if p0.matchesFeature(&x) {
			t.Fatal("accepted altered footprint")
		}
	}
	d0, ok := m.Detail("msk", p0.id)
	if !ok {
		t.Fatal("missing reviewed building")
	}
	h0 := d0.House.(houses.House)
	h0.Photo = nil
	base := m.metro["msk"]
	ext := base.mytishchi
	for _, mutate := range []func(*Detail, *houses.House){
		func(d *Detail, h *houses.House) { d.ID = "bad" }, func(d *Detail, h *houses.House) { d.City = "spb" }, func(d *Detail, h *houses.House) { d.DistrictID = "bad" }, func(d *Detail, h *houses.House) { h.CityID = "spb" }, func(d *Detail, h *houses.House) { h.DistrictID = "bad" }, func(d *Detail, h *houses.House) { h.FeatureID = "bad" }, func(d *Detail, h *houses.House) { h.Address = "bad" },
	} {
		d, h := d0, h0
		mutate(&d, &h)
		if _, ok = m.attachMytishchiReviewedPhoto(d, h); ok {
			t.Fatal("accepted altered building")
		}
	}
	base.mytishchi = nil
	if _, ok = m.attachMytishchiReviewedPhoto(d0, h0); ok {
		t.Fatal("accepted absent extension")
	}
	base.mytishchi = ext
	snapshot, sha := ext.manifest.Snapshot, ext.manifest.FootprintsSHA256
	ext.manifest.Snapshot = "bad"
	if _, ok = m.attachMytishchiReviewedPhoto(d0, h0); ok {
		t.Fatal("accepted altered snapshot")
	}
	ext.manifest.Snapshot = snapshot
	ext.manifest.FootprintsSHA256 = "bad"
	if _, ok = m.attachMytishchiReviewedPhoto(d0, h0); ok {
		t.Fatal("accepted altered pack")
	}
	ext.manifest.FootprintsSHA256 = sha
	count := ext.manifest.Count
	ext.manifest.Count = 0
	if _, ok = m.attachMytishchiReviewedPhoto(d0, h0); ok {
		t.Fatal("accepted absent footprint")
	}
	ext.manifest.Count = count
	for _, enabled := range []bool{false, true} {
		if enabled {
			if e = m.EnableFullResearch(t.TempDir(), 1, 1, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
				t.Error("network provider invoked")
				return ResearchResult{}, nil
			}); e != nil {
				t.Fatal(e)
			}
			m.research.photoBackfill = true
		}
		for _, p := range mytishchiPhotoPins {
			d, ok := m.Detail("msk", p.id)
			if !ok {
				t.Fatal(p.id)
			}
			h, ok := d.House.(houses.House)
			if !ok || h.Photo == nil {
				f, _ := m.Feature("msk", p.id)
				t.Fatalf("missing photo %s %+v feature=%+v digest=%s", p.id, d, f.Properties, freeGeometryDigest(f.Geometry))
			}
			ph := h.Photo
			if d.PhotoStatus != "ready" || ph.Page != p.page || ph.Author != p.author || ph.License != p.license || ph.LicenseURL != p.licenseURL || ph.OriginalURL != p.originalURL || ph.CaptureDate != p.captureDate || ph.VisualScope != p.visualScope || ph.CurrentAppearanceVerified == nil || *ph.CurrentAppearanceVerified || MytishchiReviewedPhotoVisualScope(h) != p.visualScope {
				t.Fatalf("wrong evidence: %+v", ph)
			}
			if got, ok := m.Photo(h.ID()); !ok || got.SubjectID != p.id {
				t.Fatal("unresolvable photo GET", p.id)
			}
			raw, e := MytishchiReviewedPhotoBytes(ph)
			if e != nil {
				t.Fatal(e)
			}
			conf, typ, e := image.DecodeConfig(bytes.NewReader(raw))
			if e != nil || typ != "jpeg" || conf.Width > 960 || conf.Height > 960 {
				t.Fatal(conf, typ, e)
			}
			if a, status := m.AutomaticApproximateCandidate("msk", p.id); status != "ready_photo" || a.AutoApproximateEligible {
				t.Fatal(p.id, status)
			}
			if d.PhotoSearchAvailable == nil || *d.PhotoSearchAvailable || *d.AutoPhotoAvailable || *d.YandexPhotoSearchAvailable {
				t.Fatal("new search enabled", p.id)
			}
			if _, ok := m.attachMytishchiReviewedPhoto(d, h); ok {
				t.Fatal("overwrote existing photo")
			}
			for _, mutate := range []func(*houses.Photo){func(x *houses.Photo) { x.ID = "bad" }, func(x *houses.Photo) { x.SubjectID = "bad" }, func(x *houses.Photo) { x.Usage = "" }, func(x *houses.Photo) { x.LocalAsset = "../bad" }, func(x *houses.Photo) { x.Source = "bad" }, func(x *houses.Photo) { x.OriginalURL = "bad" }, func(x *houses.Photo) { x.Page = "bad" }, func(x *houses.Photo) { x.SourceSHA1 = "bad" }, func(x *houses.Photo) { x.SourceSHA256 = "bad" }, func(x *houses.Photo) { x.SourceBytes++ }} {
				x := *ph
				mutate(&x)
				if _, e := MytishchiReviewedPhotoBytes(&x); e == nil {
					t.Fatal("accepted altered metadata")
				}
			}
		}
		if d, ok := m.Detail("msk", "msk-osm-way-1"); !ok || d.House.(houses.House).Photo != nil {
			t.Fatal("unrelated photo changed")
		}
	}
	if MytishchiReviewedPhotoVisualScope(houses.House{}) != "" {
		t.Fatal("scope leakage")
	}
	if _, e := MytishchiReviewedPhotoBytes(nil); e == nil {
		t.Fatal("accepted nil")
	}
	p := mytishchiPhotoPins[0]
	p.asset = "missing.jpg"
	if _, e := checkedMytishchiPhotoBytes(p); e == nil {
		t.Fatal("accepted missing")
	}
	p = mytishchiPhotoPins[0]
	p.previewBytes++
	if _, e := checkedMytishchiPhotoBytes(p); e == nil {
		t.Fatal("accepted wrong bytes")
	}
	p = mytishchiPhotoPins[0]
	p.previewSHA256 = "bad"
	if _, e := checkedMytishchiPhotoBytes(p); e == nil {
		t.Fatal("accepted wrong hash")
	}
	if _, ok := mytishchiPhotoFeatureByHouseID("unknown"); ok {
		t.Fatal("accepted unknown")
	}
}

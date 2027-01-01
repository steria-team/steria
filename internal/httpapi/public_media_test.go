package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixturePublicJPEG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if e := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func fixtureMediaRecord(t *testing.T, raw []byte, variant string) publicMediaRecord {
	t.Helper()
	h := houses.House{CityID: "msk", FeatureID: "msk-osm-way-123"}
	rec := publicMediaRecord{Variant: variant, ID: h.ID(), HouseID: h.ID(), City: h.CityID, FeatureID: h.FeatureID, SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Bytes: int64(len(raw)), ContentType: "image/jpeg", RightsStatus: "approved_public_display", RightsReference: "synthetic fixture approval only"}
	if variant == "photo" {
		rec.SourcePage = "https://commons.wikimedia.org/wiki/File:Synthetic_fixture.jpg"
		rec.Author = "Fixture Author"
		rec.License = "CC BY-SA 4.0"
		rec.LicenseURL = "https://creativecommons.org/licenses/by-sa/4.0/"
	}
	return rec
}
func writePublicManifest(t *testing.T, dir string, recs []publicMediaRecord) {
	t.Helper()
	b, e := json.Marshal(publicManifest{1, recs})
	if e != nil {
		t.Fatal(e)
	}
	writeFixture(t, dir, "manifest.json", string(b))
}
func TestPublicLocalMediaExactBytes(t *testing.T) {
	dir := t.TempDir()
	raw := fixturePublicJPEG(t)
	p := fixtureMediaRecord(t, raw, "photo")
	d := fixtureMediaRecord(t, raw, "classic")
	writeFixture(t, dir, p.localName(), string(raw))
	writePublicManifest(t, dir, []publicMediaRecord{p, d})
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_DIR", dir)
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_APPROVED", "false")
	if configuredPublicMedia(true) != nil {
		t.Fatal("rights gate off")
	}
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_APPROVED", "true")
	if configuredPublicMedia(false) != nil {
		t.Fatal("private mode")
	}
	m := configuredPublicMedia(true)
	if m == nil {
		t.Fatal("valid fixture manifest")
	}
	defer m.root.Close()
	h := houses.House{CityID: p.City, FeatureID: p.FeatureID}
	h.Photo = &houses.Photo{URL: houses.PhotoPath + p.ID, Page: p.SourcePage, Author: p.Author, License: p.License, LicenseURL: p.LicenseURL}
	m.lookup = func(rec publicMediaRecord) (houses.House, bool) { return h, true }

	if _, ok := m.matchHouse("photo", p.ID, h); !ok {
		t.Fatal("exact binding absent")
	}
	if _, ok := m.matchHouse("photo", p.ID, houses.House{CityID: "msk", FeatureID: "msk-osm-way-456"}); ok {
		t.Fatal("wrong house matched")
	}
	never := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("private proxy invoked") })
	app := publicReadOnlyHandler(never, never, nil, m)
	path := "/v1/photo/" + p.ID
	for _, tc := range []struct {
		method, path string
		headers      map[string]string
		code         int
		body         []byte
	}{
		{"GET", path, nil, 200, raw}, {"HEAD", path, nil, 200, nil}, {"GET", path, map[string]string{"Range": "bytes=0-3"}, 206, raw[:4]},
		{"GET", path, map[string]string{"Range": "bytes=999999-"}, 416, nil},
		{"GET", path, map[string]string{"Range": "bad"}, 416, nil},
		{"GET", path, map[string]string{"If-Match": "\"wrong\""}, 412, nil},
		{"GET", path, map[string]string{"If-None-Match": `"` + p.SHA256 + `"`}, 304, nil},
		{"GET", "/v1/illustration/" + d.ID + "?city=msk&feature_id=" + d.FeatureID, nil, 200, raw},
		{"GET", "/v1/illustration/" + d.ID + "?city=samui", nil, 404, nil},
		{"GET", "/v1/illustration/" + d.ID + "/beta", nil, 404, nil},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		for k, v := range tc.headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.code || tc.code < 400 && !bytes.Equal(w.Body.Bytes(), tc.body) || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s %s: %d %v", tc.method, tc.path, w.Code, w.Header())
		}
		if tc.path == path && tc.code == 200 && (!strings.Contains(w.Header().Get("Link"), p.SourcePage) || strings.Contains(w.Header().Get("Link"), p.RightsReference)) {
			t.Fatal(w.Header())
		}
	}
	h.Photo.Author = "mismatch"
	if w := request(app, "GET", path, ""); w.Code != 404 {
		t.Fatal("wrong live association served")
	}
	h.Photo.Author = p.Author
	m.lookup = nil
	if w := request(app, "GET", path, ""); w.Code != 404 {
		t.Fatal("missing catalog lookup")
	}
	m.lookup = func(rec publicMediaRecord) (houses.House, bool) { return h, false }
	if w := request(app, "GET", path, ""); w.Code != 404 {
		t.Fatal("missing live house")
	}
	m.lookup = func(rec publicMediaRecord) (houses.House, bool) { return h, true }
	altered := append([]byte(nil), raw...)
	altered[len(altered)-1] ^= 1
	writeFixture(t, dir, p.localName(), string(altered))
	if w := request(app, "GET", path, ""); w.Code != 404 {
		t.Fatal("changed bytes served")
	}
}
func TestPublicMediaRejectUnreviewed(t *testing.T) {
	raw := fixturePublicJPEG(t)
	valid := fixtureMediaRecord(t, raw, "photo")
	for _, tc := range []struct {
		name   string
		change func(*publicMediaRecord)
	}{
		{"no rights", func(r *publicMediaRecord) { r.RightsStatus = "unknown" }},
		{"no evidence", func(r *publicMediaRecord) { r.RightsReference = "" }},
		{"wrong binding", func(r *publicMediaRecord) { r.FeatureID = "msk-osm-way-456" }},
		{"wrong city", func(r *publicMediaRecord) { r.City = "spb" }},
		{"unknown city", func(r *publicMediaRecord) { r.City = "other" }},
		{"bad id", func(r *publicMediaRecord) { r.ID = "../evil" }},
		{"wrong hash", func(r *publicMediaRecord) { r.SHA256 = strings.Repeat("a", 64) }},
		{"wrong size", func(r *publicMediaRecord) { r.Bytes++ }},
		{"wrong type", func(r *publicMediaRecord) { r.ContentType = "image/png" }},
		{"missing credit", func(r *publicMediaRecord) { r.Author = "" }},
		{"unapproved source", func(r *publicMediaRecord) { r.SourcePage = "https://example.org/image" }},
		{"unapproved license", func(r *publicMediaRecord) { r.License = "CC BY-NC 4.0" }},
		{"wrong license url", func(r *publicMediaRecord) { r.LicenseURL = "https://example.org/" }},
		{"wrong variant", func(r *publicMediaRecord) { r.Variant = "story" }},
		{"drawing with photo metadata", func(r *publicMediaRecord) { r.Variant = "beta" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFixture(t, dir, valid.localName(), string(raw))
			r := valid
			tc.change(&r)
			writePublicManifest(t, dir, []publicMediaRecord{r})
			if m, e := loadPublicMedia(dir); e == nil || m != nil {
				t.Fatal("invalid manifest accepted")
			}
		})
	}
	dir := t.TempDir()
	writePublicManifest(t, dir, []publicMediaRecord{valid})
	if m, e := loadPublicMedia(dir); m != nil || e == nil {
		t.Fatal("cold file")
	}
	other := t.TempDir()
	path := writeFixture(t, other, valid.localName(), string(raw))
	if e := os.Symlink(path, filepath.Join(dir, valid.localName())); e != nil {
		t.Fatal(e)
	}
	if m, e := loadPublicMedia(dir); m != nil || e == nil {
		t.Fatal("escaping symlink")
	}
	dir = t.TempDir()
	writeFixture(t, dir, valid.localName(), string(raw))
	writePublicManifest(t, dir, []publicMediaRecord{valid, valid})
	if m, e := loadPublicMedia(dir); m != nil || e == nil {
		t.Fatal("duplicate approval")
	}
	for _, s := range []string{`{"version":2,"records":[]}`, `{"version":1,"records":[],"unknown":1}`, `{"version":1}`, `{"version":1,"records":[]} {}`} {
		writeFixture(t, dir, "manifest.json", s)
		if m, e := loadPublicMedia(dir); m != nil || e == nil {
			t.Fatal("bad schema")
		}
	}
	for _, tc := range []struct {
		license, link string
		ok            bool
	}{{"CC0", "https://creativecommons.org/publicdomain/zero/1.0/", true}, {"Public domain", "https://creativecommons.org/publicdomain/mark/1.0/", true}, {"CC BY 3.0", "https://creativecommons.org/licenses/by/3.0/", true}, {"CC BY 9.0", "https://creativecommons.org/licenses/by/9.0/", false}, {"CC", "", false}} {
		if publicPhotoLicense(tc.license, tc.link) != tc.ok {
			t.Fatal(tc)
		}
	}
}

func TestPublicMediaColdConfigAndLegacyBinding(t *testing.T) {
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_APPROVED", "true")
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_DIR", "")
	if configuredPublicMedia(true) != nil {
		t.Fatal("missing dir")
	}
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_DIR", filepath.Join(t.TempDir(), "missing"))
	if configuredPublicMedia(true) != nil {
		t.Fatal("invalid dir")
	}
	raw := fixturePublicJPEG(t)
	rec := fixtureMediaRecord(t, raw, "photo")
	h := houses.House{Address: "Fixture Address 1", Name: "Fixture legacy photo"}
	rec.City = "spb"
	rec.FeatureID = ""
	rec.HouseID = h.ID()
	rec.ID = "0123456789abcdef"
	if !validPublicMediaRecord(rec) {
		t.Fatal("legacy exact binding")
	}
	bad := rec
	bad.ID = "msk-0123456789abcdef"
	if validPublicMediaRecord(bad) {
		t.Fatal("wrong legacy media ID")
	}
	bad = fixtureMediaRecord(t, raw, "photo")
	bad.ID = "msk-0123456789abcdef"
	if validPublicMediaRecord(bad) {
		t.Fatal("wrong map house binding")
	}
	dir := t.TempDir()
	if m, e := loadPublicMedia(dir); e == nil || m != nil {
		t.Fatal("missing manifest")
	}
	writeFixture(t, dir, "manifest.json", strings.Repeat(" ", publicManifestMaxBytes+1))
	if m, e := loadPublicMedia(dir); e == nil || m != nil {
		t.Fatal("oversize manifest")
	}
	writeFixture(t, dir, rec.localName(), string(raw))
	writePublicManifest(t, dir, []publicMediaRecord{rec})
	m, e := loadPublicMedia(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer m.root.Close()
	h.Photo = &houses.Photo{URL: houses.PhotoPath + rec.ID, Page: rec.SourcePage, Author: rec.Author, License: rec.License}
	if !publicMediaMatchesHouse(rec, h) || publicMediaMatchesHouse(rec, houses.House{Address: "Other building"}) {
		t.Fatal("legacy direct live binding")
	}
	if _, ok := m.matchHouse("photo", rec.ID, h); !ok {
		t.Fatal("legacy exact identity")
	}
	if _, ok := (*publicMedia)(nil).matchHouse("photo", rec.ID, h); ok {
		t.Fatal("nil manifest")
	}
	invalid := []byte(strings.Repeat("x", len(raw)))
	writeFixture(t, dir, rec.localName(), string(invalid))
	if _, _, e := readPublicMedia(m.root, rec); e == nil {
		t.Fatal("invalid JPEG bytes")
	}
}

func TestPublicMediaProductionConstructorLiveLookup(t *testing.T) {
	raw := fixturePublicJPEG(t)
	makeRecord := func(feature string) publicMediaRecord {
		rec := fixtureMediaRecord(t, raw, "classic")
		rec.FeatureID = feature
		rec.HouseID = houses.House{CityID: "msk", FeatureID: feature}.ID()
		rec.ID = rec.HouseID
		return rec
	}
	existing, missing := makeRecord("msk-osm-way-1"), makeRecord("msk-osm-way-123")
	legacy := fixtureMediaRecord(t, raw, "classic")
	legacy.City = "spb"
	legacy.FeatureID = ""
	legacy.HouseID = houses.House{Address: "Synthetic Legacy Fixture"}.ID()
	legacy.ID = legacy.HouseID
	dir := t.TempDir()
	writeFixture(t, dir, existing.localName(), string(raw))
	writePublicManifest(t, dir, []publicMediaRecord{existing, missing, legacy})
	m, e := loadPublicMedia(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer m.root.Close()
	app := newAPIMode(nil, nil, nil, nil, "", localVisitors(t), true, true, m)
	for _, rec := range []publicMediaRecord{existing, legacy} {
		if w := request(app, "GET", "/v1/illustration/"+rec.ID, ""); w.Code != 404 {
			t.Fatal("missing live catalog", w.Code)
		}
	}
	pack := metroPacks(t)
	maps, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer maps.Close()
	if e = maps.EnableMetropolises(pack); e != nil {
		t.Fatal(e)
	}
	app = newAPIMode(nil, nil, nil, nil, "", localVisitors(t), true, true, m, maps)
	if w := request(app, "GET", "/v1/illustration/"+existing.ID, ""); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), raw) {
		t.Fatal("exact synthetic map lookup", w.Code)
	}
	if w := request(app, "GET", "/v1/illustration/"+missing.ID, ""); w.Code != 404 {
		t.Fatal("missing map identity", w.Code)
	}
}

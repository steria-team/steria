package httpapi

import (
	"container/list"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/mediaaudit"
)

func inventoryApp(t *testing.T, inv mediaInventory) (http.Handler, string, string) {
	t.Helper()
	s := localVisitors(t)
	owner, guest := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	mux := http.NewServeMux()
	addMediaInventory(mux, s, inv)
	return mux, owner, guest
}
func inventoryRead(t *testing.T, app http.Handler, token, kind, params string) inventoryResponse {
	t.Helper()
	w := sessionRequest(app, "GET", inventoryPath+"?kind="+kind+params, token)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || !strings.Contains(w.Header().Get("Vary"), "Authorization") {
		t.Fatal("cache isolation", w.Header())
	}
	return readAPIResponse[inventoryResponse](t, w, 200)
}
func TestMediaInventoryOwnerOnlyInAllModes(t *testing.T) {
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_DIR", "")
	s := localVisitors(t)
	owner, guest := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	for _, flags := range [][2]bool{{false, false}, {true, false}, {true, true}} {
		app := newAPIMode(nil, nil, nil, nil, "", s, flags[0], flags[1], nil)
		path := inventoryPath + "?kind=generated"
		if w := request(app, "GET", path, ""); w.Code != 401 {
			t.Fatal(flags, w.Code)
		}
		if w := sessionRequest(app, "GET", path, guest); w.Code != 403 {
			t.Fatal(flags, w.Code)
		}
		if w := sessionRequest(app, "GET", path, "malformed"); w.Code != 401 {
			t.Fatal(flags, w.Code)
		}
		r := inventoryRead(t, app, owner, "generated", "")
		if r.ScanState != "unavailable" || r.ManifestState != "not_configured" || r.ManifestActive || len(r.Items) != 0 {
			t.Fatal(r)
		}
		if w := sessionRequest(app, "POST", path, owner); w.Code == 200 {
			t.Fatal("POST inventory allowed")
		}
	}
	app, owner, _ := inventoryApp(t, mediaInventory{})
	for _, q := range []string{"", "?kind=unsupported", "?kind=memory&kind=curated", "?kind=memory&path=../../", "?kind=memory&offset=-1", "?kind=memory&offset=5001", "?kind=memory&offset=bad", "?kind=memory&limit=0", "?kind=memory&limit=21", "?kind=memory&session_token=secret", "?kind=memory&limit=bad"} {
		if w := sessionRequest(app, "GET", inventoryPath+q, owner); w.Code != 400 {
			t.Fatal(q, w.Code, w.Body)
		}
	}
	if w := sessionRequest(app, "HEAD", inventoryPath+"?kind=memory", owner); w.Code != 200 || w.Body.Len() != 0 {
		t.Fatal("HEAD", w.Code, w.Body)
	}
	r := httptest.NewRequest("GET", inventoryPath+"?kind=memory", nil)
	r.Header.Add("Authorization", "Bearer "+owner)
	r.Header.Add("Authorization", "Bearer "+owner)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("duplicate authorization", w.Code)
	}
	r = httptest.NewRequest("GET", inventoryPath+"?kind=memory", nil)
	r.Header.Set("Authorization", "Bearer "+owner)
	r.Header.Set("X-HTTP-Method-Override", "POST")
	w = httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal("method override", w.Code)
	}
}
func TestMediaInventoryMemoryCacheOnlyExactBinding(t *testing.T) {
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_DIR", "")
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	h, ok := idx.Find("Невский 28")
	if !ok || h.Photo == nil {
		t.Fatal("compiled catalog fixture missing")
	}
	key := photoCacheKey(h.Photo)
	raw := fixturePublicJPEG(t)
	proxy := newPhotoProxy(func(string) (*houses.Photo, bool) { t.Fatal("normal cache lookup called"); return nil, false })
	proxy.recent = list.New()
	proxy.files[key] = proxy.recent.PushFront(&photoFile{id: key, contentType: "image/jpeg", body: raw})
	proxy.files["private-secret"] = proxy.recent.PushFront(&photoFile{id: "private-secret", contentType: "image/jpeg", body: raw})
	proxy.files["0123456789abcdef"] = proxy.recent.PushFront(&photoFile{id: "wrong", contentType: "image/jpeg", body: raw})
	proxy.files["1234567890abcdef"] = proxy.recent.PushFront(&photoFile{id: "1234567890abcdef", contentType: "image/jpeg", body: raw})
	before := proxy.recent.Front()
	inv := mediaInventory{legacy: idx, photos: proxy}
	app, owner, _ := inventoryApp(t, inv)
	r := inventoryRead(t, app, owner, "memory", "&limit=20")
	if r.TotalCandidates != 4 || len(r.Items) != 1 || r.SkippedPage != 3 || r.SkippedReasons["invalid_cache_identity"] != 2 || r.SkippedReasons["cache_binding_unresolved"] != 1 || proxy.recent.Front() != before || len(proxy.loading) != 0 {
		t.Fatal(r)
	}
	item := r.Items[0]
	if item.MediaID != h.Photo.ID || item.Bytes.State != "present" || item.Bytes.SHA256 == "" || item.Bytes.Size != int64(len(raw)) || len(item.Bindings) == 0 {
		t.Fatal(item)
	}
	found := false
	for _, v := range item.Bindings {
		if v.HouseID == h.ID() {
			found = true
			if v.SourcePage != h.Photo.Page || v.Author != h.Photo.Author || v.RightsState != "metadata_only_unapproved" || v.ManifestMatch != "not_configured" {
				t.Fatal(v)
			}
		}
	}
	if !found {
		t.Fatal("exact house not listed")
	}
	body := mustPublicJSON(t, r)
	for _, bad := range []string{"private-secret", h.Photo.Source, "image_bytes", "prompt", "trace"} {
		if strings.Contains(body, bad) {
			t.Fatal("private field leaked", bad)
		}
	}
	// Empty offset page distinguished from unavailable.
	if next := inventoryRead(t, app, owner, "memory", "&offset=5000"); next.TotalCandidates != 4 || len(next.Items) != 0 || next.NextOffset != nil {
		t.Fatal(next)
	}
}
func TestMediaInventoryGeneratedAndManifestNoMutation(t *testing.T) {
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	h, ok := idx.Find("Невский 28")
	if !ok {
		t.Fatal("known house")
	}
	dir := t.TempDir()
	manifestDir := t.TempDir()
	fixture := fixturePublicJPEG(t)
	spbID := h.ID()
	name := spbID + ".v2.jpg"
	writeFixture(t, dir, name, string(fixture))
	writeFixture(t, dir, spbID+".v2.json", `{"address":`+jsonAddress(t, h.Address)+`,"prompt":"private-secret-prompt","facts":{"photos":2,"sources":["https://commons.wikimedia.org/wiki/File:Fixture.jpg","https://private.local/secret","https://example.org/record?token=secret"]}}`)
	writeFixture(t, dir, spbID+".beta.v1.jpg", string(fixture))
	writeFixture(t, dir, spbID+".beta.v1.json", `{"address":`+jsonAddress(t, h.Address)+`,"facts":{},"night_reserved":true,"prompt":"private-night"}`)
	writeFixture(t, dir, spbID+".geometry.v1.jpg", string(fixture))
	writeFixture(t, dir, spbID+".v0.jpg", string(fixture))
	writeFixture(t, dir, "aaaaaaaaaaaaaaaa.v2.jpg", string(fixture))
	mapPack := metroPacks(t)
	m, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(mapPack); e != nil {
		t.Fatal(e)
	}
	mapHouse := houses.House{CityID: "msk", FeatureID: "msk-osm-way-1"}
	mapID := mapHouse.ID()
	writeFixture(t, dir, mapID+".approx.v1.jpg", string(fixture))
	writeFixture(t, dir, mapID+".approx.v1.json", `{"address":"Fixture","approximate":true,"approximate_city":"msk","approximate_feature":"msk-osm-way-1","facts":{"photos":0},"prompt":"hidden"}`)
	// Exact approved synthetic generated record; test only, never real publication.
	rec := fixtureMediaRecord(t, fixture, "classic")
	rec.ID = spbID
	rec.HouseID = spbID
	rec.City = "spb"
	rec.FeatureID = ""
	writeFixture(t, manifestDir, rec.localName(), string(fixture))
	unresolved := fixtureMediaRecord(t, fixture, "beta")
	writePublicManifest(t, manifestDir, []publicMediaRecord{rec, unresolved})
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_DIR", manifestDir)
	app, owner, _ := inventoryApp(t, mediaInventory{legacy: idx, maps: m, drawingDir: dir})
	r := inventoryRead(t, app, owner, "generated", "&limit=20")
	if r.TotalCandidates != 4 || len(r.Items) != 2 || r.SkippedReasons["excluded_experiment"] != 1 || r.SkippedReasons["generated_provenance_unavailable"] != 1 || r.ManifestState != "metadata_valid" || r.ManifestActive {
		t.Fatal(r)
	}
	for _, item := range r.Items {
		if item.Bytes.State != "present" || item.Bytes.SHA256 == "" || len(item.Bindings) != 1 {
			t.Fatal(item)
		}
		b := item.Bindings[0]
		if item.MediaID == spbID {
			if b.ManifestMatch != "metadata_and_bytes_match" || item.PhotoInputs == nil || *item.PhotoInputs != 2 || len(item.PublicSourcePages) != 1 || item.PublicSourcePages[0] != "https://commons.wikimedia.org/wiki/File:Fixture.jpg" {
				t.Fatal(item)
			}
		} else if item.MediaID != mapID || b.FeatureID != mapHouse.FeatureID || b.RightsState != "unreviewed_generated" {
			t.Fatal(item)
		}
	}
	body := mustPublicJSON(t, r)
	for _, bad := range []string{"private-secret", "private-night", "private.local", "token=secret", "hidden", dir, manifestDir} {
		if strings.Contains(body, bad) {
			t.Fatal("private leaked", bad)
		}
	}
	page := inventoryRead(t, app, owner, "manifest", "&limit=1")
	if page.TotalCandidates != 2 || page.NextOffset == nil || *page.NextOffset != 1 || len(page.Items) != 1 {
		t.Fatal(page)
	}
	full := inventoryRead(t, app, owner, "manifest", "&limit=20")
	if len(full.Items) != 2 {
		t.Fatal(full)
	}
	found := map[string]string{}
	for _, x := range full.Items {
		found[x.MediaID] = x.Bindings[0].ManifestMatch
	}
	if found[spbID] != "metadata_and_bytes_match" || found[unresolved.ID] != "current_binding_unresolved" {
		t.Fatal(found)
	}
	// Same existing file changed locally in synthetic fixture, audit reports mismatch.
	writeFixture(t, manifestDir, rec.localName(), string(append(append([]byte{}, fixture...), byte(1))))
	full = inventoryRead(t, app, owner, "manifest", "&limit=20")
	for _, x := range full.Items {
		if x.MediaID == spbID && x.Bytes.State != "approved_hash_mismatch" {
			t.Fatal(x)
		}
	}
	// No unrelated files added or altered by inventory; compare known bytes.
	actual, e := os.ReadFile(filepath.Join(dir, name))
	if e != nil || string(actual) != string(fixture) {
		t.Fatal("file mutated", e)
	}
}
func TestMediaInventoryManifestMetadataValidation(t *testing.T) {
	if m := readInventoryManifest(""); m.state != "not_configured" {
		t.Fatal(m.state)
	}
	if m := readInventoryManifest(t.TempDir() + "/missing"); m.state != "unavailable" {
		t.Fatal(m.state)
	}
	d := t.TempDir()
	m := readInventoryManifest(d)
	if m.state != "missing_manifest" {
		t.Fatal(m.state)
	}
	m.root.Close()
	raw := fixturePublicJPEG(t)
	p := fixtureMediaRecord(t, raw, "photo")
	for _, v := range []string{`{"version":2,"records":[]}`, `{"version":1,"records":[],"extra":true}`, `{"version":1}`, `{"version":1,"records":[]} {}`} {
		writeFixture(t, d, "manifest.json", v)
		m = readInventoryManifest(d)
		if m.state != "invalid_manifest" {
			t.Fatal(v, m.state)
		}
		m.root.Close()
	}
	invalid := p
	invalid.RightsStatus = "unknown"
	writePublicManifest(t, d, []publicMediaRecord{invalid})
	m = readInventoryManifest(d)
	if m.state != "invalid_manifest" {
		t.Fatal(m.state)
	}
	m.root.Close()
	writePublicManifest(t, d, []publicMediaRecord{p, p})
	m = readInventoryManifest(d)
	if m.state != "invalid_manifest" {
		t.Fatal(m.state)
	}
	m.root.Close()
	// Valid identity metadata without bytes is not an approval to publish.
	writePublicManifest(t, d, []publicMediaRecord{p})
	m = readInventoryManifest(d)
	defer m.root.Close()
	if m.state != "metadata_valid" || m.matchesLoaded(nil) {
		t.Fatal(m.state)
	}
	h := houses.House{CityID: p.City, FeatureID: p.FeatureID, Photo: &houses.Photo{URL: houses.PhotoPath + p.ID, Page: p.SourcePage, Author: p.Author, License: p.License, LicenseURL: p.LicenseURL}}
	b := mediaaudit.Bytes{State: "missing"}
	if x := m.match("photo", p.ID, h, b); x != "bytes_unavailable" {
		t.Fatal(x)
	}
	b = mediaaudit.Memory(raw, "image/jpeg")
	if x := m.match("photo", p.ID, h, b); x != "metadata_and_bytes_match" {
		t.Fatal(x)
	}
	h.Photo.Author = "wrong"
	if x := m.match("photo", p.ID, h, b); x != "binding_or_credit_mismatch" {
		t.Fatal(x)
	}
	h.Photo.Author = p.Author
	b.SHA256 = strings.Repeat("0", 64)
	if x := m.match("photo", p.ID, h, b); x != "hash_size_type_mismatch" {
		t.Fatal(x)
	}
	writeFixture(t, d, p.localName(), string(raw))
	active, e := loadPublicMedia(d)
	if e != nil {
		t.Fatal(e)
	}
	defer active.root.Close()
	if !m.matchesLoaded(active) {
		t.Fatal("loaded manifest mismatch")
	}
	writePublicManifest(t, d, []publicMediaRecord{})
	changed := readInventoryManifest(d)
	defer changed.root.Close()
	if changed.matchesLoaded(active) {
		t.Fatal("config not equal to loaded")
	}
}
func TestMediaInventoryCuratedActualMetadataNoFetch(t *testing.T) {
	dir := os.Getenv("METRO_REAL_PACK_DIR")
	if dir == "" {
		t.Skip("actual pinned metadata optional")
	}
	m, e := citymap.Load(dir, nil)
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
	cache := t.TempDir()
	ids := m.InventoryCuratedIDs()
	if len(ids) != 15 {
		t.Fatal(ids)
	}
	// Synthetic wrong bytes at a known hash path must not be treated as reviewed;
	// no actual image is fetched, present or disclosed.
	for _, ref := range m.InventoryPhotoBindings(ids[0]) {
		if ref.Provenance == "curated_reviewed_reference" {
			writeFixture(t, cache, ref.House.Photo.SourceSHA256+".jpg", string(fixturePublicJPEG(t)))
			break
		}
	}
	proxy := newPhotoProxy(func(string) (*houses.Photo, bool) { t.Fatal("unexpected upstream lookup"); return nil, false })
	proxy.curatedDir = cache
	app, owner, _ := inventoryApp(t, mediaInventory{maps: m, photos: proxy})
	r := inventoryRead(t, app, owner, "curated", "&limit=20")
	if r.TotalCandidates != 15 || len(r.Items) != 15 {
		t.Fatal(r)
	}
	missing, mismatch := 0, 0
	for _, x := range r.Items {
		switch x.Bytes.State {
		case "missing":
			missing++
		case "reviewed_hash_mismatch":
			mismatch++
		}
		if len(x.Bindings) != 1 || x.Bindings[0].ExpectedSHA256 == "" || x.Bindings[0].RightsState != "metadata_only_unapproved" {
			t.Fatal(x)
		}
	}
	if missing != 14 || mismatch != 1 {
		t.Fatal(missing, mismatch)
	}
	// Existing map cache body, exact known stored key, wrong synthetic hash.
	selected := m.InventoryPhotoBindings(ids[0])[0]
	for _, ref := range m.InventoryPhotoBindings(ids[0]) {
		if ref.Provenance == "curated_reviewed_reference" {
			selected = ref
			break
		}
	}
	key := photoCacheKey(selected.House.Photo)
	proxy.files[key] = proxy.recent.PushFront(&photoFile{id: key, contentType: "image/jpeg", body: fixturePublicJPEG(t)})
	v := inventoryRead(t, app, owner, "memory", "")
	if len(v.Items) != 1 || v.Items[0].Bytes.State != "reviewed_hash_mismatch" {
		t.Fatal(v)
	}
	cacheless, authToken, _ := inventoryApp(t, mediaInventory{maps: m})
	v = inventoryRead(t, cacheless, authToken, "curated", "&limit=1")
	if v.ScanState != "cache_unavailable" || len(v.Items) != 1 || v.Items[0].Bytes.State != "unavailable" {
		t.Fatal(v)
	}
	// Exact map manifest binding from existing reviewed metadata and deliberately
	// synthetic wrong bytes. Metadata/rights alone must never approve these bytes.
	manifestDir := t.TempDir()
	// Only exact canonical stored license URL forms accepted by current public
	// policy. Other references remain inventory candidates, not approvals.
	for _, id := range ids {
		for _, ref := range m.InventoryPhotoBindings(id) {
			if ref.Provenance == "curated_reviewed_reference" && publicPhotoLicense(ref.House.Photo.License, ref.House.Photo.LicenseURL) {
				selected = ref
				break
			}
		}
		if publicPhotoLicense(selected.House.Photo.License, selected.House.Photo.LicenseURL) {
			break
		}
	}
	p := selected.House.Photo
	rec := fixtureMediaRecord(t, fixturePublicJPEG(t), "photo")
	rec.ID = selected.House.ID()
	rec.HouseID = rec.ID
	rec.City = selected.House.CityID
	rec.FeatureID = selected.House.FeatureID
	rec.SourcePage = p.Page
	rec.Author = p.Author
	rec.License = p.License
	rec.LicenseURL = p.LicenseURL
	if !validPublicMediaRecord(rec) {
		t.Fatal("review fixture license form")
	}
	writePublicManifest(t, manifestDir, []publicMediaRecord{rec})
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_DIR", manifestDir)
	v = inventoryRead(t, app, owner, "manifest", "")
	if len(v.Items) != 1 || v.Items[0].Bindings[0].ManifestMatch != "bytes_unavailable" {
		t.Fatal(v)
	}
	// Stored map classic drawing recognized by already indexed exact identity;
	// deliberately no underlying real photo or drawing bytes are used.
	draw := t.TempDir()
	writeFixture(t, draw, rec.ID+".v2.jpg", string(fixturePublicJPEG(t)))
	writeFixture(t, draw, rec.ID+".v2.json", `{"address":`+jsonAddress(t, selected.House.Address)+`,"facts":{}}`)
	drawApp, drawOwner, _ := inventoryApp(t, mediaInventory{maps: m, drawingDir: draw})
	v = inventoryRead(t, drawApp, drawOwner, "generated", "")
	if len(v.Items) != 1 || v.Items[0].Bindings[0].HouseID != rec.ID || v.Items[0].Bindings[0].Association != "stored_binding_current_unresolved" {
		t.Fatal(v)
	}
	writeFixture(t, draw, rec.ID+".approx.v1.jpg", string(fixturePublicJPEG(t)))
	writeFixture(t, draw, rec.ID+".approx.v1.json", `{"address":"adjacent","approximate":true,"approximate_city":"`+rec.City+`","approximate_feature":"`+rec.FeatureID+`-neighbor","facts":{}}`)
	v = inventoryRead(t, drawApp, drawOwner, "generated", "")
	if len(v.Items) != 1 || v.SkippedReasons["generated_binding_unresolved"] != 1 {
		t.Fatal(v)
	}
	if selected.House.Address != "" {
		writeFixture(t, draw, rec.ID+".v2.json", `{"address":"wrong neighboring address","facts":{}}`)
		v = inventoryRead(t, drawApp, drawOwner, "generated", "")
		if len(v.Items) != 0 || v.SkippedReasons["generated_binding_unresolved"] != 2 {
			t.Fatal(v)
		}
	}
}

func TestMediaInventoryUnavailableBoundariesAndLicenseMetadata(t *testing.T) {
	m := inventoryManifest{state: "not_configured"}
	v := inventoryResponse{Limit: 20}
	(mediaInventory{}).curated(&v, m)
	if v.ScanState != "unavailable" {
		t.Fatal(v.ScanState)
	}
	(mediaInventory{}).manifest(&v, m)
	if v.ScanState != "not_configured" {
		t.Fatal(v.ScanState)
	}
	mp, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer mp.Close()
	(mediaInventory{maps: mp}).curated(&v, m)
	if v.ScanState != "curated_references_unavailable" {
		t.Fatal(v.ScanState)
	}
	(mediaInventory{drawingDir: t.TempDir() + "/missing"}).generated(&v, m)
	if v.ScanState != "unavailable" {
		t.Fatal(v.ScanState)
	}
	proxy := newPhotoProxy(nil)
	for i := 0; i <= mediaaudit.MaxScan; i++ {
		proxy.files[strconv.Itoa(i)] = nil
	}
	(mediaInventory{photos: proxy}).memory(&v, m)
	if v.ScanState != "scan_limit" {
		t.Fatal(v.ScanState)
	}
	proxy = newPhotoProxy(nil)
	proxy.files["1234567890123456"] = list.New().PushFront(&photoFile{id: "1234567890123456", body: fixturePublicJPEG(t), contentType: "image/jpeg"})
	(mediaInventory{photos: proxy}).memory(&v, m)
	if v.ScanState != "legacy_bindings_unavailable" {
		t.Fatal(v.ScanState)
	}
	for _, x := range []struct{ label, stored, url, origin string }{
		{"CC0", "", "https://creativecommons.org/publicdomain/zero/1.0/", "derived_from_label"},
		{"Public domain", "", "https://creativecommons.org/publicdomain/mark/1.0/", "derived_from_label"},
		{"CC BY 4.0", "", "https://creativecommons.org/licenses/by/4.0/", "derived_from_label"},
		{"FAL", "", "", ""},
		{"CC BY 4.0", "https://creativecommons.org/licenses/by/4.0/", "https://creativecommons.org/licenses/by/4.0/", "stored"},
	} {
		if u, o := inventoryLicenseLink(x.label, x.stored); u != x.url || o != x.origin {
			t.Fatal(x, u, o)
		}
	}
	for _, x := range []struct{ label, url, state string }{
		{"CC BY 4.0", "", "stored_url_missing"}, {"CC BY 4.0", "https://creativecommons.org/licenses/by/4.0/", "canonical_supported"}, {"CC BY 4.0", "https://creativecommons.org/licenses/by/4.0", "canonical_equivalent_unaccepted"}, {"FAL", "https://example.org/", "unsupported_or_unconfirmed"},
	} {
		if got := inventoryLicenseForm(x.label, x.url); got != x.state {
			t.Fatal(x, got)
		}
	}
	if inventoryHash(strings.Repeat("Z", 64), 64) != "" {
		t.Fatal("invalid hex")
	}
}

func TestMediaInventoryGeneratedBadRecordsAndMedia(t *testing.T) {
	d := t.TempDir()
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	h, ok := idx.Find("Невский 28")
	if !ok {
		t.Fatal("fixture")
	}
	base := h.ID()
	raw := fixturePublicJPEG(t)
	writeFixture(t, d, base+".v2.jpg", string([]byte{137, 80, 78, 71, 13, 10, 26, 10, 0}))
	writeFixture(t, d, base+".v2.json", `{"address":`+jsonAddress(t, h.Address)+`,"facts":{"photos":0}}`)
	writeFixture(t, d, base+".beta.v1.jpg", string(raw))
	writeFixture(t, d, base+".beta.v1.json", `{`)
	writeFixture(t, d, "aaaaaaaaaaaaaaaa.v2.jpg", string(raw))
	writeFixture(t, d, "aaaaaaaaaaaaaaaa.v2.json", `{"address":`+jsonAddress(t, h.Address)+`,"facts":{"photos":0}}`)
	writeFixture(t, d, "bbbbbbbbbbbbbbbb.v2.jpg", string(raw))
	writeFixture(t, d, "bbbbbbbbbbbbbbbb.v2.json", strings.Repeat(" ", 65537))
	writeFixture(t, d, "cccccccccccccccc.v2.jpg", string(raw))
	if e := os.Symlink(filepath.Join(d, base+".v2.json"), filepath.Join(d, "cccccccccccccccc.v2.json")); e != nil {
		t.Fatal(e)
	}
	app, owner, _ := inventoryApp(t, mediaInventory{legacy: idx, drawingDir: d})
	v := inventoryRead(t, app, owner, "generated", "&limit=20")
	if len(v.Items) != 1 || v.Items[0].Bytes.State != "invalid_type" || v.SkippedReasons["generated_provenance_unavailable"] != 3 || v.SkippedReasons["generated_binding_unresolved"] != 1 {
		t.Fatal(v)
	}
}

func TestMediaInventoryGeneratedDeclaredIdentityNeverFallsBack(t *testing.T) {
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	h, ok := idx.Find("Невский 28")
	if !ok {
		t.Fatal("fixture")
	}
	d := t.TempDir()
	base := h.ID()
	raw := fixturePublicJPEG(t)
	writeFixture(t, d, base+".v2.jpg", string(raw))
	writeFixture(t, d, base+".v2.json", `{"address":`+jsonAddress(t, h.Address)+`,"facts":{},"approximate_city":"msk","approximate_feature":"msk-osm-way-1"}`)
	writeFixture(t, d, base+".beta.v1.jpg", string(raw))
	writeFixture(t, d, base+".beta.v1.json", `{"address":`+jsonAddress(t, h.Address)+`,"facts":{},"approximate_city":"spb"}`)
	writeFixture(t, d, base+".approx.v1.jpg", string(raw))
	writeFixture(t, d, base+".approx.v1.json", `{"address":`+jsonAddress(t, h.Address)+`,"facts":{},"approximate":true,"approximate_city":"spb","approximate_feature":"`+base+`"}`)
	app, owner, _ := inventoryApp(t, mediaInventory{legacy: idx, drawingDir: d})
	v := inventoryRead(t, app, owner, "generated", "&limit=20")
	if len(v.Items) != 1 || v.Items[0].Variant != "approximate" || v.SkippedReasons["generated_binding_unresolved"] != 2 {
		t.Fatal(v)
	}
	writeFixture(t, d, base+".approx.v1.json", `null`)
	v = inventoryRead(t, app, owner, "generated", "&limit=20")
	if len(v.Items) != 0 || v.SkippedReasons["generated_provenance_unavailable"] != 1 {
		t.Fatal(v)
	}
}

func jsonAddress(t *testing.T, a string) string {
	t.Helper()
	b, e := json.Marshal(a)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

func TestMediaInventoryManifestRejectLimitsAndConflictingRoute(t *testing.T) {
	d := t.TempDir()
	raw := fixturePublicJPEG(t)
	p := fixtureMediaRecord(t, raw, "photo")
	tooMany := make([]publicMediaRecord, mediaaudit.MaxScan+1)
	writePublicManifest(t, d, tooMany)
	m := readInventoryManifest(d)
	defer m.root.Close()
	if m.state != "scan_limit" {
		t.Fatal(m.state)
	}
	p.ID = "1111111111111111"
	p.HouseID = "2222222222222222"
	p.City = "spb"
	p.FeatureID = ""
	q := p
	q.HouseID = "3333333333333333"
	q.SHA256 = strings.Repeat("0", 64)
	writePublicManifest(t, d, []publicMediaRecord{p, q})
	m = readInventoryManifest(d)
	defer m.root.Close()
	if m.state != "invalid_manifest" {
		t.Fatal(m.state)
	}
	// Symlinked manifest must not be read even when target is in the root.
	if e := os.Rename(filepath.Join(d, "manifest.json"), filepath.Join(d, "outside.json")); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink("outside.json", filepath.Join(d, "manifest.json")); e != nil {
		t.Fatal(e)
	}
	m = readInventoryManifest(d)
	defer m.root.Close()
	if m.state != "invalid_manifest" {
		t.Fatal(m.state)
	}
}

func TestMediaInventoryLegacySharedBindingCapAndOrder(t *testing.T) {
	key := "1234567890abcdef"
	rows := []houses.House{}
	for i := 0; i < inventoryBindingLimit; i++ {
		rows = append(rows, houses.House{Address: strconv.Itoa(i), Photo: &houses.Photo{ID: key}})
	}
	m := inventoryManifest{state: "not_configured"}
	b := mediaaudit.Bytes{State: "missing"}
	got, ok := inventoryLegacyPhotoBindings(rows, key, b, m)
	if !ok || len(got) != inventoryBindingLimit {
		t.Fatal(len(got), ok)
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].HouseID >= got[i].HouseID {
			t.Fatal("unstable identity ordering")
		}
	}
	rows = append(rows, houses.House{Address: "other"})
	if got, ok := inventoryLegacyPhotoBindings(rows, key, b, m); got != nil || ok {
		t.Fatal("over-shared candidate accepted")
	}
	rows = []houses.House{{Address: "wrong", Photo: &houses.Photo{ID: "bad"}}, {Address: "none"}}
	if got, ok := inventoryLegacyPhotoBindings(rows, key, b, m); len(got) != 0 || !ok {
		t.Fatal("wrong cache association")
	}
}
func TestMediaInventoryGeneratedDirectoryScanCap(t *testing.T) {
	d := t.TempDir()
	for i := 0; i <= mediaaudit.MaxScan; i++ {
		if e := os.WriteFile(filepath.Join(d, strconv.Itoa(i)), nil, 0600); e != nil {
			t.Fatal(e)
		}
	}
	r := inventoryResponse{Limit: 20}
	(mediaInventory{drawingDir: d}).generated(&r, inventoryManifest{state: "not_configured"})
	if r.ScanState != "scan_limit" || r.TotalCandidates != 0 || len(r.Items) != 0 {
		t.Fatal(r)
	}
}
func TestMediaInventoryManifestExactHouseWrongCredit(t *testing.T) {
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	h, ok := idx.Find("Невский 28")
	if !ok || h.Photo == nil {
		t.Fatal("fixture")
	}
	d := t.TempDir()
	p := fixtureMediaRecord(t, fixturePublicJPEG(t), "photo")
	p.ID = h.Photo.ID
	p.HouseID = h.ID()
	p.City = "spb"
	p.FeatureID = ""
	p.Author = "Different fixture attribution"
	writePublicManifest(t, d, []publicMediaRecord{p})
	t.Setenv("PUBLIC_READ_ONLY_MEDIA_DIR", d)
	app, owner, _ := inventoryApp(t, mediaInventory{legacy: idx})
	v := inventoryRead(t, app, owner, "manifest", "")
	if len(v.Items) != 1 || v.Items[0].Bindings[0].ManifestMatch != "binding_or_credit_mismatch" || v.Items[0].Bindings[0].RightsState != "approval_not_confirmed" {
		t.Fatal(v)
	}
}

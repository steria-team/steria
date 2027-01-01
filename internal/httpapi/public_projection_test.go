package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestPublicProjectionTypedFixtures(t *testing.T) {
	fact := houses.ResearchFact{Value: "1920", Source: houses.ResearchSource{URL: "https://example.org/exact-building", Title: "Archive"}, CheckedAt: "2026-12-01T12:00:00Z", Confidence: "verified", Evidence: "exact_excerpt"}
	claims := map[string][]houses.ResearchFact{"years": {fact}}
	fs := houses.BuildBuildingFacts(claims)
	h := houses.House{CityID: "msk", FeatureID: "msk-osm-way-123", Address: "1 Fixture Street", Name: "Fixture House", BuildingFacts: fs, ResearchInfo: map[string]houses.ResearchFact{"years": fact}, Purpose: &houses.Purpose{Now: "Library", Was: "School", AI: true, Sources: []string{"https://example.org/exact-building"}, CheckedAt: "2026-12-01T12:00:00Z"}}
	raw := fixturePublicJPEG(t)
	photo := fixtureMediaRecord(t, raw, "photo")
	classic := fixtureMediaRecord(t, raw, "classic")
	beta := fixtureMediaRecord(t, raw, "beta")
	approx := fixtureMediaRecord(t, raw, "approximate")
	dir := t.TempDir()
	writeFixture(t, dir, photo.localName(), string(raw))
	writePublicManifest(t, dir, []publicMediaRecord{photo, classic, beta, approx})
	m, e := loadPublicMedia(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer m.root.Close()
	h.Photo = &houses.Photo{URL: houses.PhotoPath + photo.ID, Page: photo.SourcePage, Author: photo.Author, License: photo.License, LicenseURL: photo.LicenseURL, OriginalURL: "https://private.local/secret", IdentityBasis: "secret", CaptureDate: "2024-01-01"}
	h.Illustration = illustrationPath + h.ID() + "?v=fixture&city=msk&feature_id=" + h.FeatureID
	h.IllustrationBeta = illustrationPath + h.ID() + "/beta"
	h.IllustrationApproximate = illustrationPath + h.ID() + "/approximate"
	h.IllustrationApproximateGeometryOnly = true
	h.IllustrationApproximateGeometry = "fixture"
	h.IllustrationApproximateStory = "secret"
	h.PurposeURL = "secret"
	encoded, _ := json.Marshal(h)
	house := string(encoded)
	for _, tc := range []struct {
		kind    publicReadKind
		id, raw string
		want    bool
	}{
		{publicHouseRead, "", house, true},
		{publicLegacyID, "0123456789abcdef", house, false},
		{publicFeed, "", fmt.Sprintf(`{"houses":[%s],"featured_houses":[%s],"total":1,"next_offset":2,"diagnostic":"secret"}`, house, house), true},
		{publicNearby, "", fmt.Sprintf(`{"house":%s,"nearby":[{"house":%s,"distance_m":10}],"trace":"secret"}`, house, house), true},
		{publicArchitect, "", fmt.Sprintf(`{"works":[%s],"identity_status":"single","biography_status":"known","attribution":"Fixture", "diagnostics":"secret"}`, house), true},
		{publicPurpose, "", `{"now":"Library","ai":true,"sources":["https://example.org/exact-building"],"provider_request":"secret"}`, true},
		{publicPurpose, "", `{"now":"Library","ai":true,"sources":["https://private.local/secret"]}`, false},
		{publicPurpose, "", `{"now":"Library","ai":true,"sources":[]}`, false},
		{publicBiography, "", `{"full_name":"Fixture Architect","text":"Designed\npublic buildings.","years":"1900–1980","sources":["https://example.org/architect"],"prompt":"secret"}`, true},
		{publicBiography, "", `{"full_name":"Fixture Architect","text":"contact me@secret.org","sources":["https://example.org/architect"]}`, false},
		{publicBiography, "", `{"full_name":"Fixture Architect","text":"Neutral uncitable text","sources":["https://example.org/architect","https://private.local/record"]}`, false},
		{publicPurpose, "", `{"now":"Neutral uncitable text","ai":true,"sources":["https://example.org/exact-building","https://private.local/record"]}`, false},

		{publicOSMDetail, "", `{"scope":"site","name":"Public Site","aliases":["Valid alias","secret@private.local"],"source_url":"https://example.org/site","site_evidence":{"scope":"site","name":"Fixture","source_url":"https://example.org/site","relationship":"reviewed_site_match","owner":"secret"}}`, true},
		{publicUnified, h.FeatureID, fmt.Sprintf(`{"city":"msk","id":"%s","requested_id":"%s","accuracy":"expanded","status":"running","quota":{"owner":true},"job_id":"secret","searched_at":"2026-12-31T12:00:00Z","building_facts":%s}`, h.FeatureID, h.FeatureID, mustPublicJSON(t, fs)), true},
		{publicCard, h.FeatureID, fmt.Sprintf(`{"id":"%s","city":"msk","house":%s,"status":"running","photo_status":"searching","trace":"secret","building_facts":%s}`, h.FeatureID, house, mustPublicJSON(t, fs)), true},
	} {
		out, ok := projectPublicRead(publicReadRoute{kind: tc.kind, id: tc.id}, []byte(tc.raw), m)
		if ok != tc.want {
			t.Fatal(tc.kind, ok, tc.raw)
		}
		if ok {
			b := mustPublicJSON(t, out)
			if strings.Contains(b, "secret") || strings.Contains(b, "12:00:00") || strings.Contains(b, "job_id") || strings.Contains(b, `"quota"`) {
				t.Fatal(tc.kind, b)
			}
			if tc.kind == publicHouseRead {
				if !strings.Contains(b, photo.SourcePage) || !strings.Contains(b, `"illustration_beta"`) || !strings.Contains(b, `"illustration_approximate"`) {
					t.Fatal("approved current media lost", b)
				}
			}
			if tc.kind == publicUnified && (!strings.Contains(b, `"search_available":false`) || !strings.Contains(b, `"reason":"public_read_only"`)) {
				t.Fatal(b)
			}
		}
	}
	for _, kind := range []publicReadKind{publicCities, publicFeed, publicMap, publicOSMSearch, publicOSMDetail, publicCard, publicHouseRead, publicLegacyID, publicNearby, publicArchitect, publicSuggest, publicUnified, publicPurpose, publicBiography, "invalid"} {
		if _, ok := projectPublicRead(publicReadRoute{kind: kind}, []byte("{"), nil); ok {
			t.Fatal("malformed accepted", kind)
		}
	}
	if out, ok := projectPublicRead(publicReadRoute{kind: publicFeed}, []byte(fmt.Sprintf(`{"houses":[%s],"featured_houses":[%s],"total":1}`, house, house)), nil); !ok || !strings.Contains(mustPublicJSON(t, out), `"featured_houses":[]`) {
		t.Fatal(out, ok)
	}
	h.Photo.Author = "mismatch"
	if publicPhotoOf(h, m) != nil {
		t.Fatal("credit mismatch")
	}
	h.Photo.URL = "https://unapproved.example.org/"
	if publicPhotoOf(h, m) != nil {
		t.Fatal("external image")
	}
	for _, u := range []string{"https://example.org/" + h.ID(), "/wrong/" + h.ID(), illustrationPath + h.ID() + "?city=spb", illustrationPath + h.ID() + "?v=1&v=2", illustrationPath + h.ID() + "?token=hidden", "%", "/v1/illustration/" + h.ID() + "#anchor"} {
		if publicMediaLink(u, "classic", h, m) != "" {
			t.Fatal("unsafe media link", u)
		}
	}
	if publicMediaLink(h.Illustration, "classic", houses.House{CityID: "msk", FeatureID: "msk-osm-way-456"}, m) != "" {
		t.Fatal("wrong house media")
	}
}
func mustPublicJSON(t *testing.T, x any) string {
	t.Helper()
	b, e := json.Marshal(x)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func TestPublicSourceAndGeometryValidation(t *testing.T) {
	for _, tc := range []struct {
		kind, coordinates string
		ok                bool
	}{
		{"Point", `[37,55]`, true}, {"Point", `[1]`, false}, {"Polygon", `[[[1,2],[2,2],[1,2]]]`, true}, {"Polygon", `[]`, false}, {"MultiPolygon", `[[[[1,2],[2,2],[1,2]]]]`, true}, {"MultiPolygon", `[]`, false}, {"LineString", `[[1,2],[2,2]]`, false}, {"Point", `["secret",1]`, false},
	} {
		if _, ok := projectGeometry(citymap.Geometry{Type: tc.kind, Coordinates: json.RawMessage(tc.coordinates)}); ok != tc.ok {
			t.Fatal(tc)
		}
	}
	for _, u := range []string{"http://example.org/", "https://user:pass@example.org/", "https://127.0.0.1/", "https://example.org:8080/", "https://foo.local/", "https://foo/", "https://bad_host.org/", "https://example.org/?token=secret", "https://example.org/#secret", "https://example.org/?"} {
		if publicCitation(u) != "" {
			t.Fatal("unsafe citation", u)
		}
	}
	if publicCitation("https://example.org/archive") != "" && publicDay("2026-12-01") != "2026-12-01" {
		t.Fatal("date")
	}
	no := false
	historical := houses.ResearchFact{Value: "Former Main Road", Source: houses.ResearchSource{URL: "https://data.cityofnewyork.us/d/gpmc-yuvp", Match: "bin_bbl_geometry"}, Confidence: "source_reported", Verified: &no, Evidence: "source_dataset", Precision: "designation_address"}
	imported := houses.ResearchFact{Value: "Former Name", Source: houses.ResearchSource{URL: "https://kontikimaps.ru/how-old/cities250/datasets/", Match: "exact_address_geometry", License: "ODbL-1.0"}, Confidence: "source_reported", Verified: &no, Evidence: "source_dataset"}
	private := houses.ResearchFact{Value: "private https://example.org/secret", Source: houses.ResearchSource{URL: "https://example.org/archive"}, Confidence: "verified"}
	infos := publicInfo(map[string]houses.ResearchFact{"historical_address": historical, "imported_name": imported, "purpose": private})
	if len(infos) != 2 || infos["historical_address"].Value != "Former Main Road" || infos["imported_name"].Value != "Former Name" || len(publicSources(nil, infos)) != 2 {
		t.Fatal(infos)
	}
	if publicFacts(map[string]houses.BuildingFact{"purpose": {Sources: []houses.ResearchFact{private}}})["purpose"].Value != "" {
		t.Fatal("private value published")
	}
}

func TestPublicProjectionDetailKnownLegacyAndMalformed(t *testing.T) {
	fs := map[string][]houses.ResearchFact{}
	for _, field := range []string{"years", "style", "purpose", "original_purpose", "architect"} {
		fs[field] = []houses.ResearchFact{{Value: "Fixture", Source: houses.ResearchSource{URL: "https://example.org/" + field}, Confidence: "verified"}}
	}
	all := houses.BuildBuildingFacts(fs)
	h := houses.House{CityID: "msk", FeatureID: "msk-osm-way-123", Address: "1 Fixture", BuildingFacts: all}
	b := mustPublicJSON(t, h)
	if o, ok := publicDetailOf(citymap.Detail{ID: h.FeatureID, City: "msk", Sources: []houses.ResearchSource{{URL: "https://www.openstreetmap.org/way/123"}}}, json.RawMessage(b), nil); !ok || o.Status != "known" || len(o.Sources) != 6 {
		t.Fatal(o, ok)
	}
	if _, ok := publicDetailOf(citymap.Detail{}, json.RawMessage(`"bad"`), nil); ok {
		t.Fatal("wrong house type")
	}
	u := publicUnifiedOf(citymap.UnifiedDetail{BuildingFacts: all, FilteredFields: []string{"years"}})
	if u.Status != "known" || len(u.FilteredFields) != 1 {
		t.Fatal(u)
	}
	if _, ok := projectPublicRead(publicReadRoute{kind: publicMap}, []byte(`{"features":[{"type":"Feature","geometry":{"type":"bad"}}]}`), nil); ok {
		t.Fatal("bad geometry")
	}
	legacy := houses.House{Address: "One Fixture Road", Name: "Legacy Fixture"}
	raw := strings.TrimSuffix(mustPublicJSON(t, legacy), "}") + `,"legacy_id":"` + legacy.ID() + `"}`
	if _, ok := projectPublicRead(publicReadRoute{kind: publicLegacyID, id: legacy.ID()}, []byte(raw), nil); !ok {
		t.Fatal("exact legacy ID")
	}
	if publicCitation("https://example.org/"+strings.Repeat("x", 1600)) != "" {
		t.Fatal("oversize citation")
	}
	jpg := fixturePublicJPEG(t)
	rec := fixtureMediaRecord(t, jpg, "classic")
	dir := t.TempDir()
	writeFixture(t, dir, rec.localName(), string(jpg))
	writePublicManifest(t, dir, []publicMediaRecord{rec})
	m, e := loadPublicMedia(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer m.root.Close()
	if publicMediaLink(illustrationPath+h.ID()+`?v=1;v=2`, "classic", h, m) != "" {
		t.Fatal("malformed query")
	}
	if publicMediaLink(illustrationPath+h.ID()+"/beta", "beta", h, m) != "" {
		t.Fatal("unapproved variant")
	}
}

func TestPublicPrivateClaimCannotLeakThroughLegacyScalars(t *testing.T) {
	private := houses.ResearchFact{Value: "Internal building note", Source: houses.ResearchSource{URL: "https://private.local/record"}, Confidence: "verified"}
	public := houses.ResearchFact{Value: "Public building name", Source: houses.ResearchSource{URL: "https://example.org/record"}, Confidence: "verified"}
	h := houses.House{Name: private.Value, Address: "1 Public Road", Architect: &private.Value, Style: &public.Value, BuildingFacts: map[string]houses.BuildingFact{"name": {Sources: []houses.ResearchFact{private}}, "architect": {Sources: []houses.ResearchFact{private}}, "style": {Sources: []houses.ResearchFact{public}}}}
	o := publicHouseOf(h, nil)
	if o.Name != "" || o.Architect != nil || o.Address != "1 Public Road" || o.Style == nil || *o.Style != public.Value {
		t.Fatal(o)
	}
	m := citymap.FeatureCollection{Type: "FeatureCollection", Features: []citymap.Feature{{Type: "Feature", ID: "msk-osm-way-123", Geometry: citymap.Geometry{Type: "Point", Coordinates: json.RawMessage(`[37,55]`)}, Properties: citymap.Properties{Name: private.Value, Address: private.Value, HasInfo: true, Reported: map[string]houses.ResearchFact{"years": private, "name": private, "address": private}}}}}
	read, ok := projectPublicRead(publicReadRoute{kind: publicMap}, []byte(mustPublicJSON(t, m)), nil)
	if !ok || !strings.Contains(mustPublicJSON(t, read), `"has_info":false`) || strings.Contains(mustPublicJSON(t, read), private.Value) {
		t.Fatal(read, ok)
	}
}

func TestPublicLegacySharedCitationsCannotReenterCanonicalFacts(t *testing.T) {
	h := houses.House{Address: "Fixture Road 1", Name: "Fixture house", Purpose: &houses.Purpose{Now: "Neutral private composite", Was: "Neutral private original", AI: true, Sources: []string{"https://example.org/public", "https://private.local/private"}}}
	h.BuildingFacts = houses.LegacyBuildingFacts(h)
	if f := h.BuildingFacts["purpose"]; f.Value != "Neutral private composite" || len(f.Sources) == 0 || f.Sources[0].Evidence != "legacy_ai_citations_shared" {
		t.Fatal("fixture not shaped like legacy canonical data", f)
	}
	house := publicHouseOf(h, nil)
	if house.Purpose != nil || strings.Contains(mustPublicJSON(t, house), "Neutral private") {
		t.Fatal("mixed hidden purpose leaked via house", house)
	}
	unified := publicUnifiedOf(citymap.UnifiedDetail{BuildingFacts: h.BuildingFacts})
	if strings.Contains(mustPublicJSON(t, unified), "Neutral private") {
		t.Fatal("mixed hidden purpose leaked via unified", unified)
	}
	if p := publicInfo(map[string]houses.ResearchFact{"purpose": h.BuildingFacts["purpose"].Sources[0]}); len(p) != 0 {
		t.Fatal("legacy shared info leaked", p)
	}
	independent := houses.ResearchFact{Value: "Public Library", Confidence: "verified", Source: houses.ResearchSource{URL: "https://example.org/independent-building-record"}, Evidence: "exact_excerpt"}
	claims := append(append([]houses.ResearchFact{}, h.BuildingFacts["purpose"].Sources...), independent)
	h.BuildingFacts = houses.BuildBuildingFacts(map[string][]houses.ResearchFact{"purpose": claims})
	facts := publicFacts(h.BuildingFacts)
	if facts["purpose"].Value != "Public Library" || len(facts["purpose"].Sources) != 1 || strings.Contains(mustPublicJSON(t, facts), "Neutral private") {
		t.Fatal("independent public proof not isolated", facts)
	}
	h.Purpose.Sources = []string{"https://example.org/public"}
	if p := publicPurposeOf(h.Purpose); p == nil || p.Now != "Neutral private composite" {
		t.Fatal("known all-public legacy purpose omitted")
	}
}

package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/steria-team/steria/internal/citymap"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestMapResearchStagesAndProviderFailure(t *testing.T) {
	studio := &fakeStudio{researched: `{"facts":[]}`}
	service, err := NewService(t.TempDir(), Cities["spb"], studio, 3)
	if err != nil {
		t.Fatal(err)
	}
	var stages []string
	stage := func(name string) { stages = append(stages, name) }
	// Metadata without coordinates cannot be used to select a licensed photo.
	req := citymap.ResearchRequest{City: "samui", ID: "fixture", Name: "Fixture Hotel"}
	result, err := service.ResearchMapFeature(t.Context(), req, stage)
	if err != nil || !result.PhotoAttempted || result.Photo != nil || len(result.Facts) != 0 || !slices.Equal(stages, []string{"research", "checking_sources", "photos"}) {
		t.Fatal(result, stages, err)
	}
	stages = nil
	req.PhotoOnly = true
	result, err = service.ResearchMapFeature(t.Context(), req, stage)
	if err != nil || !result.PhotoAttempted || !slices.Equal(stages, []string{"photos"}) || studio.calls["research"] != 1 {
		t.Fatal(result, stages, err, studio.calls)
	}
	studio.researchErr = errors.New("provider offline")
	if _, err := service.ResearchFeature(t.Context(), "spb", "Fixture", "25"); !errors.Is(err, studio.researchErr) || studio.calls["research"] != 2 {
		t.Fatal(err, studio.calls)
	}
}

func TestVerifiedCityFacts(t *testing.T) {
	answer := `{"facts":[{"field":"architect","value":"Architect A","url":"https://example.org/confirmed","excerpt":"Hotel Example, 12 Main Street, originally designed by Architect A"},{"field":"years","value":"1900","url":"https://example.org/confirmed","excerpt":"Hotel Example, 12 Main Street, opened in 1900"},{"field":"style","value":"Gothic","url":"https://example.org/other","excerpt":"Hotel Example is Gothic"},{"field":"purpose","value":"School","url":"https://example.org/confirmed","excerpt":"Other Building is a School"}]}`
	got, err := verifyFeatureFacts(context.Background(), "samui", "Hotel Example", "12 Main Street", answer, []string{"https://example.org/confirmed"}, func(context.Context, string) (string, error) {
		return "<p>Koh Samui</p><p>Hotel Example, 12 Main Street, originally designed by Architect A</p><p>Hotel Example, 12 Main Street, opened in 1900</p><p>Other Building is a School</p>", nil
	})
	if err != nil || len(got) != 1 || got["architect"].Value != "Architect A" {
		t.Fatal(got, err)
	}
}

// Synthetic fixtures, not copies of external websites: verify that a model
// cannot assign site dates or renovation architects to an anonymous pavilion,
// or conflate the two same-name SALA resort phases.
func TestSamuiScopeAndConstructionEvidence(t *testing.T) {
	const airport = "https://www.bangkokair.com/eng/samui-international-airport"
	const renovation = "https://www.d103group.com/experience/10/Samui-International--Airport-Revitalization-Project"
	const beach = "https://www.onion.co.th/project/sala-samui-chaweng-beach-resort/"
	const road = "https://www.onion.co.th/project/sala-samui-chaweng-beach-roadside/"
	cases := []struct {
		title, name, address, url, field, value, excerpt string
		accept                                           bool
	}{
		{"anonymous nearby airport", "", "", airport, "years", "1989", "Samui International Airport opened in 1989", false},
		{"site date is not construction", "Samui International Airport", "99 Airport Road", airport, "years", "1989", "Samui International Airport, 99 Airport Road, opened in 1989", false},
		{"renovation architect", "Samui Airport Terminal", "99 Airport Road", renovation, "architect", "Design103", "Samui Airport Terminal, 99 Airport Road, revitalization project designed by Design103", false},
		{"broad resort phase ambiguity", "SALA Samui Chaweng Beach Resort", "", beach, "architect", "Onion", "SALA Samui Chaweng Beach Resort originally designed by Onion", false},
		{"wrong phase despite same address", "SALA Samui Chaweng Beach Resort beachfront", "99 Beach Road", road, "architect", "Onion", "SALA Samui Chaweng Beach Resort beachfront and roadside phase, 99 Beach Road, originally designed by Onion", false},
		{"exact building construction", "Example North Pavilion", "25 Shore Road", "https://example.org/pavilion", "years", "2010", "Example North Pavilion, 25 Shore Road, constructed in 2010", true},
		{"exact building original architect", "Example North Pavilion", "25 Shore Road", "https://example.org/pavilion", "architect", "Architect A", "Example North Pavilion, 25 Shore Road, originally designed by Architect A", true},
	}
	for _, tc := range cases {
		t.Run(tc.title, func(t *testing.T) {
			answer, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: tc.field, Value: tc.value, URL: tc.url, Excerpt: tc.excerpt}}})
			got, err := verifyFeatureFacts(context.Background(), "samui", tc.name, tc.address, string(answer), []string{tc.url}, func(context.Context, string) (string, error) { return "<p>Koh Samui</p><p>" + tc.excerpt + "</p>", nil })
			if err != nil || (len(got) == 1) != tc.accept {
				t.Fatal(got, err)
			}
			if tc.accept && (got[tc.field].Source.URL != tc.url || got[tc.field].CheckedAt == "") {
				t.Fatal(got)
			}
		})
	}
}

func TestVerifiedBuildingFactsPersist(t *testing.T) {
	snapshotDir, catalogDir := t.TempDir(), t.TempDir()
	snapshot := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-21","geometry":{"type":"Polygon","coordinates":[[[99.99,9.5],[100.01,9.5],[100.01,9.52],[99.99,9.52],[99.99,9.5]]]},"properties":{"name":"Example North Pavilion","address":"25 Shore Road","source":"OpenStreetMap"}},{"type":"Feature","id":"samui-osm-way-22","geometry":{"type":"Polygon","coordinates":[[[99.99,9.5],[100.01,9.5],[100.01,9.52],[99.99,9.52],[99.99,9.5]]]},"properties":{"source":"OpenStreetMap"}}]}`
	if err := os.WriteFile(filepath.Join(snapshotDir, "samui.geojson"), []byte(snapshot), 0600); err != nil {
		t.Fatal(err)
	}
	const source = "https://example.org/pavilion"
	m, err := citymap.Load(snapshotDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	fn := func(ctx context.Context, city, name, address string) (map[string]citymap.Fact, error) {
		answer := `{"facts":[{"field":"architect","value":"Architect A","url":"https://example.org/pavilion","excerpt":"Example North Pavilion, 25 Shore Road, originally designed by Architect A"},{"field":"years","value":"1989","url":"https://example.org/pavilion","excerpt":"Example North Pavilion, 25 Shore Road, opened in 1989"}]}`
		return verifyFeatureFacts(ctx, city, name, address, answer, []string{source}, func(context.Context, string) (string, error) {
			return "Koh Samui. Example North Pavilion, 25 Shore Road, originally designed by Architect A. Example North Pavilion, 25 Shore Road, opened in 1989.", nil
		})
	}
	if err := m.EnableResearch(catalogDir, 1, 1, fn); err != nil {
		t.Fatal(err)
	}
	if d, code, err := m.Start(context.Background(), "samui", "samui-osm-way-22", "user"); err != nil || code != 200 || d.Reason != "unidentified_building" {
		t.Fatal(d, code, err)
	}
	if d, code, err := m.Start(context.Background(), "samui", "samui-osm-way-21", "user"); err != nil || code != 202 {
		t.Fatal(d, code, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		d, _ := m.Detail("samui", "samui-osm-way-21")
		if d.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	reopened, err := citymap.Load(snapshotDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.EnableResearch(catalogDir, 1, 1, fn); err != nil {
		t.Fatal(err)
	}
	d, ok := reopened.Detail("samui", "samui-osm-way-21")
	if !ok || d.Status != "partial" || len(d.Info) != 1 || d.Info["architect"].Value != "Architect A" || d.Info["architect"].Source.URL != source || d.Info["architect"].CheckedAt == "" {
		t.Fatal(d)
	}
}

func TestSamuiUnnamedAddressAndDiscoveryRestrictions(t *testing.T) {
	const source = "https://official.example"
	for _, tc := range []struct {
		address, url, field, value, excerpt string
		accept                              bool
	}{
		{"25 Shore Road", source, "years", "2010", "Building at 25 Shore Road, constructed in 2010", true},
		{"25 Shore Road", source, "purpose", "Hotel", "Hotel at 25 Shore Road", true},
		{"Shore Road", source, "years", "2010", "Building at Shore Road, constructed in 2010", false},
		{"25 Shore Road", "https://www.booking.com/hotel/test", "purpose", "Hotel", "Hotel at 25 Shore Road", false},
		{"25 Shore Road", "https://www.google.co.uk/maps/test", "purpose", "Hotel", "Hotel at 25 Shore Road", false},
	} {
		answer, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: tc.field, Value: tc.value, URL: tc.url, Excerpt: tc.excerpt}}})
		calls := 0
		got, err := verifyFeatureFacts(context.Background(), "samui", "", tc.address, string(answer), []string{tc.url}, func(context.Context, string) (string, error) { calls++; return "Koh Samui " + tc.excerpt, nil })
		if err != nil || (len(got) > 0) != tc.accept {
			t.Fatal(tc, got, err)
		}
		u, _ := url.Parse(tc.url)
		if restrictedDiscoveryHost(u.Hostname()) && calls != 0 {
			t.Fatal("restricted source read")
		}
	}
}

func TestSamuiTwoTierProvenance(t *testing.T) {
	const official = "https://official.example/hotel"
	const listing = "https://www.booking.com/hotel/th/example.html"
	for _, tc := range []struct {
		name, address, field, value, excerpt, source, page, matchedName, matchedAddress, matchedCity string
		cited                                                                                        bool
		want                                                                                         string
	}{
		{"Example Hotel", "25 Shore Road", "years", "2010", "Example Hotel, 25 Shore Road, constructed in 2010", official, "Koh Samui. Example Hotel, 25 Shore Road, constructed in 2010", "", "", "", true, "verified"},
		{"Example Hotel", "", "years", "2010", "Example Hotel on Koh Samui: original building was constructed in 2010", official, "", "", "", "Koh Samui", true, "ai_found"},
		{"Example Hotel", "25 Shore Road", "purpose", "Hotel", "Example Hotel at 25 Shore Rd., Koh Samui is a hotel", official, "Koh Samui, Example Hotel, 25 Shore Road; property type hotel", "Example Hotel", "25 Shore Rd, Koh Samui", "Koh Samui", true, "ai_found"},
		{"Example Hotel", "25 Shore Road", "purpose", "Hotel", "Example Hotel, 25 Shore Road, Koh Samui is a Hotel", listing, "", "", "", "Koh Samui", true, "ai_found"},
		{"Example Hotel", "", "purpose", "Hotel", "Example Hotel, Koh Samui is a Hotel", official, "", "", "", "", false, ""},
		{"Example Hotel", "25 Shore Road", "purpose", "Hotel", "Example Hotel, 26 Shore Road, Koh Samui is a Hotel", official, "", "Example Hotel", "26 Shore Road", "Koh Samui", true, ""},
		{"Example Hotel", "", "purpose", "Hotel", "Example Hotel Annex in Koh Samui is a Hotel", official, "", "", "", "", true, ""},
		{"Example Hotel", "", "years", "2010", "Example Hotel, Koh Samui opened in 2010", official, "", "", "", "", true, ""},
		{"Example Hotel", "", "years", "2010", "Example Hotel, Koh Samui built in 1989 and opened in 2010", official, "", "", "", "", true, ""},
		{"Example Hotel", "", "years", "2010", "Example Hotel, Koh Samui building constructed in 2010", official, "Example Hotel in Koh Samui was built in 2011", "", "", "", true, ""},
		{"Example Hotel", "", "purpose", "Hotel", "Example Hotel in Koh Samui is a Hotel", official, "Example Hotel in Phuket, Thailand", "", "", "", true, ""},
		{"", "", "purpose", "Hotel", "Example Hotel in Koh Samui is a Hotel", official, "", "", "", "", true, ""},
		{"Example Hotel", "", "purpose", "Hotel", "Example Hotel in Koh Samui is a Hotel", official, "", "", "", "Phuket", true, ""},
	} {
		t.Run(tc.excerpt+" "+tc.want, func(t *testing.T) {
			answer, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: tc.field, Value: tc.value, URL: tc.source, Excerpt: tc.excerpt, MatchedName: tc.matchedName, MatchedAddress: tc.matchedAddress, MatchedCity: tc.matchedCity}}})
			var citations []string
			if tc.cited {
				citations = []string{tc.source}
			}
			calls := 0
			got, err := verifyFeatureFactsMode(context.Background(), "samui", tc.name, tc.address, string(answer), citations, func(context.Context, string) (string, error) {
				calls++
				return tc.page, nil
			}, true)
			if err != nil {
				t.Fatal(err)
			}
			fact, ok := got[tc.field]
			if tc.want == "" {
				if ok {
					t.Fatal("unexpected fact", fact)
				}
			} else if !ok || fact.Confidence != tc.want || fact.Verified == nil || *fact.Verified != (tc.want == "verified") || fact.Source.URL != tc.source || fact.Evidence == "" || fact.CheckedAt == "" {
				t.Fatal(got)
			}
			if tc.source == listing && calls != 0 {
				t.Fatal("restricted website fetched")
			}
		})
	}
}

func TestSamuiProvenanceConflicts(t *testing.T) {
	strict := proposedFact{Field: "years", Value: "2010", URL: "https://official.example", Excerpt: "Example Hotel, 25 Shore Road, built in 2010"}
	soft := proposedFact{Field: "years", Value: "2011", URL: "https://other.example", Excerpt: "Example Hotel, 25 Shore Rd., Koh Samui, built in 2011"}
	soft2 := proposedFact{Field: "years", Value: "2012", URL: "https://third.example", Excerpt: "Example Hotel, 25 Shore Rd., Koh Samui, built in 2012"}
	read := func(ctx context.Context, source string) (string, error) {
		if source == strict.URL {
			return "Koh Samui. " + strict.Excerpt, nil
		}
		return "", nil
	}
	for _, tc := range []struct {
		facts []proposedFact
		want  string
	}{
		{[]proposedFact{soft, strict}, "2010"},
		{[]proposedFact{strict, soft}, "2010"},
		{[]proposedFact{soft, soft2}, ""},
	} {
		answer, _ := json.Marshal(map[string]any{"facts": tc.facts})
		got, err := verifyFeatureFactsMode(context.Background(), "samui", "Example Hotel", "25 Shore Road", string(answer), []string{strict.URL, soft.URL, soft2.URL}, read, true)
		if err != nil || got["years"].Value != tc.want {
			t.Fatal(got, err)
		}
		if tc.want != "" && !got["years"].IsVerified() {
			t.Fatal("weaker claim replaced verified fact")
		}
	}
}

func TestResearchTraceRecordsRealFactAndPhotoDecisions(t *testing.T) {
	dir := t.TempDir()
	snapshot := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Example Hotel","address":"25 Shore Road","source":"OpenStreetMap"}}]}`
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(snapshot), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	fn := func(ctx context.Context, req citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
		stage("research")
		answer := `{"facts":[{"field":"purpose","value":"Hotel","url":"https://official.example","excerpt":"Example Hotel, 25 Shore Road, is a Hotel"},{"field":"years","value":"2010","url":"https://official.example","excerpt":"Example Hotel, 25 Shore Road, Koh Samui opened in 2010"},{"field":"architect","value":"Architect","url":"https://uncited.example","excerpt":"Example Hotel architect"}]}`
		req.Trace.RawAnswer(answer)
		stage("checking_sources")
		facts, err := verifyFeatureFactsTrace(ctx, "samui", req.Name, req.Address, answer, []string{"https://official.example"}, func(context.Context, string) (string, error) {
			return "Koh Samui. Example Hotel, 25 Shore Road, is a Hotel", nil
		}, true, req.Trace)
		if err != nil {
			return citymap.ResearchResult{}, err
		}
		stage("photos")
		chooseCommonsPhoto(req, []commonsPage{{Title: "File:No-data.jpg"}, {Title: "File:Wrong.jpg", ImageInfo: []commonsImage{{DescriptionURL: "https://commons.wikimedia.org/wiki/File:Wrong.jpg", MIME: "image/svg+xml"}}}})
		return citymap.ResearchResult{Facts: facts, PhotoAttempted: true}, nil
	}
	if err := m.EnableFullResearch(t.TempDir(), 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	if _, code, _ := m.Start(context.Background(), "samui", "samui-osm-way-1", "u"); code != 202 {
		t.Fatal(code)
	}
	deadline := time.Now().Add(2 * time.Second)
	var id string
	for {
		p, _ := m.TraceList("samui", "samui-osm-way-1", 0, 10)
		if len(p.Runs) == 1 && p.Runs[0].Status == "partial" {
			id = p.Runs[0].RunID
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(p)
		}
		time.Sleep(time.Millisecond)
	}
	run, ok := m.TraceDetail("samui", "samui-osm-way-1", id)
	if !ok || len(run.Facts) != 3 || run.Facts[0].Decision != "verified" || run.Facts[1].Reason != "opening_not_construction" || run.Facts[2].Reason != "uncited_source" || len(run.Photos) != 2 || run.Photos[0].Reason != "not_a_single_file" || run.Photos[1].Reason != "unsupported_media" || len(run.SavedFacts) != 1 {
		t.Fatal(run, ok)
	}
}

func TestBonnyHotelActualListingAndPurpose(t *testing.T) {
	const booking = "https://www.booking.com/hotel/th/bonny-hotel.html"
	const ohotel = "https://bonny4floors.ohotel.com/"
	nameFact := proposedFact{Field: "name", Value: "Bonny Hotel 4 Floors No Elevator 8AM-9PM", URL: booking, Excerpt: "Bonny Hotel 4 Floors No Elevator 8AM-9PM is just 3 minutes’ walk from Lamai Beach and the restaurants and bars in Lamai’s town centre.", MatchedName: "Bonny Hotel 4 Floors No Elevator 8AM-9PM", MatchedAddress: "124/119 Lamai Beach, Maret, Koh Samui, 84310 Lamai, Thailand", MatchedCity: "Koh Samui"}
	purpose := proposedFact{Field: "purpose", Value: "Hotel offering accommodation with amenities including Wi-Fi, air conditioning, cable TV, mini-fridge, and private bathrooms with hot showers", URL: ohotel, Excerpt: "Guestrooms at Bonny Hotel provide essential amenities including cable TV, mini-fridge, and private bathrooms with hot showers. Some rooms also offer garden views and additional space for up to three persons.", MatchedName: "Bonny Hotel", MatchedAddress: "124/119 M.3 T.Maret, Lamai Beach (Koh Samui), 84310", MatchedCity: "Koh Samui"}
	check := func(facts []proposedFact, address string, page string) map[string]citymap.Fact {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"facts": facts})
		got, err := verifyFeatureFactsMode(context.Background(), "samui", "Bonny hotel", address, string(raw), []string{booking, ohotel, "https://www.booking.com/hotel/th/bonny-hotel-annex.html"}, func(_ context.Context, u string) (string, error) {
			if u == booking {
				t.Fatal("restricted listing was fetched")
			}
			if page == "" {
				return "", fmt.Errorf("unavailable")
			}
			return page, nil
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := check([]proposedFact{nameFact, purpose}, "", "")
	if got["name"].Value != "Bonny hotel" || got["name"].IsVerified() || got["purpose"].Value != "Hotel" || got["purpose"].IsVerified() {
		t.Fatal(got)
	}
	if got := check([]proposedFact{purpose}, "", "Bonny Hotel Phuket "+purpose.Excerpt); len(got) != 0 {
		t.Fatal(got)
	}
	got = check([]proposedFact{purpose}, "", "Koh Samui "+purpose.Excerpt)
	if got["purpose"].Value != "Hotel" || !got["purpose"].IsVerified() {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		name    string
		f       proposedFact
		address string
	}{
		{"wrong city", func() proposedFact { f := nameFact; f.MatchedCity = "Phuket"; return f }(), ""},
		{"wrong address", nameFact, "125/119 Lamai Beach, Maret"},
		{"near name", func() proposedFact {
			f := nameFact
			f.MatchedName = "Bonny Hotel Annex"
			f.Value = f.MatchedName
			return f
		}(), ""},
		{"wrong slug", func() proposedFact {
			f := nameFact
			f.URL = "https://www.booking.com/hotel/th/bonny-hotel-annex.html"
			return f
		}(), ""},
		{"unrecognized suffix", func() proposedFact {
			f := nameFact
			f.MatchedName = "Bonny Hotel Restaurant"
			f.Value = f.MatchedName
			return f
		}(), ""},
		{"amenities alone", func() proposedFact { f := purpose; f.Excerpt = "Wi-Fi and mini-fridge near Bonny Hotel."; return f }(), ""},
		{"restaurant in hotel", func() proposedFact { f := purpose; f.Value = "Restaurant in Bonny Hotel"; return f }(), ""},
		{"annex excerpt", func() proposedFact {
			f := purpose
			f.Excerpt = "Guestrooms at Bonny Hotel Annex provide accommodation in Koh Samui."
			return f
		}(), ""},
		{"near hotel", func() proposedFact {
			f := purpose
			f.Excerpt = "Guestrooms near Bonny Hotel feature air conditioning."
			return f
		}(), ""},
		{"other object", func() proposedFact { f := purpose; f.MatchedName = "Bonny Hotel Annex"; return f }(), ""},
		{"postal code only", func() proposedFact { f := purpose; f.MatchedAddress = "84310 Koh Samui"; return f }(), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := check([]proposedFact{tc.f}, tc.address, ""); len(got) != 0 {
				t.Fatal(got)
			}
		})
	}
}

func TestCanonicalOnlyEvidencePassingConflictsRetained(t *testing.T) {
	const a = "https://example.org/a"
	const b = "https://example.org/b"
	const invalid = "https://example.org/invalid"
	answer, _ := json.Marshal(map[string]any{"facts": []proposedFact{
		{Field: "years", Value: "1900", URL: a, Excerpt: "Example Pavilion, 25 Shore Road, constructed in 1900"},
		{Field: "years", Value: "1920", URL: b, Excerpt: "Example Pavilion, 25 Shore Road, constructed in 1920"},
		{Field: "years", Value: "2020", URL: invalid, Excerpt: "Other Building, 25 Shore Road, constructed in 2020"},
	}})
	claims := map[string][]citymap.Fact{}
	got, err := verifyFeatureFactsTrace(context.Background(), "samui", "Example Pavilion", "25 Shore Road", string(answer), []string{a, b, invalid}, func(_ context.Context, u string) (string, error) {
		switch u {
		case a:
			return "Koh Samui. Example Pavilion, 25 Shore Road, constructed in 1900", nil
		case b:
			return "Koh Samui. Example Pavilion, 25 Shore Road, constructed in 1920", nil
		default:
			return "Koh Samui. Other Building, 25 Shore Road, constructed in 2020", nil
		}
	}, false, nil, &claims)
	if err != nil || len(got) != 0 || len(claims["years"]) != 2 || claims["years"][0].Value != "1900" || claims["years"][1].Value != "1920" {
		t.Fatal(got, claims, err)
	}
}

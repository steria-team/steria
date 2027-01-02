package citymap

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func TestCityYearActualPack(t *testing.T) {
	m := openVoloshinoyPack(t)
	if len(cityYears.byID) != 823 {
		t.Fatalf("invalid approved data: %d", len(cityYears.byID))
	}
	ext := m.metro["msk"].mytishchi
	if ext.manifest.Count != 7167 {
		t.Fatal(ext.manifest.Count)
	}
	counts := map[string]int{}
	milestones := 0
	for i := 0; i < ext.manifest.Count; i++ {
		f, ok := ext.feature(i)
		if !ok {
			t.Fatal(i)
		}
		want, approved := cityYears.byID[f.ID]
		r, ok := cityYears.record("msk", m.metro["msk"], f)
		if approved != ok || approved && r != want {
			t.Fatalf("exact match rejected or unapproved: %s %+v actual geometry=%s source=%s url=%s address=%q name=%q tags=%+v snapshot=%s district=%s includes=%v reported=%+v", f.ID, want, freeGeometryDigest(f.Geometry), f.Properties.Source, f.Properties.SourceURL, f.Properties.Address, f.Properties.Name, f.Properties.OSMTags, f.metroSnapshot, f.Properties.DistrictID, f.includes(want.Lon, want.Lat), f.Properties.Reported)
		}
		if !approved {
			continue
		}
		counts[r.Kind]++
		d, ok := m.Detail("msk", f.ID)
		if !ok {
			t.Fatal(f.ID)
		}
		if d.Address != f.Properties.Address || d.Name != f.Properties.Name || d.Info["years"].Value != r.BaselineYear {
			t.Fatal("raw OSM changed", f.ID)
		}
		if !reflect.DeepEqual(d.BuildingFacts, d.House.(houses.House).BuildingFacts) {
			t.Fatal("detail-house divergence", f.ID)
		}
		u, ok := m.UnifiedRead("msk", f.ID, "", false, nil, nil)
		if !ok {
			t.Fatal("missing card", f.ID)
		}
		x, b, s := ProjectUnifiedAccuracy(u, "expanded"), ProjectUnifiedAccuracy(u, "balanced"), ProjectUnifiedAccuracy(u, "strict")
		if !reflect.DeepEqual(x.BuildingFacts, d.BuildingFacts) {
			t.Fatal("expanded parity", f.ID)
		}
		wantPrimary := r.BaselineYear
		if r.Kind == "new" {
			wantPrimary = r.ConstructionYear
		}
		if x.BuildingFacts["years"].Value != wantPrimary || b.BuildingFacts["years"].Value != wantPrimary || s.BuildingFacts["years"].Value != "" {
			t.Fatalf("primary/accuracy %s %s %+v %+v %+v", f.ID, r.Kind, x.BuildingFacts["years"], b.BuildingFacts["years"], s.BuildingFacts["years"])
		}
		isCandidate := r.Kind == "candidate" || r.Kind == "conflict"
		field := "years"
		if isCandidate {
			field = "year_candidate"
		}
		wantClaim := r.fact(isCandidate)
		var found bool
		for _, claim := range x.BuildingFacts[field].Sources {
			if claim.Source == wantClaim.Source && claim.Value == wantClaim.Value && claim.Confidence == "source_reported" && !claim.IsVerified() && claim.Precision == wantClaim.Precision {
				found = true
			}
		}
		if !found {
			t.Fatalf("provenance missing %s %s %+v, want %+v", f.ID, field, x.BuildingFacts[field], wantClaim)
		}
		if isCandidate {
			if x.BuildingFacts[field].Value != r.ConstructionYear || b.BuildingFacts[field].Value != "" || s.BuildingFacts[field].Value != "" || !fieldIn(b.FilteredFields, field) || !fieldIn(s.FilteredFields, field) {
				t.Fatal("candidate leaked", f.ID)
			}
		}
		if date, hasDate := r.osmMilestone(); hasDate {
			milestones++
			got := x.BuildingFacts["osm_start_date_milestone"]
			if got.Value != r.OSMStartDate || len(got.Sources) != 1 || got.Sources[0].Source != date.Source || got.Sources[0].IsVerified() ||
				b.BuildingFacts["osm_start_date_milestone"].Value != "" || s.BuildingFacts["osm_start_date_milestone"].Value != "" ||
				!fieldIn(b.FilteredFields, "osm_start_date_milestone") || !fieldIn(s.FilteredFields, "osm_start_date_milestone") ||
				fieldIn(x.MissingFields, "osm_start_date_milestone") || fieldIn(x.FoundFields, "osm_start_date_milestone") {
				t.Fatal("literal date leaked, promoted or lost", r.FeatureID, got)
			}
		} else if x.BuildingFacts["osm_start_date_milestone"].Value != "" {
			t.Fatal("unapproved date", r.FeatureID)
		}
		if fieldIn(x.MissingFields, "years") != (wantPrimary == "") || fieldIn(x.MissingFields, "year_candidate") || fieldIn(x.FoundFields, "year_candidate") {
			t.Fatal("candidate search target", f.ID)
		}
		if r.Kind == "new" && !m.viewportReviewed("msk", f) {
			t.Fatal("added year absent from map filter", f.ID)
		}
		if r.Match != "interior" && r.Kind == "corroboration" {
			for _, c := range b.BuildingFacts["years"].Sources {
				if c.Source.SourceID == r.GUID {
					t.Fatal("probable corroboration exposed as exact", f.ID)
				}
			}
		}
	}
	if milestones != 58 {
		t.Fatal("literal date count", milestones)
	}
	if !reflect.DeepEqual(counts, map[string]int{"new": 103, "candidate": 10, "corroboration": 687, "conflict": 23}) {
		t.Fatal(counts)
	}
}

func TestCityYearValidationAndFailClosed(t *testing.T) {
	m := openVoloshinoyPack(t)
	pack := m.metro["msk"]
	r := cityYears.Records[0]
	f, ok := pack.mytishchi.byIDLocal(r.FeatureID)
	if !ok {
		t.Fatal(r)
	}
	for _, tc := range []struct {
		city string
		p    *diskCity
		f    *Feature
	}{{"bangkok", pack, f}, {"msk", nil, f}, {"msk", &diskCity{}, f}, {"msk", pack, nil}} {
		if _, ok := cityYears.record(tc.city, tc.p, tc.f); ok {
			t.Fatal("wrong scope")
		}
	}
	for _, mutate := range []func(*Feature){
		func(f *Feature) { f.ID = "bad" }, func(f *Feature) { f.Properties.Source = "bad" }, func(f *Feature) { f.Properties.SourceURL = "bad" },
		func(f *Feature) { f.Properties.Address = "bad" }, func(f *Feature) { f.Properties.Name = "bad" }, func(f *Feature) { f.Properties.DistrictID = "bad" },
		func(f *Feature) { f.metroSnapshot = "bad" },
		func(f *Feature) { f.Properties.SiteScope = "building" }, func(f *Feature) { f.Properties.SiteIdentity = &OSMIdentity{} },
		func(f *Feature) { f.Properties.SiteReported = map[string]Fact{"years": {Value: "1900"}} }, func(f *Feature) { f.Geometry.Type = "Point" },
		func(f *Feature) { f.Properties.Reported = map[string]Fact{"years": {Value: "1900"}} },
	} {
		v := *f
		mutate(&v)
		if _, ok := cityYears.record("msk", pack, &v); ok {
			t.Fatal("identity mutation accepted")
		}
	}
	template := func() cityYearData {
		var d cityYearData
		if json.Unmarshal(mytishchiCityYearBytes, &d) != nil {
			t.Fatal("data")
		}
		return d
	}
	for _, mutate := range []func(*cityYearData){
		func(d *cityYearData) { d.Version = 0 }, func(d *cityYearData) { d.MapSnapshot = "bad" }, func(d *cityYearData) { d.FootprintsSHA = "bad" },
		func(d *cityYearData) { d.ArchiveSHA = "bad" }, func(d *cityYearData) { d.ParquetSHA = "bad" }, func(d *cityYearData) { d.RegistrySnapshot = "bad" },
		func(d *cityYearData) { d.RegistryPublished = "bad" }, func(d *cityYearData) { d.CheckedAt = "bad" }, func(d *cityYearData) { d.AuditSHA = "bad" },
		func(d *cityYearData) { d.AcceptedAuditTotal = 0 }, func(d *cityYearData) { d.ExcludedPilot = 0 }, func(d *cityYearData) { d.ExcludedInvalidYear = 0 },
		func(d *cityYearData) { d.ManualExcluded = 0 }, func(d *cityYearData) { d.Records = nil }, func(d *cityYearData) { d.Records[1] = d.Records[0] },
		func(d *cityYearData) { d.Records[1].GUID = d.Records[0].GUID }, func(d *cityYearData) { d.Records[0].Kind = "bad" },
	} {
		d := template()
		mutate(&d)
		b, _ := json.Marshal(d)
		if len(loadCityYears(b).byID) != 0 {
			t.Fatal("invalid data accepted")
		}
	}
	if len(loadCityYears([]byte("bad")).byID) != 0 {
		t.Fatal("malformed")
	}
	var rr cityYearRecord
	for _, r := range cityYears.Records {
		if r.Kind == "new" {
			rr = r
			break
		}
	}
	for _, mutate := range []func(*cityYearRecord){
		func(r *cityYearRecord) { r.FeatureID = "bad" }, func(r *cityYearRecord) { r.GeometrySHA = "bad" }, func(r *cityYearRecord) { r.GUID = "bad" },
		func(r *cityYearRecord) { r.SourceURL = "bad" }, func(r *cityYearRecord) { r.Address = voloshinoyPrefix + "1" },
		func(r *cityYearRecord) { r.CityOKTMO = "bad" }, func(r *cityYearRecord) { r.RegistryAddress = "bad" }, func(r *cityYearRecord) { r.QCGeo = "bad" },
		func(r *cityYearRecord) { r.Lifecycle = "bad" }, func(r *cityYearRecord) { r.ConstructionYear = "1917" }, func(r *cityYearRecord) { r.CommissioningYear = "bad" },
		func(r *cityYearRecord) { r.Lat = 0 }, func(r *cityYearRecord) { r.Lon = 0 }, func(r *cityYearRecord) { r.OSMType = "garage" },
		func(r *cityYearRecord) { r.Match = "bad" }, func(r *cityYearRecord) { r.Distance = 2 }, func(r *cityYearRecord) { r.Address = "" }, func(r *cityYearRecord) { r.BaselineYear = "1915" },
		func(r *cityYearRecord) { r.Match = "near"; r.Distance = 9 }, func(r *cityYearRecord) { r.Match = "unaddressed" }, func(r *cityYearRecord) { r.Kind = "candidate" },
	} {
		v := rr
		mutate(&v)
		if v.valid() {
			t.Fatal("invalid record accepted", v)
		}
	}
	for _, r := range cityYears.Records {
		if r.Kind == "candidate" && r.Match == "near" {
			rr = r
			break
		}
	}
	rr.Distance = -1
	if rr.valid() {
		t.Fatal("negative distance")
	}
	if _, ok := m.cityYearRecord("spb", f.ID); ok {
		t.Fatal("other city")
	}
	if _, ok := m.cityYearRecord("msk", "bad"); ok {
		t.Fatal("wrong id")
	}
	if _, ok := (&Map{}).cityYearRecord("msk", f.ID); ok {
		t.Fatal("no pack")
	}
}

func TestCityYearExistingSavedYearAndCandidatePreserved(t *testing.T) {
	var r cityYearRecord
	for _, v := range cityYears.Records {
		if v.Kind == "new" {
			r = v
			break
		}
	}
	prev := Fact{Value: "1901", Source: Source{URL: "https://example.org/old"}, Confidence: "verified"}
	base := houses.BuildBuildingFacts(map[string][]Fact{"years": {prev}})
	original := base["years"]
	out := mergeCityYearRecord(base, r)
	if !reflect.DeepEqual(out["years"], original) || out["year_candidate"].Value != r.ConstructionYear {
		t.Fatal(out)
	}
	r.Kind = "corroboration"
	out = mergeCityYearRecord(nil, r)
	if out != nil {
		t.Fatal("corroboration filled missing year")
	}
	r.Kind = "candidate"
	r.OSMStartDate = "2020-01-15"
	withDate := mergeCityYearRecord(nil, r)
	if withDate["osm_start_date_milestone"].Value != r.OSMStartDate {
		t.Fatal(withDate)
	}
	r.OSMStartDate = ""
	out = mergeCityYearRecord(nil, r)
	if out["year_candidate"].Value != r.ConstructionYear || out["years"].Value != "" {
		t.Fatal(out)
	}
	if !strings.Contains(r.fact(true).Source.Title, "Минстрой") {
		t.Fatal("source credit missing")
	}
}

func TestCityYearAssetAndMilestoneDefensive(t *testing.T) {
	if len(readCityYearGzip(mytishchiCityYearGzip)) == 0 || readCityYearGzip([]byte("bad")) != nil || readCityYearGzip(mytishchiCityYearGzip[:len(mytishchiCityYearGzip)-4]) != nil {
		t.Fatal("gzip integrity gate")
	}
	var r cityYearRecord
	for _, v := range cityYears.Records {
		if f, ok := v.osmMilestone(); ok && f.Value != "" {
			r = v
			break
		}
	}
	r.OSMStartDate = "2020-50-50"
	if _, ok := r.osmMilestone(); ok {
		t.Fatal("invalid date")
	}
	r.OSMStartDate = "2020-01-01"
	r.Kind = "conflict"
	if _, ok := r.osmMilestone(); ok {
		t.Fatal("non-new contextual date")
	}
	var d cityYearData
	if json.Unmarshal(mytishchiCityYearBytes, &d) != nil {
		t.Fatal("data")
	}
	for i := range d.Records {
		if d.Records[i].Kind == "new" {
			d.Records[i].Kind = "corroboration"
			d.Records[i].BaselineYear = d.Records[i].ConstructionYear
			d.Records[i].OSMStartDate = d.Records[i].ConstructionYear
			break
		}
	}
	b, _ := json.Marshal(d)
	if len(loadCityYears(b).byID) != 0 {
		t.Fatal("approved counts changed")
	}
}

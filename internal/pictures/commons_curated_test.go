package pictures

import (
	"context"
	"encoding/json"
	"github.com/steria-team/steria/internal/citymap"
	"io"
	"net/http"
	"strings"
	"testing"
)

func curatedRequest(t reviewedExterior) citymap.ResearchRequest {
	return citymap.ResearchRequest{City: t.city, ID: t.id, Name: t.name, Address: t.address, PhotoSourceURL: t.sourceURL, PhotoSnapshot: t.snapshot, Scope: "building", ExplicitPhoto: true, Lat: (t.minLat + t.maxLat) / 2, Lon: (t.minLon + t.maxLon) / 2}
}
func curatedPage(t reviewedExterior) commonsPage {
	p := managedCandidate(strings.TrimSuffix(strings.TrimPrefix(t.file, "File:"), ".jpg"), t.description)
	p.Title = t.file
	p.PageID = t.pageID
	p.Categories = []commonsCategory{{Title: t.category}}
	p.ImageInfo[0].SHA1 = t.sha1
	p.ImageInfo[0].ThumbURL = strings.Replace(p.ImageInfo[0].ThumbURL, "upload.wikimedia.org", "thumb.wikimedia.org", 1) + "?utm_source=commons.wikimedia.org&utm_campaign=imageinfo&utm_content=thumbnail"
	p.ImageInfo[0].ExtMetadata["Artist"] = commonsMeta{Value: t.author}
	if t.depicts {
		p.ImageInfo[0].ExtMetadata["Artist"] = commonsMeta{Value: `This Photo was taken by <a title="User:Supanut Arunoprayote">Supanut Arunoprayote</a>`}
	}
	p.Coordinates = nil
	if t.camera != nil {
		p.Coordinates = []commonsCoord{*t.camera}
	}
	return p
}

func curatedMock(t *testing.T, target reviewedExterior, p commonsPage, depicts string, calls *int) *http.Client {
	t.Helper()
	return &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
		*calls++
		if r.Method != "GET" || r.URL.Host != "commons.wikimedia.org" || r.URL.Path != "/w/api.php" {
			t.Fatal(r.URL)
		}
		q := r.URL.Query()
		var payload any
		switch q.Get("action") {
		case "query":
			if q.Get("titles") != target.file || !strings.Contains(q.Get("iiprop"), "sha1") {
				t.Fatal(q)
			}
			payload = map[string]any{"query": map[string]any{"pages": []commonsPage{p}}}
		case "wbgetentities":
			if !target.depicts {
				t.Fatal("unexpected depicts")
			}
			id := q.Get("ids")
			payload = map[string]any{"entities": map[string]any{id: map[string]any{"type": "mediainfo", "id": id, "statements": map[string]any{
				"P180": []any{map[string]any{"rank": "normal", "mainsnak": map[string]any{"snaktype": "value", "property": "P180", "datavalue": map[string]any{"value": map[string]any{"id": depicts}}}}},
				"P123": []any{map[string]any{"mainsnak": map[string]any{"datavalue": map[string]any{"value": "unrelated string"}}}},
			}}}}
		default:
			t.Fatal("unexpected request", q)
		}
		b, _ := json.Marshal(payload)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(b))), Request: r}, nil
	})}
}

func TestReviewedExteriorExactLandmarks(t *testing.T) {
	for _, target := range reviewedExteriors {
		q := curatedRequest(target)
		p := curatedPage(target)
		calls := 0
		got, e := findCommonsBuildingPhoto(context.Background(), q, curatedMock(t, target, p, target.qid, &calls))
		wantCalls := 1
		if target.depicts {
			wantCalls = 2
		}
		if got == nil || e != nil || calls != wantCalls || got.CoordinateKind != "building_subject" || got.IdentityBasis != "reviewed_exact_subject" ||
			got.SubjectID != q.ID || got.SourceSHA1 != target.sha1 || got.Lat != q.Lat || got.Lon != q.Lon || got.Author != target.author || strings.Contains(got.Source, "?") {
			t.Fatal(got, e, calls)
		}
		if target.camera != nil && (got.CameraLat == nil || *got.CameraLat != target.camera.Lat || *got.CameraLon != target.camera.Lon) {
			t.Fatal(got)
		}
	}
}

func TestReviewedExteriorRejectsWrongBuildingAndChangedEvidence(t *testing.T) {
	target := reviewedExteriors[1]
	q := curatedRequest(target)
	for _, mutate := range []func(*citymap.ResearchRequest){
		func(q *citymap.ResearchRequest) { q.City = "samui" },
		func(q *citymap.ResearchRequest) { q.Scope = "site" },
		func(q *citymap.ResearchRequest) { q.RetrievalIdentity = &citymap.RetrievalIdentity{Scope: "site"} },
		func(q *citymap.ResearchRequest) { q.PhotoSnapshot = "new" },
		func(q *citymap.ResearchRequest) { q.PhotoSourceURL = "https://www.openstreetmap.org/way/1" },
		func(q *citymap.ResearchRequest) { q.Name = "Adjacent Office" },
		func(q *citymap.ResearchRequest) { q.Address = "1161" },
		func(q *citymap.ResearchRequest) { q.Lat += 0.01 },
	} {
		r := q
		mutate(&r)
		calls := 0
		got, h, e := findCuratedBuildingPhoto(context.Background(), r, curatedMock(t, target, curatedPage(target), target.qid, &calls))
		if got != nil || !h || e != nil || calls != 0 {
			t.Fatal(r, got, h, e, calls)
		}
	}
	for _, mutate := range []func(*commonsPage){
		func(p *commonsPage) { p.PageID++ },
		func(p *commonsPage) { p.Title = "File:Adjacent.jpg" },
		func(p *commonsPage) { p.Categories = nil },
		func(p *commonsPage) { p.ImageInfo[0].SHA1 = "changed" },
		func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["LicenseShortName"] = commonsMeta{Value: "CC BY-SA 4.0"}
		},
		func(p *commonsPage) { p.ImageInfo[0].ExtMetadata["Restrictions"] = commonsMeta{Value: "Restricted"} },
		func(p *commonsPage) { p.ImageInfo[0].ExtMetadata["Artist"] = commonsMeta{Value: "Other author"} },
		func(p *commonsPage) { p.ImageInfo[0].ThumbURL += "&unknown=1" },
		func(p *commonsPage) {
			p.ImageInfo[0].DescriptionURL = "https://commons.wikimedia.org/wiki/File:Adjacent.jpg"
		},
		func(p *commonsPage) { p.Coordinates[0].Lat += 0.01 },
	} {
		p := curatedPage(target)
		mutate(&p)
		calls := 0
		got, h, e := findCuratedBuildingPhoto(context.Background(), q, curatedMock(t, target, p, target.qid, &calls))
		if got != nil || !h || e != nil || calls != 1 {
			t.Fatal(got, h, e, calls)
		}
	}
	calls := 0
	if got, h, e := findCuratedBuildingPhoto(context.Background(), q, curatedMock(t, target, curatedPage(target), "Q1234", &calls)); got != nil || !h || e != nil || calls != 2 {
		t.Fatal(got, h, e, calls)
	}
}

package pictures

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func TestMskDatedExplicitRefresh(t *testing.T) {
	for _, id := range []string{"msk-osm-relation-368313", "msk-osm-relation-2861679", "msk-osm-way-31251336"} {
		p, ok := citymap.FindMskDatedPhotoPin(id)
		if !ok {
			t.Fatal(id)
		}
		req := citymap.ResearchRequest{City: "msk", ID: p.ID, Address: p.Address, Lat: p.Lat, Lon: p.Lon, Scope: "building", ExplicitPhoto: true, PhotoSourceURL: p.SourceURL, PhotoSnapshot: "2026-12-29T00:11:00Z", PhotoFootprintsSHA256: "731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade", PhotoOrigin: "manual"}
		thumb := p.Image
		if strings.HasPrefix(thumb, "https://upload.wikimedia.org/") {
			thumb += "?utm_source=commons.wikimedia.org&utm_campaign=imageinfo&utm_content=thumbnail_unscaled"
		} else {
			thumb += "?utm_source=commons.wikimedia.org&utm_campaign=imageinfo&utm_content=thumbnail"
		}
		page := commonsPage{Title: p.Title, PageID: p.PageID, Categories: []commonsCategory{{Title: p.Category}}, ImageInfo: []commonsImage{{ThumbURL: thumb, DescriptionURL: p.Page, MIME: "image/jpeg", MediaType: "BITMAP", Width: 960, Height: 600, SHA1: p.FileSHA1, ExtMetadata: map[string]commonsMeta{"Artist": {p.Author}, "LicenseShortName": {p.License}, "LicenseUrl": {p.LicenseURL}, "ImageDescription": {p.Description}, "DateTimeOriginal": {p.RawDate}}}}}
		page.Revisions = append(page.Revisions, struct {
			RevID int `json:"revid"`
		}{p.Revision})
		if p.HasCamera {
			page.Coordinates = []commonsCoord{{Lat: p.CameraLat, Lon: p.CameraLon}}
		}
		calls := 0
		client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "GET" || r.URL.Host != "commons.wikimedia.org" || r.URL.Query().Get("titles") != p.Title {
				t.Fatal(r.URL)
			}
			b, _ := json.Marshal(map[string]any{"query": map[string]any{"pages": []commonsPage{page}}})
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(b))), Request: r}, nil
		})}
		got, handled, e := findMskDatedPhoto(context.Background(), req, client)
		if !handled || e != nil || got == nil || !p.MatchesPhoto(got) || calls != 1 {
			t.Fatal(got, handled, e, calls)
		}
		wrong := req
		wrong.PhotoOrigin = "automatic"
		if got, _, _ := findMskDatedPhoto(context.Background(), wrong, client); got != nil || calls != 1 {
			t.Fatal("automatic called provider")
		}
		wrong = req
		wrong.PhotoFootprintsSHA256 = "changed"
		if got, _, _ := findMskDatedPhoto(context.Background(), wrong, client); got != nil || calls != 1 {
			t.Fatal("wrong pack called provider")
		}
		original := page.Revisions[0].RevID
		page.Revisions[0].RevID++
		if got, _, _ := findMskDatedPhoto(context.Background(), req, client); got != nil || calls != 2 {
			t.Fatal("changed revision accepted")
		}
		page.Revisions[0].RevID = original
		page.ImageInfo[0].ExtMetadata["Restrictions"] = commonsMeta{"restricted"}
		if got, _, _ := findMskDatedPhoto(context.Background(), req, client); got != nil || calls != 3 {
			t.Fatal("changed restrictions accepted")
		}
	}
}

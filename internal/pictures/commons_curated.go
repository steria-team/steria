package pictures

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

// Narrow curated crosswalk from two immutable OSM building snapshots to
// independently visually-reviewed exact exterior files. Never loosen the
// generic camera-distance, name/address or exterior checks for other files.
type reviewedExterior struct {
	city, id, sourceURL, snapshot, name, address, qid string
	minLat, maxLat, minLon, maxLon                    float64
	file, category, sha1, author, description         string
	pageID                                            int
	depicts                                           bool
	camera                                            *commonsCoord
}

var reviewedExteriors = []reviewedExterior{
	{
		city: "msk", id: "msk-osm-relation-3062892", sourceURL: "https://www.openstreetmap.org/relation/3062892", snapshot: "2026-12-29T00:11:00Z",
		name: "Манеж", address: "Манежная площадь, 1", qid: "Q1889165",
		minLat: 55.7526382, maxLat: 55.7542904, minLon: 37.6115347, maxLon: 37.6131167,
		file: "File:Moscow Manege - 2024.jpg", category: "Category:Moscow Manege", sha1: "9eae542c8d58e828a7233a77f257536c3ca3a27c",
		author: "Юрий Д.К.", description: "Moscow Manege", pageID: 152999027,
	},
	{
		city: "bangkok", id: "bangkok-osm-way-231293478", sourceURL: "https://www.openstreetmap.org/way/231293478", snapshot: "2026-12-26T00:00:00Z",
		name: "ไปรษณีย์กลาง", address: "1160, ถนนเจริญกรุง, 10500", qid: "Q29927930",
		minLat: 13.7266378, maxLat: 13.7275675, minLon: 100.5149512, maxLon: 100.5157115,
		file: "File:Bangkok General Post Office 07.23.jpg", category: "Category:General Post Office, Bangkok", sha1: "f3b64ac19e5d6ee25498d59de8bc52943c9d7c17",
		author: "Supanut Arunoprayote", pageID: 134127124, depicts: true, camera: &commonsCoord{Lat: 13.727142, Lon: 100.515823},
	},
}

func (t reviewedExterior) match(req citymap.ResearchRequest) bool {
	return req.ExplicitPhoto && req.Scope == "building" && (req.RetrievalIdentity == nil || req.RetrievalIdentity.Scope == "building") &&
		req.City == t.city && req.ID == t.id && req.PhotoSourceURL == t.sourceURL && req.PhotoSnapshot == t.snapshot &&
		req.Name == t.name && req.Address == t.address && req.Lat >= t.minLat && req.Lat <= t.maxLat && req.Lon >= t.minLon && req.Lon <= t.maxLon
}

func findCuratedBuildingPhoto(ctx context.Context, req citymap.ResearchRequest, client *http.Client) (*citymap.LicensedPhoto, bool, error) {
	for _, t := range reviewedExteriors {
		if req.ID != t.id {
			continue
		}
		// An existing curated target never falls back to an unreviewed file on
		// mismatch, revoked license, changed hash or provider failure.
		if !t.match(req) {
			req.Trace.Photos([]citymap.TracePhoto{{Decision: "rejected", Reason: "photo_identity_mismatch"}})
			return nil, true, nil
		}
		p, e := reviewExterior(ctx, req, client, t)
		return p, true, e
	}
	return nil, false, nil
}

func reviewExterior(ctx context.Context, req citymap.ResearchRequest, client *http.Client, t reviewedExterior) (*citymap.LicensedPhoto, error) {
	params := url.Values{"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "maxlag": {"5"},
		"titles": {t.file}, "prop": {"coordinates|imageinfo|categories"}, "cllimit": {"100"},
		"iiprop": {"url|size|mime|mediatype|extmetadata|sha1"}, "iiurlwidth": {"960"},
		"iiextmetadatafilter": {"Artist|LicenseShortName|LicenseUrl|ImageDescription|Restrictions"},
	}
	pages, e := queryCommonsPhotos(ctx, client, params)
	if e != nil {
		return nil, e
	}
	decision := citymap.TracePhoto{Decision: "rejected", Reason: "photo_identity_mismatch"}
	defer func() { req.Trace.Photos([]citymap.TracePhoto{decision}) }()
	if len(pages) != 1 || pages[0].Title != t.file || pages[0].PageID != t.pageID || len(pages[0].ImageInfo) != 1 {
		return nil, nil
	}
	page := pages[0]
	i := page.ImageInfo[0]
	m := i.ExtMetadata
	decision.Page = i.DescriptionURL
	if i.SHA1 != t.sha1 || i.MediaType != "BITMAP" || i.MIME != "image/jpeg" || i.Width < 300 || i.Height < 300 {
		return nil, nil
	}
	category := false
	for _, c := range page.Categories {
		if c.Title == t.category {
			category = true
			break
		}
	}
	if !category {
		return nil, nil
	}
	// License and authorship are rechecked from live official metadata before
	// use. The known file hash pins the human-reviewed visual content.
	license, licenseURL := photoText(m["LicenseShortName"].Value), photoText(m["LicenseUrl"].Value)
	decision.License = license
	if license != "CC BY 4.0" || !permittedCommonsLicense(license, licenseURL) || photoText(m["Restrictions"].Value) != "" {
		decision.Reason = "license_not_permissive"
		return nil, nil
	}
	artist := photoText(m["Artist"].Value)
	if t.depicts {
		// A verified author template may contain long notices. Store only
		// the pinned credit, after the exact contributor and user link agree.
		if !strings.Contains(artist, t.author) || !strings.Contains(m["Artist"].Value, `title="User:Supanut Arunoprayote"`) {
			decision.Reason = "missing_author"
			return nil, nil
		}
	} else if artist != t.author || photoText(m["ImageDescription"].Value) != t.description {
		return nil, nil
	}
	source := normalizeCommonsThumb(i.ThumbURL)
	if source == "" || !safeCommonsPhotoURLs(source, i.DescriptionURL) || !sameCommonsFile(t.file, source, i.DescriptionURL) ||
		!strings.HasPrefix(source, "https://thumb.wikimedia.org/wikipedia/commons/thumb/") || !strings.Contains(source, "/960px-") {
		decision.Reason = "invalid_photo_url"
		return nil, nil
	}
	var cameraLat, cameraLon *float64
	if t.camera != nil {
		if len(page.Coordinates) != 1 || math.Abs(page.Coordinates[0].Lat-t.camera.Lat) > 0.000001 || math.Abs(page.Coordinates[0].Lon-t.camera.Lon) > 0.000001 {
			return nil, nil
		}
		lat, lon := page.Coordinates[0].Lat, page.Coordinates[0].Lon
		cameraLat, cameraLon = &lat, &lon
	} else if len(page.Coordinates) != 0 {
		return nil, nil
	}
	if t.depicts {
		matches, e := commonsExactDepicts(ctx, client, t.pageID, t.qid)
		if e != nil {
			return nil, e
		}
		if !matches {
			return nil, nil
		}
	}
	decision.Decision, decision.Reason = "accepted", "reviewed_exact_subject"
	return &citymap.LicensedPhoto{
		Source: source, Page: i.DescriptionURL, Author: t.author, License: license, LicenseURL: canonicalCommonsLicenseURL(license, licenseURL), CheckedAt: time.Now().UTC().Format(time.RFC3339),
		Lat: req.Lat, Lon: req.Lon, CoordinateKind: "building_subject", IdentityBasis: "reviewed_exact_subject", SubjectID: req.ID, SourceSHA1: t.sha1, CameraLat: cameraLat, CameraLon: cameraLon,
	}, nil
}

func commonsExactDepicts(ctx context.Context, client *http.Client, pageID int, qid string) (matched bool, err error) {
	const operation = "depicts"
	finish, blocked := beginCommons(ctx, operation, false)
	if blocked.Code != "" {
		return false, blocked
	}
	defer func() {
		f := finish(citymap.PhotoFailureFor(err), err == nil)
		if f.Code != "" {
			err = f
		}
	}()
	id := fmt.Sprintf("M%d", pageID)
	params := url.Values{"action": {"wbgetentities"}, "format": {"json"}, "ids": {id}, "props": {"claims"}, "maxlag": {"5"}}
	request, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://commons.wikimedia.org/w/api.php?"+params.Encode(), nil)
	if e != nil {
		return false, citymap.PhotoFailure{Code: "commons_http_error", Detail: "request", Operation: operation}
	}
	request.Header.Set("User-Agent", "Steria/1.0 (building architecture research; https://github.com/steria-team/steria)")
	copy := *client
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, e := copy.Do(request)
	if e != nil {
		return false, commonsTransportFailure(e, operation)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return false, commonsResponseError(resp, operation)
	}
	var data struct {
		Error    json.RawMessage
		Entities map[string]struct {
			Type, ID   string
			Statements map[string]json.RawMessage
		}
	}
	if f := decodeCommonsMetadata(ctx, resp, operation, &data); f.Code != "" {
		return false, f
	}
	if len(data.Error) > 0 && string(data.Error) != "null" {
		return false, commonsObservedFailure(commonsAPIFailure(data.Error, resp.StatusCode), resp, operation)
	}
	if data.Entities == nil {
		return false, invalidCommonsResponse(resp, operation)
	}
	entity, ok := data.Entities[id]
	if !ok || len(data.Entities) != 1 || entity.Type != "mediainfo" || entity.ID != id {
		return false, nil
	}
	var claims []struct {
		Rank     string
		MainSnak struct {
			SnakType, Property string
			DataValue          struct{ Value struct{ ID string } }
		}
	}
	if json.Unmarshal(entity.Statements["P180"], &claims) != nil {
		return false, nil
	}
	// Exactly one current non-deprecated subject; a multi-subject or changed
	// statement needs another review, not a nearby-camera assumption.
	return len(claims) == 1 && (claims[0].Rank == "normal" || claims[0].Rank == "preferred") &&
		claims[0].MainSnak.SnakType == "value" && claims[0].MainSnak.Property == "P180" && claims[0].MainSnak.DataValue.Value.ID == qid, nil
}

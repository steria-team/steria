package pictures

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

// Only an explicit manual refresh of the pinned dated display-only source
// may renew it. Automatic discovery and the paid discovery path do not.
func findMskDatedPhoto(ctx context.Context, req citymap.ResearchRequest, client *http.Client) (*citymap.LicensedPhoto, bool, error) {
	pin, ok := citymap.FindMskDatedPhotoPin(req.ID)
	if !ok {
		return nil, false, nil
	}
	if !pin.Matches(req) || req.PhotoOrigin != "manual" || req.AllowYandexPhotoDiscovery {
		return nil, true, nil
	}
	params := url.Values{"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "maxlag": {"5"},
		"titles": {pin.Title}, "prop": {"coordinates|imageinfo|categories|revisions"}, "cllimit": {"100"}, "rvprop": {"ids"},
		"iiprop": {"url|size|mime|mediatype|extmetadata|sha1"}, "iiurlwidth": {"960"},
		"iiextmetadatafilter": {"Artist|LicenseShortName|LicenseUrl|ImageDescription|Restrictions|DateTimeOriginal"}}
	pages, e := queryCommonsPhotos(ctx, client, params)
	if e != nil {
		return nil, true, e
	}
	decision := citymap.TracePhoto{Decision: "rejected", Reason: "photo_identity_mismatch"}
	defer func() { req.Trace.Photos([]citymap.TracePhoto{decision}) }()
	if len(pages) != 1 || pages[0].Title != pin.Title || pages[0].PageID != pin.PageID || len(pages[0].ImageInfo) != 1 ||
		len(pages[0].Revisions) != 1 || pages[0].Revisions[0].RevID != pin.Revision {
		return nil, true, nil
	}
	page := pages[0]
	i := page.ImageInfo[0]
	m := i.ExtMetadata
	if i.SHA1 != pin.FileSHA1 || i.MediaType != "BITMAP" || i.MIME != "image/jpeg" || i.Width < 300 || i.Height < 300 {
		return nil, true, nil
	}
	category := false
	for _, c := range page.Categories {
		if c.Title == pin.Category {
			category = true
			break
		}
	}
	if !category {
		return nil, true, nil
	}
	license, licenseURL := photoText(m["LicenseShortName"].Value), photoText(m["LicenseUrl"].Value)
	decision.License = license
	decision.Page = i.DescriptionURL
	licensed := permittedCommonsDisplayLicense(license, licenseURL) || (pin.License == "CC BY 4.0" && license == pin.License && permittedCommonsLicense(license, licenseURL))
	if !licensed || license != pin.License ||
		strings.TrimSuffix(licenseURL, "/") != strings.TrimSuffix(pin.LicenseURL, "/") || photoText(m["Restrictions"].Value) != "" {
		decision.Reason = "license_not_permissive"
		return nil, true, nil
	}
	if photoText(m["Artist"].Value) != pin.Author || photoText(m["ImageDescription"].Value) != pin.Description ||
		photoText(m["DateTimeOriginal"].Value) != pin.RawDate {
		return nil, true, nil
	}
	if pin.HasCamera {
		if len(page.Coordinates) != 1 || math.Abs(page.Coordinates[0].Lat-pin.CameraLat) > 1e-6 || math.Abs(page.Coordinates[0].Lon-pin.CameraLon) > 1e-6 {
			return nil, true, nil
		}
	} else if len(page.Coordinates) != 0 {
		return nil, true, nil
	}
	source := normalizeCommonsThumb(i.ThumbURL)
	// The 900px original is returned by Commons as an unscaled thumbnail.
	// Only the exact independently reviewed original URL may use this exception.
	if i.ThumbURL == pin.Image+"?utm_source=commons.wikimedia.org&utm_campaign=imageinfo&utm_content=thumbnail_unscaled" {
		source = pin.Image
	}
	if source != pin.Image || i.DescriptionURL != pin.Page || !safeCommonsPhotoURLs(source, pin.Page) || !sameCommonsFile(pin.Title, source, pin.Page) {
		decision.Reason = "invalid_photo_url"
		return nil, true, nil
	}
	decision.Decision, decision.Reason = "accepted", "reviewed_exact_subject"
	return pin.Licensed(time.Now().UTC()), true, nil
}

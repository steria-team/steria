package pictures

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

// CommonsFile asks Wikimedia Commons about one file that the owner has chosen.
// Nothing of it is a condition: unknown fields stay empty.
func CommonsFile(ctx context.Context, title string) (*citymap.LicensedPhoto, error) {
	return commonsFile(ctx, title, http.DefaultClient)
}

func commonsFile(ctx context.Context, title string, client *http.Client) (*citymap.LicensedPhoto, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	pages, err := queryCommonsPhotos(ctx, client, url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "maxlag": {"5"},
		"titles": {title}, "prop": {"imageinfo"}, "iiprop": {"url|size|mime|mediatype|extmetadata"},
		"iiurlwidth": {"960"}, "iiextmetadatafilter": {"Artist|LicenseShortName|LicenseUrl"},
	})
	if err != nil || len(pages) != 1 || len(pages[0].ImageInfo) != 1 {
		return nil, err
	}
	info := pages[0].ImageInfo[0]
	license := photoText(info.ExtMetadata["LicenseShortName"].Value)
	return &citymap.LicensedPhoto{
		Source: info.ThumbURL, Author: photoText(info.ExtMetadata["Artist"].Value), License: license,
		LicenseURL: canonicalCommonsLicenseURL(license, photoText(info.ExtMetadata["LicenseUrl"].Value)),
	}, nil
}

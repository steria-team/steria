package pictures

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

// Commons metadata is public and explicitly licensed. A geosearch candidate
// is not enough: both proximity and exact building identity in file metadata
// are required, and a file without a supported adaptation license is omitted.
type commonsCoord struct{ Lat, Lon float64 }
type commonsMeta struct{ Value string }
type commonsImage struct {
	ThumbURL       string `json:"thumburl"`
	DescriptionURL string `json:"descriptionurl"`
	MIME           string `json:"mime"`
	MediaType      string `json:"mediatype"`
	Width, Height  int
	ExtMetadata    map[string]commonsMeta `json:"extmetadata"`
}
type commonsPage struct {
	Title       string
	Coordinates []commonsCoord
	ImageInfo   []commonsImage
}

func findCommonsPhoto(ctx context.Context, req citymap.ResearchRequest, client *http.Client) (*citymap.LicensedPhoto, error) {
	if req.City != "samui" || req.Lat == 0 || req.Lon == 0 || req.Name == "" && req.Address == "" {
		return nil, nil
	}
	params := url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"},
		"generator": {"geosearch"}, "ggscoord": {fmt.Sprintf("%.6f|%.6f", req.Lat, req.Lon)},
		"ggsradius": {"100"}, "ggsnamespace": {"6"}, "ggslimit": {"12"},
		"prop": {"coordinates|imageinfo"}, "iiprop": {"url|size|mime|mediatype|extmetadata"},
		"iiurlwidth": {"960"}, "iiextmetadatafilter": {"Artist|LicenseShortName|LicenseUrl|ImageDescription|Restrictions"},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://commons.wikimedia.org/w/api.php?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Steria/1.0 (building architecture research; https://github.com/steria-team/steria)")
	copy := *client
	copy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || req.URL.Scheme != "https" || req.URL.Hostname() != "commons.wikimedia.org" || req.URL.Port() != "" {
			return fmt.Errorf("restricted Commons redirect")
		}
		return nil
	}
	response, err := copy.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("Commons metadata status %d", response.StatusCode)
	}
	var payload struct {
		Query struct{ Pages []commonsPage }
		Error json.RawMessage
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	if len(payload.Error) > 0 && string(payload.Error) != "null" {
		return nil, fmt.Errorf("Commons metadata error")
	}
	return chooseCommonsPhoto(req, payload.Query.Pages), nil
}

func distanceMeters(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	const earth = 6371000
	dlat, dlon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dlat/2)*math.Sin(dlat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dlon/2)*math.Sin(dlon/2)
	return earth * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(max(0, 1-a)))
}

func photoText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tags.ReplaceAllString(s, " "))), " ")
}

func exactPhotoIdentity(req citymap.ResearchRequest, text string) bool {
	text = cleanFeatureText(text)
	name, address := cleanFeatureText(req.Name), cleanFeatureText(req.Address)
	if name == "" && address == "" {
		return false
	}
	// Both metadata labels must agree where supplied. Never use a nearby
	// hotel with a similar name or photos of the surrounding beach.
	if name != "" && (len([]rune(name)) < 5 || !strings.Contains(text, name)) {
		return false
	}
	if address != "" && (len([]rune(address)) < 5 || !strings.Contains(text, address)) {
		return false
	}
	if name == "" && !strings.ContainsAny(address, "0123456789") {
		return false
	}
	return true
}

func permittedCommonsLicense(name, link string) bool {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() != "creativecommons.org" || u.User != nil {
		return false
	}
	prefix := strings.TrimSuffix(u.Path, "/")
	switch name {
	case "CC0":
		return prefix == "/publicdomain/zero/1.0"
	case "Public domain":
		return prefix == "/publicdomain/mark/1.0"
	case "CC BY 2.0", "CC BY 2.5", "CC BY 3.0", "CC BY 4.0":
		return prefix == "/licenses/by/"+strings.TrimPrefix(name, "CC BY ")
	}
	// ShareAlike, noncommercial, no-derivatives and unknown licenses are not
	// used for AI-rendered adaptations by this feature.
	return false
}

func safeCommonsPhotoURLs(source, page string) bool {
	s, e := url.Parse(source)
	if e != nil || s.Scheme != "https" || s.Hostname() != "upload.wikimedia.org" || s.User != nil || s.Port() != "" || !strings.HasPrefix(s.Path, "/wikipedia/commons/") {
		return false
	}
	p, e := url.Parse(page)
	return e == nil && p.Scheme == "https" && p.Hostname() == "commons.wikimedia.org" && p.Port() == "" && p.User == nil && strings.HasPrefix(p.Path, "/wiki/File:")
}

func chooseCommonsPhoto(req citymap.ResearchRequest, pages []commonsPage) *citymap.LicensedPhoto {
	var chosen *citymap.LicensedPhoto
	closest := 40.0
	for _, p := range pages {
		if !strings.HasPrefix(p.Title, "File:") || len(p.ImageInfo) != 1 {
			continue
		}
		i := p.ImageInfo[0]
		if i.MediaType != "BITMAP" || i.MIME != "image/jpeg" && i.MIME != "image/png" || i.Width < 300 || i.Height < 300 || !safeCommonsPhotoURLs(i.ThumbURL, i.DescriptionURL) {
			continue
		}
		m := i.ExtMetadata
		license, licenseURL := photoText(m["LicenseShortName"].Value), photoText(m["LicenseUrl"].Value)
		artist := photoText(m["Artist"].Value)
		// An explicit attribution and a matching license deed are required.
		if !permittedCommonsLicense(license, licenseURL) || artist == "" || len([]rune(artist)) > 160 || photoText(m["Restrictions"].Value) != "" {
			continue
		}
		if !exactPhotoIdentity(req, p.Title+" "+m["ImageDescription"].Value) {
			continue
		}
		for _, coord := range p.Coordinates {
			distance := distanceMeters(req.Lat, req.Lon, coord.Lat, coord.Lon)
			if math.IsNaN(distance) || distance > closest {
				continue
			}
			closest = distance
			chosen = &citymap.LicensedPhoto{Source: i.ThumbURL, Page: i.DescriptionURL, Author: artist, License: license, LicenseURL: strings.Replace(licenseURL, "http://", "https://", 1), CheckedAt: time.Now().UTC().Format(time.RFC3339), Lat: coord.Lat, Lon: coord.Lon}
		}
	}
	return chosen
}

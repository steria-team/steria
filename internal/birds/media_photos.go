package birds

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const inatV1 = "https://api.inaturalist.org/v1/"

type naturePhoto struct {
	ID               int
	URL, Attribution string
	Author           string `json:"attribution_name"`
	License          string `json:"license_code"`
	Hidden           bool
}
type natureTaxon struct {
	ID         int
	Name, Rank string
	Preferred  string      `json:"preferred_common_name"`
	Default    naturePhoto `json:"default_photo"`
	Ancestors  []natureTaxon
}

func inatPhoto(p naturePhoto) (Media, bool) {
	if p.ID <= 0 || p.Hidden {
		return Media{}, false
	}
	u, err := url.Parse(p.URL)
	if err != nil || !safeBirdMedia(u) || !(strings.HasSuffix(u.Hostname(), ".inaturalist.org") || strings.HasPrefix(u.Hostname(), "inaturalist-open-data.")) || !strings.Contains(u.Path, "/photos/"+strconv.Itoa(p.ID)+"/square.") {
		return Media{}, false
	}
	code := strings.ToLower(p.License)
	var link, label string
	switch code {
	case "cc0":
		label = "CC0"
		link = "https://creativecommons.org/publicdomain/zero/1.0/"
	case "cc-by", "cc-by-nc":
		label = "CC " + strings.ToUpper(code[3:])
		link = "https://creativecommons.org/licenses/" + code[3:] + "/4.0/"
	default:
		return Media{}, false
	}
	author := strings.TrimSpace(p.Author)
	if author == "" {
		author, _, _ = strings.Cut(p.Attribution, ", some rights reserved")
		author, _, _ = strings.Cut(author, ", no rights reserved")
		author = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(author, "(c) "), "© "))
	}
	if author == "" || strings.EqualFold(author, "anonymous") {
		return Media{}, false
	}
	// Both derivatives contain the entire frame, unlike the default square.
	u.Path = strings.Replace(u.Path, "/square.", "/medium.", 1)
	mid := u.String()
	u.Path = strings.Replace(u.Path, "/medium.", "/small.", 1)
	return Media{URL: mid, ThumbnailURL: u.String(), Author: author, Source: "iNaturalist", SourceURL: "https://www.inaturalist.org/photos/" + strconv.Itoa(p.ID), License: label, LicenseURL: link, Type: "photo"}, true
}
func (m *MediaService) photos(ctx context.Context, sci string, r *MediaResult) error {
	var taxa struct{ Results []natureTaxon }
	if err := m.read(ctx, "inaturalist", inatV1+"taxa", url.Values{"q": {sci}, "rank": {"species"}, "locale": {"ru"}}, &taxa); err != nil {
		return err
	}
	if taxa.Results == nil {
		return errMedia
	}
	var photos []naturePhoto
	for _, t := range taxa.Results {
		if t.ID <= 0 || !strings.EqualFold(t.Name, sci) || t.Rank != "species" {
			continue
		}
		r.TaxonID = t.ID
		r.Russian = russian(t.Preferred)
		photos = append(photos, t.Default)
		for _, a := range t.Ancestors {
			if a.Rank == "family" {
				r.Family = russian(a.Preferred)
			}
		}
		break
	}
	if r.TaxonID == 0 {
		r.markChecked("iNaturalist")
		return nil
	}
	var obs struct {
		Results []struct {
			Photos []naturePhoto
			Taxon  natureTaxon
		}
	}
	q := url.Values{"taxon_id": {strconv.Itoa(r.TaxonID)}, "place_id": {"6967"}, "quality_grade": {"research"}, "photo_license": {"cc0,cc-by,cc-by-nc"}, "order_by": {"votes"}, "per_page": {"12"}}
	result := m.read(ctx, "inaturalist", inatV1+"observations", q, &obs)
	if obs.Results == nil {
		result = errMedia
	}
	if result == nil {
		r.markChecked("iNaturalist")
	}
	for _, o := range obs.Results {
		if o.Taxon.ID == r.TaxonID {
			photos = append(photos, o.Photos...)
		}
	}
	seen := map[int]bool{}
	for _, photo := range photos {
		if _, ok := inatPhoto(photo); !ok && photo.ID > 0 {
			r.exclude("https://www.inaturalist.org/photos/" + strconv.Itoa(photo.ID))
		}
	}
	for _, photo := range photos {
		if seen[photo.ID] {
			continue
		}
		v, ok := inatPhoto(photo)
		if !ok || r.excluded[v.SourceURL] {
			continue
		}
		seen[photo.ID] = true
		saved, err := m.save(ctx, sci, v, false, r.reused)
		if err != nil {
			result = err
			continue
		}
		r.Photos = append(r.Photos, saved)
		if len(r.Photos) == 5 {
			break
		}
	}
	return result
}

var ccPattern = regexp.MustCompile(`^https?://(?:www\.)?creativecommons\.org/licenses/(by(?:-nc)?(?:-nd|-sa)?)/([1-4]\.0|2\.5)/?$`)

func creativeCommons(s string) (string, string) {
	s = strings.ToLower(strings.TrimSpace(s))
	// A scheme-relative license is a URL reference, not a new license.
	// Apply the same exact host/path allowlist after resolving to HTTPS.
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	parts := ccPattern.FindStringSubmatch(s)
	if len(parts) == 0 {
		return "", ""
	}
	return "CC " + strings.ToUpper(parts[1]) + " " + parts[2], "https://creativecommons.org/licenses/" + parts[1] + "/" + parts[2] + "/"
}

var tags = regexp.MustCompile("<[^>]+>")

// Commons fallback requires an exact taxon in structured categories and an
// individually licensed file. A full-text search hit alone is insufficient.
func (m *MediaService) commons(ctx context.Context, sci string, r *MediaResult) error {
	if m.bucket == nil {
		return nil
	}
	var answer struct {
		BatchComplete *string `json:"batchcomplete"`
		Error         any     `json:"error"`
		Query         struct {
			Pages map[string]struct {
				ImageInfo []struct {
					URL, ThumbURL, DescriptionURL string
					ExtMetadata                   map[string]struct{ Value string }
				}
			}
		}
	}
	q := url.Values{"action": {"query"}, "format": {"json"}, "generator": {"categorymembers"}, "gcmtitle": {"Category:" + sci}, "gcmtype": {"file"}, "gcmlimit": {"12"}, "prop": {"imageinfo"}, "iiprop": {"url|extmetadata"}, "iiurlwidth": {"330"}}
	if err := m.read(ctx, "commons", "https://commons.wikimedia.org/w/api.php", q, &answer); err != nil {
		return err
	}
	if answer.Error != nil || answer.Query.Pages == nil && answer.BatchComplete == nil {
		return errMedia
	}
	r.markChecked("Wikimedia Commons")
	for _, page := range answer.Query.Pages {
		for _, v := range page.ImageInfo {
			author := strings.TrimSpace(html.UnescapeString(tags.ReplaceAllString(v.ExtMetadata["Artist"].Value, "")))
			label, link := creativeCommons(v.ExtMetadata["LicenseUrl"].Value)
			if label == "" || author == "" || !strings.HasPrefix(v.DescriptionURL, "https://commons.wikimedia.org/wiki/File:") || !strings.HasPrefix(v.URL, "https://upload.wikimedia.org/") || !strings.HasPrefix(v.ThumbURL, "https://upload.wikimedia.org/") {
				continue
			}
			if !strings.HasSuffix(strings.ToLower(v.URL), ".jpg") && !strings.HasSuffix(strings.ToLower(v.URL), ".jpeg") {
				continue
			}
			image, err := m.save(ctx, sci, Media{URL: v.URL, ThumbnailURL: v.ThumbURL, Source: "Wikimedia Commons", SourceURL: v.DescriptionURL, Author: author, License: label, LicenseURL: link, Type: "photo"}, false, r.reused)
			if err != nil {
				return err
			}
			r.Photos = append(r.Photos, image)
			return nil
		}
	}
	return nil
}
func licensedBirdMedia(v Media) bool {
	if v.Source == "iNaturalist" {
		switch v.License {
		case "CC0":
			return v.LicenseURL == "https://creativecommons.org/publicdomain/zero/1.0/"
		case "CC BY", "CC BY-NC":
			return v.LicenseURL == "https://creativecommons.org/licenses/"+strings.ToLower(strings.TrimPrefix(v.License, "CC "))+"/4.0/"
		}
		return false
	}
	label, _ := creativeCommons(v.LicenseURL)
	return (v.Source == "xeno-canto" || v.Source == "Wikimedia Commons") && label != "" && (v.License == label || strings.HasPrefix(label, v.License+" ") && strings.Count(v.License, " ") == 1)
}

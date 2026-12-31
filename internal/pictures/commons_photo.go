package pictures

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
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
	SHA1           string                 `json:"sha1"`
}
type commonsCategory struct{ Title string }
type commonsPage struct {
	Title       string
	PageID      int `json:"pageid"`
	Categories  []commonsCategory
	Coordinates []commonsCoord
	ImageInfo   []commonsImage
	Revisions   []struct {
		RevID int `json:"revid"`
	}
}

func findCommonsPhoto(ctx context.Context, req citymap.ResearchRequest, client *http.Client) (*citymap.LicensedPhoto, error) {
	if req.City != "samui" || req.Lat == 0 || req.Lon == 0 || req.Name == "" && req.Address == "" {
		reason := "photo_identity_mismatch"
		if req.Lat == 0 || req.Lon == 0 {
			reason = "missing_coordinates"
		}
		req.Trace.Photos([]citymap.TracePhoto{{Decision: "rejected", Reason: reason}})
		return nil, nil
	}
	params := url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "maxlag": {"5"},
		"generator": {"geosearch"}, "ggscoord": {fmt.Sprintf("%.6f|%.6f", req.Lat, req.Lon)},
		"ggsradius": {"100"}, "ggsnamespace": {"6"}, "ggslimit": {"12"},
		"prop": {"coordinates|imageinfo"}, "iiprop": {"url|size|mime|mediatype|extmetadata"},
		"iiurlwidth": {"960"}, "iiextmetadatafilter": {"Artist|LicenseShortName|LicenseUrl|ImageDescription|Restrictions"},
	}
	pages, err := queryCommonsPhotos(ctx, client, params)
	if err != nil {
		return nil, err
	}
	return chooseCommonsPhoto(req, pages), nil
}

func queryCommonsPhotos(ctx context.Context, client *http.Client, params url.Values) (pages []commonsPage, err error) {
	operation := commonsOperation(params)
	finish, blocked := beginCommons(ctx, operation, false)
	if blocked.Code != "" {
		return nil, blocked
	}
	defer func() {
		f := finish(citymap.PhotoFailureFor(err), err == nil)
		if f.Code != "" {
			err = f
		}
	}()
	request, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://commons.wikimedia.org/w/api.php?"+params.Encode(), nil)
	if e != nil {
		return nil, citymap.PhotoFailure{Code: "commons_http_error", Detail: "request", Operation: operation}
	}
	request.Header.Set("User-Agent", "Steria/1.0 (building architecture research; https://github.com/steria-team/steria)")
	copy := *client
	copy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || req.URL.Scheme != "https" || req.URL.Hostname() != "commons.wikimedia.org" || req.URL.Port() != "" {
			return citymap.PhotoFailure{Code: "commons_redirect_denied", Detail: "redirect", Operation: operation}
		}
		return nil
	}
	response, e := copy.Do(request)
	if e != nil {
		return nil, commonsTransportFailure(e, operation)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, commonsResponseError(response, operation)
	}
	var payload struct {
		Query         *struct{ Pages json.RawMessage }
		Error         json.RawMessage
		BatchComplete json.RawMessage `json:"batchcomplete"`
	}
	if f := decodeCommonsMetadata(ctx, response, operation, &payload); f.Code != "" {
		return nil, f
	}
	if len(payload.Error) > 0 && string(payload.Error) != "null" {
		return nil, commonsObservedFailure(commonsAPIFailure(payload.Error, response.StatusCode), response, operation)
	}
	// MediaWiki can report a valid empty result using batchcomplete:true or
	// the legacy empty string with no query object. Null/arbitrary envelopes
	// are not a confirmed healthy metadata response.
	if payload.Query == nil {
		if string(payload.BatchComplete) == "true" || string(payload.BatchComplete) == `""` {
			return nil, nil
		}
		return nil, invalidCommonsResponse(response, operation)
	}
	if len(payload.Query.Pages) == 0 {
		return nil, nil
	}
	if string(payload.Query.Pages) == "null" || json.Unmarshal(payload.Query.Pages, &pages) != nil {
		return nil, invalidCommonsResponse(response, operation)
	}
	return pages, nil
}

// Interpret an exact allowlisted structured MediaWiki error.code only.
func commonsAPIFailure(raw json.RawMessage, status int) citymap.PhotoFailure {
	var e struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return citymap.PhotoFailure{Code: "commons_invalid_response", Status: status, Detail: "json"}
	}
	code := "commons_api_error"
	api := "other"
	switch e.Code {
	case "maxlag":
		code = "commons_maxlag"
		api = e.Code
	case "ratelimited", "throttled":
		code = "commons_rate_limited"
		api = e.Code
	case "readapidenied", "permissiondenied", "badtoken", "notloggedin":
		code = "commons_auth"
		api = e.Code
	case "readonly", "internal_api_error", "backend-failure":
		code = "commons_unavailable"
		api = e.Code
	case "badvalue", "missingparam", "invalidparammix", "invalidtitle", "unknown_action", "paramvalidator-badvalue":
		code = "commons_request_invalid"
		api = e.Code
	}
	if citymap.CommonsSearchCode(e.Code) {
		api = e.Code
	}
	return citymap.PhotoFailure{Code: code, Status: status, APICode: api, Detail: "api_code"}
}

func commonsHTTPFailure(status int) citymap.PhotoFailure {
	code := "commons_http_error"
	switch {
	case status == 429:
		code = "commons_rate_limited"
	case status == 401 || status == 403:
		code = "commons_auth"
	case status >= 500 && status <= 599:
		code = "commons_unavailable"
	case status >= 300 && status <= 399:
		code = "commons_redirect_denied"
	}
	return citymap.PhotoFailure{Code: code, Status: status, Detail: "http"}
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
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() != "creativecommons.org" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	prefix := strings.TrimSuffix(u.Path, "/")
	if name == "CC0" && prefix == "/publicdomain/zero/1.0/deed.en" {
		prefix = "/publicdomain/zero/1.0"
	}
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

// The current Wikimedia API uses the dedicated thumb domain and appends
// these three fixed analytics parameters. Strip only the exact observed
// parameters; reject any other query, fragment or host.
func permittedCommonsDisplayLicense(name, link string) bool {
	u, e := url.Parse(link)
	if e != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() != "creativecommons.org" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	switch name {
	case "CC BY-SA 1.0", "CC BY-SA 2.0", "CC BY-SA 2.5", "CC BY-SA 3.0", "CC BY-SA 4.0":
		return strings.TrimSuffix(u.Path, "/") == "/licenses/by-sa/"+strings.TrimPrefix(name, "CC BY-SA ")
	}
	return false
}

func canonicalCommonsLicenseURL(license, raw string) string {
	if license == "CC0" && permittedCommonsLicense(license, raw) {
		return "https://creativecommons.org/publicdomain/zero/1.0/"
	}
	return strings.Replace(raw, "http://", "https://", 1)
}

func normalizeCommonsThumb(raw string) string {
	s, e := url.Parse(raw)
	if e != nil || s.Scheme != "https" || s.User != nil || s.Port() != "" || s.Fragment != "" ||
		(s.Hostname() != "upload.wikimedia.org" || !strings.HasPrefix(s.Path, "/wikipedia/commons/")) &&
			(s.Hostname() != "thumb.wikimedia.org" || !strings.HasPrefix(s.Path, "/wikipedia/commons/thumb/")) {
		return ""
	}
	if s.RawQuery != "" {
		q, err := url.ParseQuery(s.RawQuery)
		if err != nil || len(q) != 3 || len(q["utm_source"]) != 1 || q.Get("utm_source") != "commons.wikimedia.org" ||
			len(q["utm_campaign"]) != 1 || q.Get("utm_campaign") != "imageinfo" ||
			len(q["utm_content"]) != 1 || q.Get("utm_content") != "thumbnail" {
			return ""
		}
		s.RawQuery = ""
	}
	return s.String()
}

func safeCommonsPhotoURLs(source, page string) bool {
	if normalizeCommonsThumb(source) == "" {
		return false
	}
	p, e := url.Parse(page)
	return e == nil && p.Scheme == "https" && p.Hostname() == "commons.wikimedia.org" && p.Port() == "" && p.User == nil && strings.HasPrefix(p.Path, "/wiki/File:")
}

func chooseCommonsPhoto(req citymap.ResearchRequest, pages []commonsPage) *citymap.LicensedPhoto {
	chosen, decisions := selectCommonsPhoto(req, pages, func(p commonsPage) bool {
		return exactPhotoIdentity(req, p.Title+" "+p.ImageInfo[0].ExtMetadata["ImageDescription"].Value)
	}, false)
	req.Trace.Photos(decisions)
	return chosen
}

func selectCommonsPhoto(req citymap.ResearchRequest, pages []commonsPage, identity func(commonsPage) bool, strictCoords bool, allowDisplay ...bool) (*citymap.LicensedPhoto, []citymap.TracePhoto) {
	var chosen *citymap.LicensedPhoto
	chosenIndex := -1
	closest := 40.0
	decisions := make([]citymap.TracePhoto, 0, min(12, len(pages)))
	for _, p := range pages[:min(12, len(pages))] {
		d := citymap.TracePhoto{Decision: "rejected"}
		reject := func(reason string) { d.Reason = reason; decisions = append(decisions, d) }
		if !strings.HasPrefix(p.Title, "File:") || len(p.ImageInfo) != 1 {
			reject("not_a_single_file")
			continue
		}
		i := p.ImageInfo[0]
		i.ThumbURL = normalizeCommonsThumb(i.ThumbURL)
		d.Page = i.DescriptionURL
		if i.MediaType != "BITMAP" || i.MIME != "image/jpeg" && i.MIME != "image/png" || i.Width < 300 || i.Height < 300 {
			reject("unsupported_media")
			continue
		}
		if !safeCommonsPhotoURLs(i.ThumbURL, i.DescriptionURL) || strictCoords && !sameCommonsFile(p.Title, i.ThumbURL, i.DescriptionURL) {
			reject("invalid_photo_url")
			continue
		}
		m := i.ExtMetadata
		license, licenseURL := photoText(m["LicenseShortName"].Value), photoText(m["LicenseUrl"].Value)
		d.License = license
		artist := photoText(m["Artist"].Value)
		displayOnly := false
		if !permittedCommonsLicense(license, licenseURL) {
			if len(allowDisplay) > 0 && allowDisplay[0] && permittedCommonsDisplayLicense(license, licenseURL) {
				displayOnly = true
			} else {
				reject("license_not_permissive")
				continue
			}
		}
		if artist == "" || len([]rune(artist)) > 160 {
			reject("missing_author")
			continue
		}
		if photoText(m["Restrictions"].Value) != "" {
			reject("restricted_photo")
			continue
		}
		if !identity(p) {
			reject("photo_identity_mismatch")
			continue
		}
		// Find the nearest actual coordinate, preserving the previous 40m
		// threshold and tie ordering. Never accept a nearby mismatched photo.
		nearest := math.Inf(1)
		var point commonsCoord
		conflictingCoordinates := false
		for _, coord := range p.Coordinates {
			if strictCoords && (math.IsNaN(coord.Lat) || math.IsNaN(coord.Lon) || math.Abs(coord.Lat) > 90 || math.Abs(coord.Lon) > 180 || distanceMeters(req.Lat, req.Lon, coord.Lat, coord.Lon) > 40) {
				conflictingCoordinates = true
			}
			distance := distanceMeters(req.Lat, req.Lon, coord.Lat, coord.Lon)
			if !math.IsNaN(distance) && distance <= nearest {
				nearest = distance
				point = coord
			}
		}
		if math.IsInf(nearest, 1) {
			reject("missing_coordinates")
			continue
		}
		rounded := int(math.Round(nearest))
		d.DistanceM = &rounded
		if nearest > 40 || conflictingCoordinates {
			reject("photo_too_far")
			continue
		}
		if chosen != nil && chosen.Usage != houses.PhotoDisplayOnly && displayOnly {
			reject("derivative_candidate_preferred")
			continue
		}
		if nearest > closest && !(chosen != nil && chosen.Usage == houses.PhotoDisplayOnly && !displayOnly) {
			reject("closer_candidate_selected")
			continue
		}
		if chosenIndex >= 0 {
			reason := "closer_candidate_selected"
			if chosen.Usage == houses.PhotoDisplayOnly && !displayOnly {
				reason = "derivative_candidate_preferred"
			}
			decisions[chosenIndex].Decision, decisions[chosenIndex].Reason = "rejected", reason
		}
		closest = nearest
		chosen = &citymap.LicensedPhoto{Source: i.ThumbURL, Page: i.DescriptionURL, Author: artist, License: license, LicenseURL: canonicalCommonsLicenseURL(license, licenseURL), CheckedAt: time.Now().UTC().Format(time.RFC3339), Lat: point.Lat, Lon: point.Lon}
		chosenIndex = len(decisions)
		d.Decision, d.Reason = "accepted", "nearest_licensed_match"
		if displayOnly {
			chosen.Usage = houses.PhotoDisplayOnly
			d.Reason = "display_only_match"
		}
		decisions = append(decisions, d)
	}
	if len(decisions) == 0 {
		decisions = append(decisions, citymap.TracePhoto{Decision: "rejected", Reason: "no_candidates"})
	}
	return chosen, decisions
}

// CommonsPhotoHints must originate from a verified, exact footprint identity,
// not from a nearby POI, model proposal or a guessed translation/QID.
type CommonsPhotoHints struct {
	Aliases       []string
	WikidataID    string
	WikidataImage string // exact P18 filename from verified item
	Category      string // exact Commons category from verified item
	Scope         string // building or site, empty means canonical imported label only
}

// commonsWideLimit is how many files around a building are looked through when
// Commons cannot search by text. The usual number is 8.
const commonsWideLimit = "50"

var commonsQID = regexp.MustCompile(`^Q[1-9][0-9]{0,15}$`)

// The managed pipeline starts with the geographical API, then tries an exact
// named search and at most one trusted alternative (depicts ID or alias).
// All three are metadata-only, and every candidate passes the same guards.
// The old pipeline remains on its original single geosearch.
func findCommonsPhotoManaged(ctx context.Context, req citymap.ResearchRequest, client *http.Client, hints CommonsPhotoHints) (*citymap.LicensedPhoto, error) {
	return findCommonsPhotoStrict(ctx, req, client, hints, false)
}

// findCommonsBuildingPhoto is explicit building-only, metadata-only discovery.
type yandexPhotoDiscover func(context.Context, string) ([]WebPhoto, error)

func findCommonsBuildingPhoto(ctx context.Context, req citymap.ResearchRequest, client *http.Client, discover ...yandexPhotoDiscover) (*citymap.LicensedPhoto, error) {
	if photo, handled, err := findMskDatedPhoto(ctx, req, client); handled {
		return photo, err
	}
	if photo, handled, err := findCuratedBuildingPhoto(ctx, req, client); handled {
		return photo, err
	}
	hints := CommonsPhotoHints{}
	if req.RetrievalIdentity != nil {
		hints.Scope = req.RetrievalIdentity.Scope
		if hints.Scope == "building" {
			hints.Aliases = req.RetrievalIdentity.Aliases
		}
	}
	return findCommonsPhotoStrict(ctx, req, client, hints, true, discover...)
}

func findCommonsPhotoStrict(ctx context.Context, req citymap.ResearchRequest, client *http.Client, hints CommonsPhotoHints, explicit bool, discover ...yandexPhotoDiscover) (*citymap.LicensedPhoto, error) {
	names := managedCommonsNames(req, hints)
	primaryCity, secondaryCity := "Samui", "เกาะสมุย"
	validCity := req.City == "samui"
	if explicit {
		switch req.City {
		case "spb":
			validCity, primaryCity, secondaryCity = true, "Saint Petersburg", "Санкт-Петербург"
		case "msk":
			validCity, primaryCity, secondaryCity = true, "Moscow", "Москва"
		case "bangkok":
			validCity, primaryCity, secondaryCity = true, "Bangkok", "กรุงเทพมหานคร"
		case citymap.NYCCityID:
			validCity, primaryCity, secondaryCity = true, "Manhattan", "New York City"
		}
	}
	mskAddr, exactMSK := parseMoscowAddress(req.Address)
	exactMSK = exactMSK && explicit && req.City == "msk"
	addressOnly := explicit && len(names) == 0 && (numberedPhotoAddress(req.Address) || exactMSK)
	if addressOnly {
		names = []string{normalizeEvidence(req.Address)}
	}
	if !validCity || explicit && req.Scope != "building" || req.Lat == 0 || req.Lon == 0 || math.IsNaN(req.Lat) || math.IsNaN(req.Lon) || math.Abs(req.Lat) > 90 || math.Abs(req.Lon) > 180 || len(names) == 0 || hints.Scope == "site" {
		reason := "photo_identity_mismatch"
		if req.Lat == 0 || req.Lon == 0 {
			reason = "missing_coordinates"
		}
		req.Trace.Photos([]citymap.TracePhoto{{Decision: "rejected", Reason: reason}})
		if explicit {
			return nil, fmt.Errorf("photo identity unavailable")
		}
		return nil, nil
	}
	base := func() url.Values {
		return url.Values{"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "maxlag": {"5"},
			"prop": {"coordinates|imageinfo"}, "iiprop": {"url|size|mime|mediatype|extmetadata"},
			"iiurlwidth": {"960"}, "iiextmetadatafilter": {"Artist|LicenseShortName|LicenseUrl|ImageDescription|Restrictions"}}
	}
	geosearch := base()
	geosearch.Set("generator", "geosearch")
	geosearch.Set("ggscoord", fmt.Sprintf("%.6f|%.6f", req.Lat, req.Lon))
	geosearch.Set("ggsradius", "100")
	geosearch.Set("ggsnamespace", "6")
	geosearch.Set("ggslimit", "8")
	queries := []url.Values{geosearch}
	addSearch := func(text string) {
		params := base()
		params.Set("generator", "search")
		params.Set("gsrnamespace", "6")
		params.Set("gsrlimit", "4")
		params.Set("gsrsearch", text)
		queries = append(queries, params)
	}
	// Normalized literal text is quoted; provider-specific search syntax
	// cannot be injected through a map name or alias.
	addSearch(`"` + names[0] + `" ` + primaryCity)
	if hints.Scope == "building" && commonsQID.MatchString(hints.WikidataID) {
		if image := safeCommonsHint(hints.WikidataImage, "File:"); image != "" {
			params := base()
			params.Set("titles", "File:"+image)
			queries = append(queries, params)
		} else {
			addSearch("haswbstatement:P180=" + hints.WikidataID)
		}
	} else if len(names) > 1 {
		addSearch(`"` + names[1] + `" ` + secondaryCity)
	} else if hints.Scope == "building" {
		if category := safeCommonsHint(hints.Category, "Category:"); category != "" {
			addSearch(`incategory:"` + category + `"`)
		}
	}
	if exactMSK && len(queries) < 3 {
		if alias := mskAddr.reviewedEnglishQuery(); alias != "" {
			query := `"` + alias + `" Moscow`
			duplicate := false
			for _, planned := range queries {
				if strings.EqualFold(planned.Get("gsrsearch"), query) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				addSearch(query)
			}
		}
	}
	// An exact historical source pointer is only a discovery hint.
	// It consumes one of the same three requests, never grants identity
	// or rights, and a provider maxlag/error stops the whole job as before.
	if explicit && req.City == "msk" && safeMskDirectTitle(req.PhotoCandidateTitle) {
		direct := base()
		direct.Set("titles", req.PhotoCandidateTitle)
		queries = append([]url.Values{direct}, queries...)
	}
	var decisions []citymap.TracePhoto
	seen := map[string]bool{}
	var display *citymap.LicensedPhoto
	displayIndex := -1
	allowYandex := explicit && req.City == "msk" && req.AllowYandexPhotoDiscovery && len(discover) > 0 && discover[0] != nil
	identity := func(p commonsPage) bool {
		if req.City == citymap.NYCCityID {
			return nycCommonsIdentity(req, p, names, addressOnly)
		}
		if exactMSK {
			if addressOnly {
				return mskAddressExteriorIdentity(mskAddr, p)
			}
			desc := p.ImageInfo[0].ExtMetadata["ImageDescription"].Value
			if match, ok := matchMoscowAddress(mskAddr, desc); !ok || !mskSingleAddressRemainder(match) {
				return false
			}
			// The canonical parser has verified the full address;
			// the original name/exterior check still applies.
			namedReq := req
			namedReq.Address = ""
			return managedPhotoIdentity(namedReq, p, names) && moscowExteriorAndSingleSubject(normalizeEvidence(p.Title+" "+desc))
		}
		if explicit && req.Address != "" && !exactNumberedPhotoAddress(req.Address, p.ImageInfo[0].ExtMetadata["ImageDescription"].Value) {
			return false
		}
		if addressOnly && !exactNumberedPhotoAddress(req.Address, p.Title) {
			return false
		}
		if explicit && req.City == "msk" && !moscowExteriorAndSingleSubject(normalizeEvidence(p.Title+" "+p.ImageInfo[0].ExtMetadata["ImageDescription"].Value)) {
			return false
		}
		return managedPhotoIdentity(req, p, names)
	}
	process := func(query url.Values) (*citymap.LicensedPhoto, error) {
		pages, err := queryCommonsPhotos(ctx, client, query)
		if err != nil {
			return nil, err
		}
		limit := 4
		wide := query.Get("ggslimit") == commonsWideLimit
		if wide {
			limit = len(pages)
		} else if query.Get("generator") == "geosearch" {
			limit = 8
		}
		var fresh []commonsPage
		pinned := map[string]bool{}
		for _, title := range strings.Split(query.Get("titles"), "|") {
			if title != "" {
				pinned[strings.ReplaceAll(title, "_", " ")] = true
			}
		}
		for _, p := range pages[:min(limit, len(pages))] {
			if len(pinned) > 0 && !pinned[strings.ReplaceAll(p.Title, "_", " ")] {
				continue
			}
			if seen[p.Title] {
				continue
			}
			seen[p.Title] = true
			// The selection below looks at twelve files at most: of a wide
			// search it gets only those that show the building.
			if wide && (len(p.ImageInfo) != 1 || !identity(p)) {
				continue
			}
			fresh = append(fresh, p)
		}
		// Link discovery is separate from reuse rights. Screen exact subject
		// and every coordinate before recording any public File page; do not
		// inspect/download thumbnail, and never bypass media validation.
		if explicit && req.PhotoReferenceSink != nil {
			for _, p := range fresh[:min(12, len(fresh))] {
				if ref := strictCommonsPhotoReference(req, p, identity); ref != nil {
					req.PhotoReferenceSink(ref)
				}
			}
		}
		chosen, items := selectCommonsPhoto(req, fresh, identity, true, explicit)
		baseIndex := len(decisions)
		decisions = append(decisions, items...)
		if chosen == nil {
			return nil, nil
		}
		if chosen.Usage == houses.PhotoDisplayOnly {
			// Keep first validated display fallback; prefer a derivative-
			// eligible candidate if one is found in another free query.
			if display == nil {
				display = chosen
				for i := range items {
					if items[i].Decision == "accepted" {
						displayIndex = baseIndex + i
					}
				}
			} else {
				for i := range items {
					if items[i].Decision == "accepted" {
						decisions[baseIndex+i].Decision, decisions[baseIndex+i].Reason = "rejected", "closer_candidate_selected"
					}
				}
			}
			return nil, nil
		}
		if displayIndex >= 0 {
			decisions[displayIndex].Decision, decisions[displayIndex].Reason = "rejected", "derivative_candidate_preferred"
		}
		return chosen, nil
	}
	defer func() { req.Trace.Photos(decisions) }()
	budget := 3
	if allowYandex {
		budget = 2
		if req.YandexPhotoSkipFree {
			budget = 0
		}
	}
	var searchErr error
	for n := 0; n < min(budget, len(queries)); n++ {
		query := queries[n]
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		chosen, err := process(query)
		if err != nil && searchErr == nil && citymap.PhotoFailureFor(err).SearchOnly() {
			// Only the text search is out of order. Another search would fail
			// too, so spend one of the requests that are left on more files
			// around the building. The same checks apply to them.
			searchErr = err
			if n+1 < budget {
				around := base()
				maps.Copy(around, geosearch)
				around.Set("ggslimit", commonsWideLimit)
				queries = append(queries[:n+1:n+1], around)
			}
			continue
		}
		if err != nil {
			// Provider busy/permission/maxlag: stop all further requests.
			// A validated display photo already collected is safe to keep.
			if display != nil {
				return display, nil
			}
			return nil, err
		}
		if chosen != nil {
			return chosen, nil
		}
	}
	if display != nil {
		return display, nil
	} // no paid request just to replace a valid display photo
	if searchErr != nil {
		// Not «no such photo»: the search did not run to its end, so the
		// visitor may try again soon, and no paid search takes its place.
		return nil, searchErr
	}
	if allowYandex && ctx.Err() == nil {
		// Search provider results are discovery-only. Never load returned
		// image or thumbnail URLs. Re-query exact safe Commons file pages.
		titles, err := yandexCommonsTitles(ctx, req, discover[0])
		if err != nil {
			return nil, err
		}
		if len(titles) > 0 {
			q := base()
			q.Set("titles", strings.Join(titles, "|"))
			chosen, err := process(q)
			if err != nil {
				return nil, err
			}
			if chosen != nil {
				return chosen, nil
			}
			if display != nil {
				return display, nil
			}
		}
	}
	return nil, nil
}

// Preserve house-number fractions/hyphens and letters instead of generic
// text normalization; require a street component as well as a number.
func photoAddressText(raw string) string {
	raw = strings.ToLower(photoText(raw))
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || r == '/' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var validPhotoHouseNumber = regexp.MustCompile("^[0-9]{1,4}(?:[/\\-][0-9]{1,4})?[a-zа-яё]?$")

func numberedPhotoAddress(raw string) bool {
	v := photoAddressText(raw)
	if utf8.RuneCountInString(v) < 5 || utf8.RuneCountInString(v) > 120 {
		return false
	}
	tokens := strings.Fields(v)
	hasHouse, hasStreet := false, false
	for _, token := range tokens {
		if validPhotoHouseNumber.MatchString(token) {
			hasHouse = true
			continue
		}
		switch token {
		case "moo", "mu", "หมู่", "หมู่ที่", "soi", "ซอย", "samui", "koh", "ko", "bangkok", "thailand", "surat", "thani", "самуи", "бангкок", "москва", "moscow", "россия", "russia", "санкт-петербург", "корпус", "корп", "строение", "стр", "дом", "building", "unit", "block", "floor", "к", "с":
			continue
		}
		if strings.ContainsFunc(token, unicode.IsLetter) {
			hasStreet = true
		}
	}
	return hasHouse && hasStreet
}

func exactNumberedPhotoAddress(target, raw string) bool {
	if !numberedPhotoAddress(target) {
		return false
	}
	needle, evidence := photoAddressText(target), photoAddressText(raw)
	_, after, ok := strings.Cut(" "+evidence+" ", " "+needle+" ")
	if !ok {
		return false
	}
	following := strings.Fields(after)
	if len(following) > 0 {
		first := following[0]
		for _, suffix := range []string{"корпус", "корп", "к", "строение", "стр", "с", "block", "unit", "building", "wing"} {
			if first == suffix {
				return false
			}
		}
		if strings.ContainsFunc(first, unicode.IsDigit) {
			return false
		}
	}
	return true
}

func managedCommonsNames(req citymap.ResearchRequest, h CommonsPhotoHints) []string {
	var names []string
	add := func(raw string) {
		name := normalizeEvidence(raw)
		if utf8.RuneCountInString(name) < 5 || utf8.RuneCountInString(name) > 100 || genericIdentity(name) || slices.Contains(names, name) {
			return
		}
		names = append(names, name)
	}
	add(req.Name)
	if h.Scope == "building" {
		for _, alias := range h.Aliases[:min(2, len(h.Aliases))] {
			add(alias)
		}
	}
	return names
}

var commonsTitleFiller = map[string]bool{
	"facade": true, "façade": true, "exterior": true, "front": true, "building": true, "main": true, "side": true, "view": true,
	"a": true, "of": true, "the": true, "north": true, "south": true, "east": true, "west": true,
	"koh": true, "ko": true, "samui": true, "surat": true, "thani": true, "thailand": true,
	"lamai": true, "maret": true, "bophut": true, "chaweng": true,
	"อาคาร": true, "ด้านหน้า": true, "ภายนอก": true, "ด้านนอก": true, "เกาะสมุย": true, "สมุย": true, "ประเทศไทย": true,
	"фасад": true, "вид": true, "здание": true, "самуи": true, "таиланд": true,
}

func commonsTitleNoise(text string, city ...string) bool {
	for _, word := range strings.Fields(text) {
		if commonsTitleFiller[word] || len(city) > 0 && metroPhotoCityWord(city[0], word) {
			continue
		}
		if strings.IndexFunc(word, func(r rune) bool { return !unicode.IsDigit(r) }) == -1 && len(word) <= 8 {
			continue
		}
		return false
	}
	return true
}

func metroPhotoCityWord(city, word string) bool {
	switch city {
	case "msk":
		return word == "москва" || word == "moscow" || word == "russia" || word == "россия"
	case "bangkok":
		return word == "bangkok" || word == "กรุงเทพมหานคร" || word == "กรุงเทพ"
	case citymap.NYCCityID:
		return word == "manhattan" || word == "new" || word == "york" || word == "city" || word == "nyc" || word == "ny" || word == "usa"
	case "spb":
		return word == "saint" || word == "petersburg" || word == "санкт" || word == "петербург" || word == "russia" || word == "россия"
	}
	return false
}

func managedPhotoIdentity(req citymap.ResearchRequest, p commonsPage, names []string) bool {
	title := strings.TrimPrefix(p.Title, "File:")
	for _, ext := range []string{".jpg", ".jpeg", ".png"} {
		if strings.HasSuffix(strings.ToLower(title), ext) {
			title = title[:len(title)-len(ext)]
			break
		}
	}
	title = normalizeEvidence(title)
	desc := normalizeEvidence(p.ImageInfo[0].ExtMetadata["ImageDescription"].Value)
	// A full subject in the filename is necessary. "Near <hotel>", annex,
	// room and similar names are not the selected object. The description
	// must independently mention the same canonical/verified name.
	identity := false
	for _, name := range names {
		if !phraseContains(title, name) {
			continue
		}
		before, after, ok := strings.Cut(title, name)
		if !ok || !commonsTitleNoise(before, req.City) || !commonsTitleNoise(after, req.City) {
			continue
		}
		for _, alias := range names {
			if phraseContains(desc, alias) {
				identity = true
				break
			}
		}
		if identity {
			break
		}
	}
	if !identity {
		return false
	}
	// A positive name match is not enough. Require an explicit exterior
	// description and reject metadata about another object/part or view
	// taken from the named site. A resort/campus name never licenses its
	// unknown pool, a different wing or an adjacent temple pavilion.
	remaining := title + " " + desc
	for _, name := range names {
		remaining = strings.ReplaceAll(remaining, name, " ")
	}
	remaining = strings.Join(strings.Fields(remaining), " ")
	for _, bad := range []string{"near", "nearby", "opposite", "adjacent", "next to", "behind", "beside", "view from", "looking from", "from the", "annex", "branch", "wing", "pavilion", "villa", "interior", "room", "rooms", "pool", "spa", "garden", "beach", "lobby", "restaurant", "campus", "grounds", "complex", "sign", "signboard", "logo", "map", "aerial", "inside", "внутри", "рядом", "павильон", "бассейн", "пляж", "สวน", "สระว่ายน้ำ", "ภายใน", "ห้องพัก", "ใกล้"} {
		if phraseContains(remaining, bad) {
			return false
		}
	}
	exterior := false
	for _, cue := range []string{"facade", "façade", "exterior", "front", "ด้านหน้า", "ภายนอก", "ด้านนอก", "фасад", "внешний вид"} {
		if phraseContains(remaining, cue) {
			exterior = true
			break
		}
	}
	if !exterior {
		return false
	}
	// Preserve the original address constraint, including house number and
	// fraction when present: a similar nearby name is not sufficient.
	if req.Address != "" && !addressAppears(req.Address, desc) {
		return false
	}
	return true
}

// Exact Commons media identifiers are caller-supplied public evidence. They
// are not instructions and cannot contain API list/search separators.
func safeCommonsHint(raw, prefix string) string {
	s := strings.TrimSpace(strings.TrimPrefix(raw, prefix))
	if s == "" || utf8.RuneCountInString(s) > 160 || strings.ContainsAny(s, `|"<>{}[]:/\`) ||
		strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) {
		return ""
	}
	return s
}

func sameCommonsFile(title, source, page string) bool {
	p, pe := url.Parse(page)
	u, ue := url.Parse(source)
	if pe != nil || ue != nil || p.RawQuery != "" || u.RawQuery != "" || p.Fragment != "" || u.Fragment != "" {
		return false
	}
	canonical := func(s string) string { return strings.ReplaceAll(s, "_", " ") }
	filename := canonical(strings.TrimPrefix(title, "File:"))
	if filename == "" || canonical(strings.TrimPrefix(p.Path, "/wiki/File:")) != filename {
		return false
	}
	parts := strings.Split(u.Path, "/")
	if len(parts) < 2 {
		return false
	}
	actual := parts[len(parts)-1]
	if strings.HasPrefix(u.Path, "/wikipedia/commons/thumb/") {
		actual = parts[len(parts)-2]
	}
	return canonical(actual) == filename
}

func strictCommonsPhotoReference(req citymap.ResearchRequest, p commonsPage, identity func(commonsPage) bool) *houses.PhotoReference {
	if math.IsNaN(req.Lat) || math.IsNaN(req.Lon) || math.IsInf(req.Lat, 0) || math.IsInf(req.Lon, 0) || math.Abs(req.Lat) > 90 || math.Abs(req.Lon) > 180 {
		return nil
	}
	if req.Scope != "building" || !req.PhotoOnly || !req.ExplicitPhoto || len(p.ImageInfo) != 1 || len(p.Coordinates) == 0 {
		return nil
	}
	i := p.ImageInfo[0]
	if i.MediaType != "BITMAP" || (i.MIME != "image/jpeg" && i.MIME != "image/png" && i.MIME != "image/webp" && i.MIME != "image/tiff") {
		return nil
	}
	// Link-only still needs a legitimate exact file page, not a thumbnail,
	// search result, guessed title or arbitrary external provider URL.
	ref := houses.NewCommonsReference(p.Title, i.DescriptionURL, "strict_commons_identity_coordinates", "")
	if ref == nil || !identity(p) {
		return nil
	}
	for _, point := range p.Coordinates {
		if math.IsNaN(point.Lat) || math.IsNaN(point.Lon) || math.IsInf(point.Lat, 0) || math.IsInf(point.Lon, 0) || math.Abs(point.Lat) > 90 || math.Abs(point.Lon) > 180 || distanceMeters(req.Lat, req.Lon, point.Lat, point.Lon) > 40 {
			return nil
		}
	}
	return ref
}

package houses

import (
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// PhotoReference is an external source-page pointer, never image bytes,
// proxy entitlement or permission to derive an AI illustration.
type PhotoReference struct {
	SourcePage                  string `json:"source_page"`
	SourceTitle                 string `json:"source_title"`
	SubjectStatus               string `json:"subject_status"`
	LicenseStatus               string `json:"license_status"`
	CaptureDate                 string `json:"capture_date,omitempty"`
	Author                      string `json:"author,omitempty"`
	License                     string `json:"license,omitempty"`
	SourceRevisionURL           string `json:"source_revision_url,omitempty"`
	SourceAttributionLicense    string `json:"source_attribution_license,omitempty"`
	SourceAttributionLicenseURL string `json:"source_attribution_license_url,omitempty"`
	Evidence                    string `json:"evidence"`
	DiscoveryOnly               bool   `json:"discovery_only"`
}

var referenceExt = regexp.MustCompile(`(?i)\.(jpe?g|png|webp|tiff?)$`)
var referenceRevision = regexp.MustCompile(`^https://ru\.wikivoyage\.org/wiki/Special:PermanentLink/[1-9][0-9]{0,19}$`)

func referenceTitle(raw string) (string, bool) {
	title := strings.ReplaceAll(raw, "_", " ")
	name, ok := strings.CutPrefix(title, "File:")
	return title, ok && name != "" && len(title) <= 245 && utf8.ValidString(title) && referenceExt.MatchString(name) &&
		!strings.ContainsAny(name, `/\%:;|#?[]{}<>`) && !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) })
}
func referencePage(title string) string {
	return (&url.URL{Scheme: "https", Host: "commons.wikimedia.org", Path: "/wiki/" + strings.ReplaceAll(title, " ", "_")}).String()
}
func pageTitle(raw string) (string, bool) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Host != "commons.wikimedia.org" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", false
	}
	title, ok := strings.CutPrefix(u.Path, "/wiki/")
	if !ok {
		return "", false
	}
	return referenceTitle(title)
}

// NewCommonsReference accepts only a safe exact canonical file-page/title
// pair from existing independently screened metadata. No raw provider or
// external URL is forwarded, fetched, or stored.
func NewCommonsReference(title, page, evidence, revision string) *PhotoReference {
	t, ok := referenceTitle(title)
	if !ok {
		return nil
	}
	p, ok := pageTitle(page)
	if !ok || p != t {
		return nil
	}
	if evidence != "strict_commons_identity_coordinates" && evidence != "wlm_exact_address_point" {
		return nil
	}
	if evidence == "wlm_exact_address_point" && !referenceRevision.MatchString(revision) {
		return nil
	}
	if evidence == "strict_commons_identity_coordinates" && revision != "" {
		return nil
	}
	r := &PhotoReference{SourcePage: referencePage(t), SourceTitle: t, SubjectStatus: "metadata_exact_unverified_visual", LicenseStatus: "unverified", Evidence: evidence, SourceRevisionURL: revision, DiscoveryOnly: true}
	if evidence == "wlm_exact_address_point" {
		r.SourceAttributionLicense = "CC BY-SA 4.0"
		r.SourceAttributionLicenseURL = "https://creativecommons.org/licenses/by-sa/4.0/"
	}
	return r
}
func (p *PhotoReference) ValidDiscovery() bool {
	if p == nil || !p.DiscoveryOnly || p.SubjectStatus != "metadata_exact_unverified_visual" || p.LicenseStatus != "unverified" || p.CaptureDate != "" || p.Author != "" || p.License != "" {
		return false
	}
	q := NewCommonsReference(p.SourceTitle, p.SourcePage, p.Evidence, p.SourceRevisionURL)
	return q != nil && q.SourcePage == p.SourcePage && q.SourceTitle == p.SourceTitle && q.SourceAttributionLicense == p.SourceAttributionLicense && q.SourceAttributionLicenseURL == p.SourceAttributionLicenseURL
}
func boundedReferenceText(v string) string {
	if len(v) > 512 || !utf8.ValidString(v) || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) {
		return ""
	}
	return v
}

// The existing published photo is already bound to the house. The link
// remains available independently of a new license/appearance verification.
func PublishedPhotoReference(p *Photo) *PhotoReference {
	if p == nil {
		return nil
	}
	title, ok := pageTitle(p.Page)
	if !ok {
		return nil
	}
	r := &PhotoReference{SourcePage: referencePage(title), SourceTitle: title, SubjectStatus: "published", LicenseStatus: "unverified", Evidence: "existing_published_photo", Author: boundedReferenceText(p.Author), License: boundedReferenceText(p.License)}
	if r.License != "" {
		r.LicenseStatus = "recorded"
	}
	if t, e := time.Parse(time.DateOnly, p.CaptureDate); e == nil && t.Format(time.DateOnly) == p.CaptureDate {
		r.CaptureDate = p.CaptureDate
	}
	return r
}

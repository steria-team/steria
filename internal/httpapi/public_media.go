package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

const publicMediaMaxBytes = 5 << 20
const publicManifestMaxBytes = 4 << 20

// This is an explicit local publication manifest, not a new source search or
// a migration of the owner's storage. No entries are shipped. Photos require
// documented exact-subject, file-level public-display rights and credit.
// Generated variants require their own explicit public-display approval.
type publicMediaRecord struct {
	Variant         string `json:"variant"` // photo/classic/beta/approximate
	ID              string `json:"id"`      // exact URL media identifier
	HouseID         string `json:"house_id"`
	City            string `json:"city"`
	FeatureID       string `json:"feature_id,omitempty"`
	SHA256          string `json:"sha256"`
	Bytes           int64  `json:"bytes"`
	ContentType     string `json:"content_type"`
	RightsStatus    string `json:"rights_status"`
	RightsReference string `json:"rights_reference"` // operator evidence; never public
	SourcePage      string `json:"source_page,omitempty"`
	Author          string `json:"author,omitempty"`
	License         string `json:"license,omitempty"`
	LicenseURL      string `json:"license_url,omitempty"`
}
type publicManifest struct {
	Version int                 `json:"version"`
	Records []publicMediaRecord `json:"records"`
}
type publicMediaEntry struct {
	record publicMediaRecord
	info   os.FileInfo
}
type publicMedia struct {
	root    *os.Root
	byRoute map[string][]publicMediaEntry
	lookup  func(publicMediaRecord) (houses.House, bool) // live exact stored association, never remote
}

var publicMediaID = regexp.MustCompile(`^(?:(?:samui|msk|bangkok|nyc)-)?[0-9a-f]{16}$`)
var publicDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func configuredPublicMedia(public bool) *publicMedia {
	if !public || os.Getenv("PUBLIC_READ_ONLY_MEDIA_APPROVED") != "true" {
		return nil
	}
	dir := os.Getenv("PUBLIC_READ_ONLY_MEDIA_DIR")
	if dir == "" {
		return nil
	}
	m, err := loadPublicMedia(dir)
	if err != nil {
		return nil
	} // fail closed; no path/evidence in responses
	return m
}

func mediaRecordKey(rec publicMediaRecord) string { return rec.Variant + "/" + rec.ID }

func (rec publicMediaRecord) localName() string {
	ext := ".jpg"
	if rec.ContentType == "image/png" {
		ext = ".png"
	}
	return rec.SHA256 + ext
}

func validPublicMediaRecord(rec publicMediaRecord) bool {
	if !publicMediaID.MatchString(rec.ID) || !publicMediaID.MatchString(rec.HouseID) ||
		!publicDigest.MatchString(rec.SHA256) || rec.Bytes <= 0 || rec.Bytes > publicMediaMaxBytes ||
		(rec.ContentType != "image/jpeg" && rec.ContentType != "image/png") ||
		rec.RightsStatus != "approved_public_display" || publicText(rec.RightsReference, 300) == "" {
		return false
	}
	switch rec.City {
	case "spb":
		if !legacyShareID.MatchString(rec.HouseID) || rec.FeatureID != "" {
			return false
		}
	case "samui", "msk", "bangkok", "nyc":
		if !publicID.MatchString(rec.FeatureID) || !strings.HasPrefix(rec.FeatureID, rec.City+"-") ||
			(houses.House{CityID: rec.City, FeatureID: rec.FeatureID}).ID() != rec.HouseID {
			return false
		}
	default:
		return false
	}
	switch rec.Variant {
	case "photo":
		if rec.City == "spb" {
			if !legacyShareID.MatchString(rec.ID) {
				return false
			}
		} else if rec.ID != rec.HouseID {
			return false
		}
		return publicCommonsPage(rec.SourcePage) && publicText(rec.Author, 200) != "" &&
			publicPhotoLicense(rec.License, rec.LicenseURL)
	case "classic", "beta", "approximate":
		// The reviewed approval record is required even for AI media; an
		// old JPEG or a completed internal job alone does not grant it.
		return rec.ID == rec.HouseID && rec.ContentType == "image/jpeg" &&
			rec.SourcePage == "" && rec.Author == "" && rec.License == "" && rec.LicenseURL == ""
	}
	return false
}

func publicCommonsPage(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && publicCitation(raw) != "" && u.Host == "commons.wikimedia.org" &&
		strings.HasPrefix(u.Path, "/wiki/File:") && len(u.Path) > len("/wiki/File:")
}

// Initially only the exact CC license forms below are supported for public
// display. Other rights terms require separate approved review and explicit
// implementation; a free-form license string never grants publication.
func publicPhotoLicense(license, link string) bool {
	switch license {
	case "CC0":
		return link == "https://creativecommons.org/publicdomain/zero/1.0/"
	case "Public domain":
		return link == "https://creativecommons.org/publicdomain/mark/1.0/"
	}
	fields := strings.Fields(license)
	if len(fields) != 3 || fields[0] != "CC" {
		return false
	}
	var kind string
	switch fields[1] {
	case "BY":
		kind = "by"
	case "BY-SA":
		kind = "by-sa"
	default:
		return false
	}
	switch fields[2] {
	case "1.0", "2.0", "2.5", "3.0", "4.0":
	default:
		return false
	}
	return link == "https://creativecommons.org/licenses/"+kind+"/"+fields[2]+"/"
}

// Read-only, rooted file access. A missing/invalid manifest yields no public
// media. Verify exact existing bytes before advertising them. No creation,
// cache migration, deletion, fetch, fallback, or owner-cache wait.
func loadPublicMedia(dir string) (*publicMedia, error) {
	root, e := os.OpenRoot(dir)
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			_ = root.Close()
		}
	}()
	f, e := root.Open("manifest.json")
	if e != nil {
		return nil, e
	}
	raw, e := io.ReadAll(io.LimitReader(f, publicManifestMaxBytes+1))
	_ = f.Close()
	if e != nil || len(raw) > publicManifestMaxBytes {
		return nil, errors.New("invalid public media manifest")
	}
	var manifest publicManifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&manifest) != nil || dec.Decode(new(any)) != io.EOF ||
		manifest.Version != 1 || manifest.Records == nil || len(manifest.Records) > 10000 {
		return nil, errors.New("invalid public media manifest")
	}
	m := &publicMedia{root: root, byRoute: map[string][]publicMediaEntry{}}
	for _, rec := range manifest.Records {
		if !validPublicMediaRecord(rec) {
			return nil, errors.New("invalid public media approval")
		}
		key := mediaRecordKey(rec)
		for _, old := range m.byRoute[key] {
			// One SPB file may have several separately approved exact house
			// bindings, but the same URL must always serve identical bytes
			// and identical credits, never two media versions.
			o := old.record
			if o.HouseID == rec.HouseID || o.SHA256 != rec.SHA256 || o.Bytes != rec.Bytes ||
				o.ContentType != rec.ContentType || o.SourcePage != rec.SourcePage ||
				o.Author != rec.Author || o.License != rec.License || o.LicenseURL != rec.LicenseURL {
				return nil, errors.New("conflicting public media approval")
			}
		}
		_, info, e := readPublicMedia(root, rec)
		if e != nil {
			return nil, e
		}
		m.byRoute[key] = append(m.byRoute[key], publicMediaEntry{rec, info})
	}
	ok = true
	return m, nil
}

func readPublicMedia(root *os.Root, rec publicMediaRecord) ([]byte, os.FileInfo, error) {
	f, e := root.Open(rec.localName())
	if e != nil {
		return nil, nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() != rec.Bytes {
		return nil, nil, errors.New("public media not available")
	}
	raw, e := io.ReadAll(io.LimitReader(f, rec.Bytes+1))
	if e != nil || int64(len(raw)) != rec.Bytes || http.DetectContentType(raw) != rec.ContentType {
		return nil, nil, errors.New("public media not available")
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != rec.SHA256 {
		return nil, nil, errors.New("public media not available")
	}
	return raw, info, nil
}

func (m *publicMedia) available(entry publicMediaEntry) bool {
	info, e := m.root.Stat(entry.record.localName())
	return e == nil && info.Mode().IsRegular() && info.Size() == entry.record.Bytes &&
		os.SameFile(info, entry.info) && info.ModTime().Equal(entry.info.ModTime())
}

func (m *publicMedia) matchHouse(variant, id string, h houses.House) (publicMediaRecord, bool) {
	if m == nil {
		return publicMediaRecord{}, false
	}
	city := h.CityID
	if city == "" {
		city = "spb"
	}
	for _, entry := range m.byRoute[variant+"/"+id] {
		rec := entry.record
		if rec.HouseID == h.ID() && rec.City == city &&
			(city == "spb" || rec.FeatureID == h.FeatureID) && m.available(entry) {
			return rec, true
		}
	}
	return publicMediaRecord{}, false
}

// Recheck current catalog identity and credits before a direct media URL can
// expose bytes. The manifest itself is a trusted, separately reviewed binding;
// its entry cannot replace the live exact photo association.
func publicMediaMatchesHouse(rec publicMediaRecord, h houses.House) bool {
	city := h.CityID
	if city == "" {
		city = "spb"
	}
	if h.ID() != rec.HouseID || city != rec.City || h.FeatureID != rec.FeatureID {
		return false
	}
	if rec.Variant != "photo" {
		return true
	}
	p := h.Photo
	return p != nil && p.URL == houses.PhotoPath+rec.ID && p.Page == rec.SourcePage && p.Author == rec.Author && p.License == rec.License && (p.LicenseURL == "" || p.LicenseURL == rec.LicenseURL)
}

func (m *publicMedia) serve(w http.ResponseWriter, r *http.Request, route publicReadRoute) {
	if m != nil {
		for _, entry := range m.byRoute[route.variant+"/"+route.id] {
			rec := entry.record
			q := r.URL.Query()
			if m.lookup == nil {
				continue
			}
			h, exists := m.lookup(rec)
			if !exists || !publicMediaMatchesHouse(rec, h) {
				continue
			}
			if q.Has("city") && q.Get("city") != rec.City ||
				q.Has("feature_id") && q.Get("feature_id") != rec.FeatureID {
				continue
			}
			// Recheck actual hash, size and type for every byte response
			// (including HEAD, Range and conditional requests).
			raw, _, e := readPublicMedia(m.root, rec)
			if e != nil {
				break
			}
			w.Header().Set("Content-Type", rec.ContentType)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("ETag", `"`+rec.SHA256+`"`)
			if rec.Variant == "photo" {
				w.Header().Set("Link", "<"+rec.LicenseURL+`>; rel="license", <`+rec.SourcePage+`>; rel="describedby"`)
			}
			// No attachment or filename from the manifest or private cache.
			http.ServeContent(&privateOwnerWriter{ResponseWriter: w}, r, "", time.Time{}, bytes.NewReader(raw))
			return
		}
	}
	writePublicJSON(w, r, http.StatusNotFound, map[string]string{"message": "media not available"})
}

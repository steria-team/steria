package citymap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/steria-team/steria/internal/houses"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Independently reviewed exact immutable sources only, no discovery and no generation.
const curatedLandmarkSHA = "3556b8f067b0b0c4b2eea17ec1c4ffa0636f640950c6477ef781199bb93b49dd"
const curatedLandmarkMaxBytes = 5 << 20

type curatedLandmarkPin struct {
	City                      string    `json:"city"`
	FeatureID                 string    `json:"feature_id"`
	RawName                   string    `json:"raw_name"`
	RawAddress                string    `json:"raw_address"`
	RawSourceURL              string    `json:"raw_source_url"`
	GeometryType              string    `json:"geometry_type"`
	GeometrySHA256            string    `json:"geometry_sha256"`
	FootprintsSHA256          string    `json:"footprints_sha256,omitempty"`
	Snapshot                  string    `json:"snapshot,omitempty"`
	TransportSHA256           string    `json:"transport_sha256,omitempty"`
	Center                    []float64 `json:"center"`
	SourcePage                string    `json:"source_page"`
	OriginalURL               string    `json:"original_url"`
	MediaURL                  string    `json:"media_url"`
	OriginalSHA1              string    `json:"original_sha1"`
	MediaSHA256               string    `json:"media_sha256"`
	Bytes                     int       `json:"bytes"`
	Width                     int       `json:"width"`
	Height                    int       `json:"height"`
	Author                    string    `json:"author"`
	License                   string    `json:"license"`
	LicenseURL                string    `json:"license_url"`
	CaptureDate               string    `json:"capture_date,omitempty"`
	VisualScope               string    `json:"visual_scope"`
	CheckedAt                 string    `json:"checked_at"`
	Usage                     string    `json:"usage"`
	GenerationEligible        bool      `json:"generation_eligible"`
	CurrentAppearanceVerified bool      `json:"current_appearance_verified"`
	EvidenceRef               string    `json:"evidence_ref"`
}
type curatedLandmarkManifest struct {
	Version int                  `json:"version"`
	Records []curatedLandmarkPin `json:"records"`
}

func digestHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil && strings.ToLower(s) == s
}
func validCuratedURL(raw, host, path string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() == host && u.User == nil && u.Port() == "" && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && strings.HasPrefix(u.Path, path)
}
func (p curatedLandmarkPin) validSource() bool {
	if !licensedCity(p.City) || !strings.HasPrefix(p.FeatureID, p.City+"-") || !validID.MatchString(p.FeatureID) || p.Usage != houses.PhotoDisplayOnly || p.GenerationEligible || p.CurrentAppearanceVerified || len(p.Center) != 2 || !digestHex(p.GeometrySHA256, 64) || !digestHex(p.OriginalSHA1, 40) || !digestHex(p.MediaSHA256, 64) || p.Bytes <= 0 || p.Bytes > curatedLandmarkMaxBytes || p.Width <= 0 || p.Height <= 0 || int64(p.Width)*int64(p.Height) > 50_000_000 || p.Author == "" || p.VisualScope == "" || p.EvidenceRef == "" {
		return false
	}
	if !validCuratedURL(p.SourcePage, "commons.wikimedia.org", "/wiki/File:") || !validCuratedURL(p.OriginalURL, "upload.wikimedia.org", "/wikipedia/commons/") || !(validCuratedURL(p.MediaURL, "upload.wikimedia.org", "/wikipedia/commons/") || validCuratedURL(p.MediaURL, "thumb.wikimedia.org", "/wikipedia/commons/thumb/")) {
		return false
	}
	if _, e := time.Parse(time.RFC3339, p.CheckedAt); e != nil {
		return false
	}
	if p.CaptureDate != "" {
		if _, e := time.Parse(time.DateOnly, p.CaptureDate); e != nil {
			return false
		}
	}
	u, e := url.Parse(p.LicenseURL)
	if e != nil || !validCuratedURL(p.LicenseURL, "creativecommons.org", "/") {
		return false
	}
	path := strings.TrimSuffix(u.Path, "/")
	switch p.License {
	case "CC0":
		return path == "/publicdomain/zero/1.0"
	case "CC BY 4.0":
		return path == "/licenses/by/4.0"
	case "CC BY-SA 3.0", "CC BY-SA 4.0":
		return path == "/licenses/by-sa/"+strings.TrimPrefix(p.License, "CC BY-SA ")
	}
	return false
}
func (m *Map) curatedBinding(p curatedLandmarkPin, f *Feature) bool {
	if f == nil || f.ID != p.FeatureID || f.Properties.Name != p.RawName || f.Properties.Address != p.RawAddress || f.Properties.SourceURL != p.RawSourceURL || f.Geometry.Type != p.GeometryType || len(f.center) != 2 || len(p.Center) != 2 || math.Abs(f.center[0]-p.Center[0]) > 1e-9 || math.Abs(f.center[1]-p.Center[1]) > 1e-9 {
		return false
	}
	g := f.Geometry
	if p.City == "samui" {
		idx := m.indexes[p.City]
		if idx == nil || !digestHex(p.TransportSHA256, 64) || idx.freeTransportSHA256 != p.TransportSHA256 {
			return false
		}
		if m.osm != nil {
			if a, ok := m.osm.results[f.ID]; ok && a.Decision == "accepted" && a.Scope == "site" {
				return false
			}
		}
		var ok bool
		g, ok = freeOriginalGeometry(idx, f)
		if !ok {
			return false
		}
	} else {
		d := m.metro[p.City]
		if d == nil || d.manifest.City != p.City || d.manifest.FootprintsSHA256 != p.FootprintsSHA256 || d.manifest.Snapshot != p.Snapshot {
			return false
		}
	}
	return freeGeometryDigest(g) == p.GeometrySHA256
}

// Disabled by default; called only after verified owner-only runtime gate.
func (m *Map) EnableCuratedLandmarkPhotos(dir string) error {
	f, e := os.Open(filepath.Join(dir, "curated-landmark-pins-v1.json"))
	if e != nil {
		return e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 1<<20))
	if e != nil {
		return e
	}
	digest := sha256.Sum256(b)
	if hex.EncodeToString(digest[:]) != curatedLandmarkSHA {
		return errors.New("curated landmark manifest checksum")
	}
	var data curatedLandmarkManifest
	if json.Unmarshal(b, &data) != nil || data.Version != 1 || len(data.Records) != 15 {
		return errors.New("curated landmark manifest invalid")
	}
	records := map[string]curatedLandmarkPin{}
	houseIDs := map[string]string{}
	for _, p := range data.Records {
		if !p.validSource() || records[p.FeatureID].FeatureID != "" {
			return errors.New("curated landmark pin invalid")
		}
		f, ok := m.Feature(p.City, p.FeatureID)
		if !ok || !m.curatedBinding(p, f) {
			return errors.New("curated landmark physical binding mismatch")
		}
		records[p.FeatureID] = p
		id := (houses.House{CityID: p.City, FeatureID: p.FeatureID}).ID()
		if houseIDs[id] != "" {
			return errors.New("curated duplicate house")
		}
		houseIDs[id] = p.FeatureID
	}
	m.curatedLandmarkPins = records
	m.curatedLandmarkHouseIDs = houseIDs
	return nil
}
func (m *Map) attachCuratedLandmarkPhoto(d Detail, h houses.House, now time.Time) (Detail, bool) {
	p, ok := m.curatedLandmarkPins[d.ID]
	if !ok || d.City != p.City || h.Photo != nil || h.CityID != p.City || h.FeatureID != p.FeatureID {
		return d, false
	}
	checked, e := time.Parse(time.RFC3339, p.CheckedAt)
	if e != nil || checked.After(now.Add(time.Minute)) || now.Sub(checked) > 30*24*time.Hour {
		return d, false
	}
	f, ok := m.Feature(p.City, p.FeatureID)
	if !ok || !m.curatedBinding(p, f) {
		return d, false
	}
	no := false
	h.Photo = &houses.Photo{ID: h.ID(), Source: p.MediaURL, URL: houses.PhotoPath + h.ID(), Page: p.SourcePage, Author: p.Author, License: p.License, LicenseURL: p.LicenseURL, CheckedAt: p.CheckedAt, CoordinateKind: "building_subject", IdentityBasis: "reviewed_exact_subject", SubjectID: p.FeatureID, SourceSHA1: p.OriginalSHA1, SourceSHA256: p.MediaSHA256, SourceBytes: p.Bytes, CaptureDate: p.CaptureDate, CurrentAppearanceVerified: &no, Usage: houses.PhotoDisplayOnly, GenerationEligible: &no, VisualScope: p.VisualScope, OriginalURL: p.OriginalURL}
	d.PhotoStatus = "ready"
	d.Sources = append(d.Sources, Source{URL: p.SourcePage, Title: "Wikimedia Commons · " + p.License, License: p.License, LicenseURL: p.LicenseURL, Snapshot: p.CaptureDate})
	h.ResearchSources = d.Sources
	d.House = h
	return d, true
}

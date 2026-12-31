package citymap

import (
	"math"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

const mskDatedPhotoPack = "731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade"
const mskDatedPhotoSnapshot = "2026-12-29T00:11:00Z"
const mskDatedPhotoCheckedAt = "2026-12-31T06:03:00Z"

// MskDatedPhotoPin contains independently reviewed physical-building exterior
// evidence, never a generalized photo search relaxation. Only the three exact
// immutable Moscow pack contours may use these dated original photos in display-only mode.
type MskDatedPhotoPin struct {
	ID, Address, SourceURL, ImportCheckedAt                                                                               string
	Lat, Lon                                                                                                              float64
	Bounds                                                                                                                Bounds
	Title, Page, Image, FileSHA1, PreviewSHA256, Author, License, LicenseURL, CaptureDate, RawDate, Description, Category string
	PageID, Revision                                                                                                      int
	HasCamera                                                                                                             bool
	CameraLat, CameraLon                                                                                                  float64
}

var mskDatedPhotoPins = []MskDatedPhotoPin{
	{
		ID:            "msk-osm-relation-368313",
		Address:       "Страстной бульвар, 5",
		SourceURL:     "https://www.openstreetmap.org/relation/368313",
		Title:         "File:20250808 1st Female Gymnasium, Moscow.jpg",
		Page:          "https://commons.wikimedia.org/wiki/File:20250808_1st_Female_Gymnasium,_Moscow.jpg",
		Image:         "https://thumb.wikimedia.org/wikipedia/commons/thumb/e/e6/20250808_1st_Female_Gymnasium%2C_Moscow.jpg/960px-20250808_1st_Female_Gymnasium%2C_Moscow.jpg",
		FileSHA1:      "e626887cad22518a19e17e22ac14c4486c5b670d",
		PreviewSHA256: "26e0ec8ea9d5ddd82de3da4ab47b51ec2be828a1a2c17703e21edf1189b17a6d",
		Author:        "Sergey A. / Sergey A.",
		License:       "CC BY 4.0",
		LicenseURL:    "https://creativecommons.org/licenses/by/4.0/",
		CaptureDate:   "2025-08-08",
		RawDate:       "8 August 2025 (according to Exif data)",
		Description:   "Бывшая первая женская гимназия, Москва.",
		Category:      "Category:1st Female Gymnasium, Moscow",
		Lat:           55.7667112, Lon: 37.6085844, Bounds: Bounds{37.6080171, 55.7663725, 37.6091517, 55.7670499},
		PageID: 171972040, Revision: 1307078607,
		HasCamera: true, CameraLat: 55.7660157, CameraLon: 37.6094225,
	},
	{
		ID:            "msk-osm-relation-2861679",
		Address:       "улица Воронцово Поле, 6-8 с1",
		SourceURL:     "https://www.openstreetmap.org/relation/2861679",
		Title:         "File:Bardygin mansion.jpg",
		Page:          "https://commons.wikimedia.org/wiki/File:Bardygin_mansion.jpg",
		Image:         "https://upload.wikimedia.org/wikipedia/commons/d/d6/Bardygin_mansion.jpg",
		FileSHA1:      "a2526a0537dbfe0e0e057e84940a3569c72b4051",
		PreviewSHA256: "bc49d5c53f7d2cd9eba2a148b500a01fa1d4fc472694fddef261fb5833a1681a",
		Author:        "CaneCorso",
		License:       "CC BY-SA 4.0",
		LicenseURL:    "https://creativecommons.org/licenses/by-sa/4.0/",
		CaptureDate:   "2018-04-12",
		RawDate:       "2018-04-12 10:08:43",
		Description:   "«Дом беседующих змей» работы скульптора Ивана Барютина, главный особняк усадьбы Латышевых — Бахрушиных — Бардыгиных в Москве по адресу Воронцово поле, 6-8. С 1952 года принадлежит посольству Индии.",
		Category:      "Category:Latyshevy-Bakhrushiny-Bardyginy estate",
		Lat:           55.75284245, Lon: 37.64984265, Bounds: Bounds{37.6495548, 55.7526999, 37.6501305, 55.752985},
		PageID: 74571428, Revision: 1080954271,
	},
	{
		ID: "msk-osm-way-31251336", ImportCheckedAt: "2026-12-31T06:45:00Z", Address: "Дегтярный переулок, 6 с1", SourceURL: "https://www.openstreetmap.org/way/31251336",
		Title:    "File:Дегтярный пер, 6.jpg",
		Page:     "https://commons.wikimedia.org/wiki/File:%D0%94%D0%B5%D0%B3%D1%82%D1%8F%D1%80%D0%BD%D1%8B%D0%B9_%D0%BF%D0%B5%D1%80,_6.jpg",
		Image:    "https://thumb.wikimedia.org/wikipedia/commons/thumb/6/63/%D0%94%D0%B5%D0%B3%D1%82%D1%8F%D1%80%D0%BD%D1%8B%D0%B9_%D0%BF%D0%B5%D1%80%2C_6.jpg/960px-%D0%94%D0%B5%D0%B3%D1%82%D1%8F%D1%80%D0%BD%D1%8B%D0%B9_%D0%BF%D0%B5%D1%80%2C_6.jpg",
		FileSHA1: "380731c0dff27651cae8084301206b227c29c0ac", PreviewSHA256: "3b51cd83e1529aa033dc9e3a791d18fd6207e0d59a08051d13b16de83d202553",
		Author: "AKfounder", License: "CC BY-SA 4.0", LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/",
		CaptureDate: "2015-07-30", RawDate: "2015-07-30 17:48:37", Description: "Доходный дом В. С. Баскакова построен в 1910 году по проекту архитектора О. Г. Пиотровича",
		Category: "Category:Degtyarny Lane", Lat: 55.76854865, Lon: 37.603625300000004, Bounds: Bounds{37.6030283, 55.7683217, 37.6042223, 55.7687756},
		PageID: 41974841, Revision: 1184863705,
	},
}

func FindMskDatedPhotoPin(id string) (MskDatedPhotoPin, bool) {
	for _, p := range mskDatedPhotoPins {
		if p.ID == id {
			return p, true
		}
	}
	return MskDatedPhotoPin{}, false
}

func (p MskDatedPhotoPin) importCheckedAt() string {
	if p.ImportCheckedAt != "" {
		return p.ImportCheckedAt
	}
	return mskDatedPhotoCheckedAt
}
func (p MskDatedPhotoPin) Matches(req ResearchRequest) bool {
	return req.City == "msk" && req.ID == p.ID && req.Scope == "building" && req.ExplicitPhoto &&
		req.Address == p.Address && req.PhotoSourceURL == p.SourceURL && req.PhotoSnapshot == mskDatedPhotoSnapshot &&
		req.PhotoFootprintsSHA256 == mskDatedPhotoPack && math.Abs(req.Lat-p.Lat) < 1e-7 && math.Abs(req.Lon-p.Lon) < 1e-7 &&
		(req.RetrievalIdentity == nil || req.RetrievalIdentity.Scope == "building")
}

func (p MskDatedPhotoPin) Licensed(checked time.Time) *LicensedPhoto {
	photo := &LicensedPhoto{Source: p.Image, Page: p.Page, Author: p.Author, License: p.License, LicenseURL: p.LicenseURL,
		CheckedAt: checked.UTC().Format(time.RFC3339), Lat: p.Lat, Lon: p.Lon, CoordinateKind: "building_subject", IdentityBasis: "reviewed_exact_subject",
		SubjectID: p.ID, SourceSHA1: p.FileSHA1, SourceSHA256: p.PreviewSHA256, Usage: houses.PhotoDisplayOnly, CaptureDate: p.CaptureDate}
	if p.HasCamera {
		lat, lon := p.CameraLat, p.CameraLon
		photo.CameraLat = &lat
		photo.CameraLon = &lon
	}
	return photo
}
func (p MskDatedPhotoPin) MatchesPhoto(photo *LicensedPhoto) bool {
	if photo == nil {
		return false
	}
	if p.HasCamera {
		if photo.CameraLat == nil || photo.CameraLon == nil || math.Abs(*photo.CameraLat-p.CameraLat) > 1e-6 || math.Abs(*photo.CameraLon-p.CameraLon) > 1e-6 {
			return false
		}
	} else if photo.CameraLat != nil || photo.CameraLon != nil {
		return false
	}
	return photo != nil && photo.Usage == houses.PhotoDisplayOnly && photo.SubjectID == p.ID && photo.IdentityBasis == "reviewed_exact_subject" &&
		photo.CoordinateKind == "building_subject" && photo.SourceSHA1 == p.FileSHA1 && photo.SourceSHA256 == p.PreviewSHA256 &&
		photo.Author == p.Author && photo.License == p.License && photo.LicenseURL == p.LicenseURL && photo.Page == p.Page && photo.Source == p.Image &&
		photo.CaptureDate == p.CaptureDate && math.Abs(photo.Lat-p.Lat) < 1e-7 && math.Abs(photo.Lon-p.Lon) < 1e-7
}

func mskDatedPhotoFeatureByHouseID(id string) (string, bool) {
	for _, p := range mskDatedPhotoPins {
		if (houses.House{CityID: "msk", FeatureID: p.ID}).ID() == id {
			return p.ID, true
		}
	}
	return "", false
}

func photoCaptureTitle(p *LicensedPhoto) string {
	title := "Wikimedia Commons · " + p.License
	if p.CaptureDate != "" {
		title += " · фото " + p.CaptureDate + " (актуальный вид не подтверждён)"
	}
	return title
}
func housePhotoFromLicensed(h houses.House, p *LicensedPhoto) *houses.Photo {
	hphoto := &houses.Photo{ID: h.ID(), Source: p.Source, URL: houses.PhotoPath + h.ID(), Page: p.Page, Author: p.Author, License: p.License, LicenseURL: p.LicenseURL,
		CheckedAt: p.CheckedAt, CoordinateKind: p.CoordinateKind, IdentityBasis: p.IdentityBasis, SubjectID: p.SubjectID, SourceSHA1: p.SourceSHA1, SourceSHA256: p.SourceSHA256,
		Usage: p.Usage, GenerationEligible: photoGenerationEligible(p), CaptureDate: p.CaptureDate}
	if p.CaptureDate != "" {
		current := false
		hphoto.CurrentAppearanceVerified = &current
	}
	return hphoto
}

// Static import is a pure GET projection; exact pack/source and original
// address must still match. A reviewed source expires after the same 30-day
// metadata validity period used for all new display-only photos.
func (m *Map) attachMskDatedPhoto(d Detail, h houses.House, now time.Time) (Detail, bool) {
	p, ok := FindMskDatedPhotoPin(d.ID)
	if !ok || d.City != "msk" || h.Photo != nil || m.metro["msk"] == nil {
		return d, false
	}
	pack := m.metro["msk"]
	if pack.manifest.FootprintsSHA256 != mskDatedPhotoPack || pack.manifest.Snapshot != mskDatedPhotoSnapshot {
		return d, false
	}
	f, ok := m.Feature("msk", d.ID)
	if !ok || f.Properties.Address != p.Address || f.Properties.SourceURL != p.SourceURL || f.box != p.Bounds ||
		math.Abs(f.center[0]-p.Lon) >= 1e-7 || math.Abs(f.center[1]-p.Lat) >= 1e-7 {
		return d, false
	}
	// Exact raw numbered address remains the identity, never inferred alias.
	if strings.TrimSpace(h.Address) != p.Address {
		return d, false
	}
	checked, e := time.Parse(time.RFC3339, p.importCheckedAt())
	if e != nil || checked.After(now.Add(time.Minute)) || now.Sub(checked) > 30*24*time.Hour {
		return d, false
	}
	photo := p.Licensed(checked)
	if !validLicensedPhoto(photo) || !p.MatchesPhoto(photo) {
		return d, false
	}
	h.Photo = housePhotoFromLicensed(h, photo)
	d.PhotoStatus = "ready"
	d.Sources = append(d.Sources, Source{URL: photo.Page, Title: photoCaptureTitle(photo), License: photo.License, LicenseURL: photo.LicenseURL, Snapshot: photo.CaptureDate})
	h.ResearchSources = d.Sources
	d.House = h
	return d, true
}

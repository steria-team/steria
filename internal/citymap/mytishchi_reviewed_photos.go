package citymap

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"

	"github.com/steria-team/steria/internal/houses"
)

// Independently reviewed, licensed, dated images in Mytishchi.
// Four street pins and 63 later citywide pins remain separately immutable. The archived preview is immutable, not a claim of present-day
// appearance; an offline copy cannot become a different source image.
// The original file/author/license remain explicit. No API discovery,
// third-party request, persistent write, or paid search on a card read.
const (
	mytishchiPhotoSnapshot   = "2027-01-01T00:04:00Z"
	mytishchiPhotoFootprints = "b7b135b5e635c1f4726d4d58ef6695885a70cd3e10c46b05def889d46869ed60"
	mytishchiPhotoCheckedAt  = "2027-01-02T04:16:00Z"
)

//go:embed mytishchi_reviewed_media/*.jpg
var mytishchiPhotoMedia embed.FS

type mytishchiPhotoPin struct {
	id, address, rawName, sourceURL, geometrySHA256       string
	page, originalURL, author, license, licenseURL        string
	captureDate, visualScope, originalSHA1, previewSHA256 string
	previewBytes                                          int
	asset                                                 string
	provider, checkedAt, sourceDate                       string
}

var mytishchiPhotoPins = append([]mytishchiPhotoPin{
	{
		id: "msk-osm-way-137207963", address: "Мытищи, улица Веры Волошиной, 56", rawName: "",
		sourceURL: "https://www.openstreetmap.org/way/137207963", geometrySHA256: "9d66a6a995119a0634691145dd349f9a4887f8f4f00183338824c80fbccc30da",
		page: "https://commons.wikimedia.org/wiki/File:Mytishchi,_Very_Voloshinoy_Street_56_(31633951421).jpg", originalURL: "https://upload.wikimedia.org/wikipedia/commons/8/8f/Mytishchi,_Very_Voloshinoy_Street_56_(31633951421).jpg",
		author: "Gennady Grachev", license: "CC BY 2.0", licenseURL: "https://creativecommons.org/licenses/by/2.0/",
		captureDate: "2016-10-12", visualScope: "Датированный внешний вид; фасад частично закрыт деревьями и ограждёнными сооружениями. Уменьшенная копия без кадрирования.",
		originalSHA1: "1b0a2b9ddeab46a6ddc7c5f2e4339b49f8f56785", previewSHA256: "d22552ddb66d468022e49f987a9c200995c23d2d7d56fd3c90e861aafb77fe16", previewBytes: 207894, asset: "56-preview.jpg",
	},
	{
		id: "msk-osm-way-371905930", address: "Мытищи, улица Веры Волошиной, 12", rawName: "Бизнес-центр \"Разумихин\"",
		sourceURL: "https://www.openstreetmap.org/way/371905930", geometrySHA256: "5227fbf2fddfaef60ba3ad3b75785e7e95ab1155ad8c320bb1343e9af0d9d56a",
		page: "https://commons.wikimedia.org/wiki/File:%D0%A0%D0%BE%D1%81%D1%81%D0%B8%D0%B9%D1%81%D0%BA%D0%B8%D0%B9_%D1%83%D0%BD%D0%B8%D0%B2%D0%B5%D1%80%D1%81%D0%B8%D1%82%D0%B5%D1%82_%D0%BA%D0%BE%D0%BE%D0%BF%D0%B5%D1%80%D0%B0%D1%86%D0%B8%D0%B8_.jpg", originalURL: "https://upload.wikimedia.org/wikipedia/commons/2/21/%D0%A0%D0%BE%D1%81%D1%81%D0%B8%D0%B9%D1%81%D0%BA%D0%B8%D0%B9_%D1%83%D0%BD%D0%B8%D0%B2%D0%B5%D1%80%D1%81%D0%B8%D1%82%D0%B5%D1%82_%D0%BA%D0%BE%D0%BE%D0%BF%D0%B5%D1%80%D0%B0%D1%86%D0%B8%D0%B8_.jpg",
		author: "Недбайлова", license: "CC BY-SA 4.0", licenseURL: "https://creativecommons.org/licenses/by-sa/4.0/",
		captureDate: "2015-08-03", visualScope: "Бывший корпус РУК, ныне БЦ «Разумихин». Дата съёмки по EXIF; на странице источника указано 2016-04-07. Уменьшенная копия без кадрирования.",
		originalSHA1: "2055d045cb83b6db279d9a84a3bb865db48decbd", previewSHA256: "d3861c2a9e5bcf49d234ded77df388ffaeb7e664ad28f2da582172ee30d278c3", previewBytes: 179339, asset: "12-preview.jpg",
	},
	{
		id: "msk-osm-way-49696071", address: "Мытищи, улица Веры Волошиной, 54А", rawName: "",
		sourceURL: "https://www.openstreetmap.org/way/49696071", geometrySHA256: "5d2e20a96e979266ce9172937459eeaaaad7539e35cfc2c60cf15975851c0c7c",
		page: "https://commons.wikimedia.org/wiki/File:Mytishchi,_Very_Voloshinoy_Street_54_kindergarten_(31750372915).jpg", originalURL: "https://upload.wikimedia.org/wikipedia/commons/6/67/Mytishchi,_Very_Voloshinoy_Street_54_kindergarten_(31750372915).jpg",
		author: "Gennady Grachev", license: "CC BY 2.0", licenseURL: "https://creativecommons.org/licenses/by/2.0/",
		captureDate: "2016-10-12", visualScope: "Детский сад 54А на переднем плане. Высотные здания на заднем плане — другие объекты. Уменьшенная копия без кадрирования.",
		originalSHA1: "2bf17db363a5bffddbc5193fa7a2622fa59d3695", previewSHA256: "111d41ceac77ead47121131a9d622af2800846b485fa8c9e2d810ff35bb176ce", previewBytes: 144784, asset: "54a-preview.jpg",
	},
	{
		id: "msk-osm-way-643163581", address: "Мытищи, улица Веры Волошиной, 37", rawName: "",
		sourceURL: "https://www.openstreetmap.org/way/643163581", geometrySHA256: "f5dc050a3287cfe0e372dc019c520e1474eadab208d120bfe1b35e5c0466989e",
		page: "https://commons.wikimedia.org/wiki/File:Mytishchi,_Very_Voloshinoy_Street_37_(31603388942).jpg", originalURL: "https://upload.wikimedia.org/wikipedia/commons/4/41/Mytishchi,_Very_Voloshinoy_Street_37_(31603388942).jpg",
		author: "Gennady Grachev", license: "CC BY 2.0", licenseURL: "https://creativecommons.org/licenses/by/2.0/",
		captureDate: "2016-10-12", visualScope: "Историческое фото: здание в процессе строительства в 2016 году. Это не современный фасад. Уменьшенная копия без кадрирования.",
		originalSHA1: "1ddb00197deed783fab34b642b311984c8c20fdc", previewSHA256: "19d5a4a2c5a0e0d4565dc03499b9d9a9211952c15d1ed76ddfd6e733890470ce", previewBytes: 173833, asset: "37-preview.jpg",
	},
}, mytishchiCityPhotoPins...)

func findMytishchiPhotoPin(id string) (mytishchiPhotoPin, bool) {
	for _, p := range mytishchiPhotoPins {
		if p.id == id {
			return p, true
		}
	}
	return mytishchiPhotoPin{}, false
}

func mytishchiPhotoFeatureByHouseID(id string) (string, bool) {
	for _, p := range mytishchiPhotoPins {
		if (houses.House{CityID: "msk", FeatureID: p.id}).ID() == id {
			return p.id, true
		}
	}
	return "", false
}

func (p mytishchiPhotoPin) matchesFeature(f *Feature) bool {
	return f != nil && f.ID == p.id && f.Properties.DistrictID == MytishchiLocality &&
		f.Properties.Source == "OpenStreetMap" && f.Properties.SourceURL == p.sourceURL &&
		f.Properties.Name == p.rawName && f.Properties.Address == p.address &&
		f.Properties.SiteIdentity == nil && f.Properties.SiteScope == "" &&
		freeGeometryDigest(f.Geometry) == p.geometrySHA256
}

func (m *Map) attachMytishchiReviewedPhoto(d Detail, h houses.House) (Detail, bool) {
	p, ok := findMytishchiPhotoPin(d.ID)
	if !ok || d.City != "msk" || d.DistrictID != MytishchiLocality ||
		h.Photo != nil || h.CityID != "msk" || h.DistrictID != MytishchiLocality ||
		h.FeatureID != p.id || h.Address != p.address {
		return d, false
	}
	base := m.metro["msk"]
	if base == nil || base.mytishchi == nil {
		return d, false
	}
	ext := base.mytishchi
	if ext.manifest.Snapshot != mytishchiPhotoSnapshot || ext.manifest.FootprintsSHA256 != mytishchiPhotoFootprints {
		return d, false
	}
	f, found := ext.byIDLocal(p.id)
	if !found || !p.matchesFeature(f) {
		return d, false
	}
	no := false
	checkedAt, provider := p.checkedAt, p.provider
	if provider == "" {
		checkedAt, provider = mytishchiPhotoCheckedAt, "Wikimedia Commons"
	}
	h.Photo = &houses.Photo{
		ID: h.ID(), URL: houses.PhotoPath + h.ID(), Source: p.originalURL,
		Page: p.page, OriginalURL: p.originalURL, Author: p.author, License: p.license,
		LicenseURL: p.licenseURL, CaptureDate: p.captureDate, VisualScope: p.visualScope,
		CurrentAppearanceVerified: &no, CheckedAt: checkedAt,
		CoordinateKind: "building_subject", IdentityBasis: "reviewed_exact_subject", SubjectID: p.id,
		SourceSHA1: p.originalSHA1, SourceSHA256: p.previewSHA256, SourceBytes: p.previewBytes,
		LocalAsset: p.asset, Usage: houses.PhotoDisplayOnly,
	}
	d.PhotoStatus = "ready"
	sourceDate := p.captureDate
	if p.sourceDate != "" {
		sourceDate = p.sourceDate
	}
	d.Sources = append(d.Sources, Source{URL: p.page, Title: provider + " · " + p.license + " · " + p.visualScope, License: p.license, LicenseURL: p.licenseURL, Snapshot: sourceDate})
	h.ResearchSources = d.Sources
	d.House = h
	return d, true
}

// MytishchiReviewedPhotoBytes validates the exact local publication pin before
// reading its embedded copy. No arbitrary filenames, external fallback or
// source override. The HTTP layer calls this only for LocalAsset photos.
func MytishchiReviewedPhotoBytes(photo *houses.Photo) ([]byte, error) {
	if photo == nil {
		return nil, errors.New("missing reviewed photo")
	}
	p, ok := findMytishchiPhotoPin(photo.SubjectID)
	if !ok || photo.ID != (houses.House{CityID: "msk", FeatureID: p.id}).ID() ||
		!photo.DisplayOnly() || photo.LocalAsset != p.asset || photo.Source != p.originalURL ||
		photo.OriginalURL != p.originalURL || photo.Page != p.page || photo.SourceSHA1 != p.originalSHA1 ||
		photo.SourceSHA256 != p.previewSHA256 || photo.SourceBytes != p.previewBytes {
		return nil, errors.New("reviewed photo metadata mismatch")
	}
	return checkedMytishchiPhotoBytes(p)
}

func checkedMytishchiPhotoBytes(p mytishchiPhotoPin) ([]byte, error) {
	raw, err := mytishchiPhotoMedia.ReadFile("mytishchi_reviewed_media/" + p.asset)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(raw)
	if len(raw) != p.previewBytes || hex.EncodeToString(digest[:]) != p.previewSHA256 {
		return nil, errors.New("reviewed photo bytes changed")
	}
	return raw, nil
}

// MytishchiReviewedPhotoVisualScope exposes only the reviewed public, literal
// scope strings, even when a card passes through the guest JSON projection
// (where the internal local asset marker is not serialized).
func MytishchiReviewedPhotoVisualScope(h houses.House) string {
	p, ok := findMytishchiPhotoPin(h.FeatureID)
	photo := h.Photo
	if !ok || h.CityID != "msk" || h.DistrictID != MytishchiLocality ||
		photo == nil || photo.SubjectID != p.id || photo.Page != p.page ||
		photo.SourceSHA1 != p.originalSHA1 || photo.VisualScope != p.visualScope ||
		photo.CaptureDate != p.captureDate {
		return ""
	}
	return p.visualScope
}

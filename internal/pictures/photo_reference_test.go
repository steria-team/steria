package pictures

import (
	"github.com/steria-team/steria/internal/citymap"
	"testing"
)

func TestStrictCommonsPhotoReferenceAndPhotoWithoutLicense(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", PhotoOnly: true, ExplicitPhoto: true, Lat: 55.75, Lon: 37.62}
	p := commonsPage{Title: "File:Exact house.jpg", Coordinates: []commonsCoord{{Lat: req.Lat, Lon: req.Lon}}, ImageInfo: []commonsImage{{DescriptionURL: "https://commons.wikimedia.org/wiki/File:Exact_house.jpg", ThumbURL: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/ab/Exact_house.jpg/960px-Exact_house.jpg", MediaType: "BITMAP", MIME: "image/jpeg", Width: 960, Height: 640, ExtMetadata: map[string]commonsMeta{}}}}
	match := func(p commonsPage) bool { return p.Title == "File:Exact house.jpg" }
	ref := strictCommonsPhotoReference(req, p, match)
	if !ref.ValidDiscovery() || !ref.DiscoveryOnly {
		t.Fatal(ref)
	}
	chosen, _ := selectCommonsPhoto(req, []commonsPage{p}, match, true)
	// A file that names neither its author nor its licence is used too, and the
	// card says so.
	if chosen == nil || chosen.Author != "Автор не указан" || chosen.License != "Лицензия не указана" || chosen.LicenseURL != "" {
		t.Fatal(chosen)
	}
	if strictCommonsPhotoReference(req, p, func(commonsPage) bool { return false }) != nil {
		t.Fatal("wrong identity")
	}
	p.Coordinates = append(p.Coordinates, commonsCoord{Lat: 55.8, Lon: 37.62})
	if strictCommonsPhotoReference(req, p, match) != nil {
		t.Fatal("conflicting coordinates")
	}
	p.Coordinates = p.Coordinates[:1]
	p.ImageInfo[0].DescriptionURL += "?token=private"
	if strictCommonsPhotoReference(req, p, match) != nil {
		t.Fatal("query URL accepted")
	}
}

package pictures

import (
	"github.com/steria-team/steria/internal/citymap"
	"testing"
)

func TestCommonsPhotoRequiresLicenseProximityAndIdentity(t *testing.T) {
	req := citymap.ResearchRequest{City: "samui", Name: "Example Hotel", Address: "25 Shore Road", Lat: 9.5, Lon: 100}
	candidate := func() commonsPage {
		return commonsPage{Title: "File:Example Hotel facade.jpg", Coordinates: []commonsCoord{{Lat: 9.5, Lon: 100}}, ImageInfo: []commonsImage{{ThumbURL: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a1/Test.jpg/960px-Test.jpg", DescriptionURL: "https://commons.wikimedia.org/wiki/File:Test.jpg", MIME: "image/jpeg", MediaType: "BITMAP", Width: 960, Height: 500, ExtMetadata: map[string]commonsMeta{"Artist": {Value: "<a>Public Photographer</a>"}, "LicenseShortName": {Value: "CC BY 4.0"}, "LicenseUrl": {Value: "https://creativecommons.org/licenses/by/4.0/"}, "ImageDescription": {Value: "Example Hotel, 25 Shore Road, facade"}}}}}
	}
	good := candidate()
	if p := chooseCommonsPhoto(req, []commonsPage{good}); p == nil || p.Author != "Public Photographer" || p.License != "CC BY 4.0" {
		t.Fatal(p)
	}
	for _, mutate := range []func(*commonsPage){
		func(p *commonsPage) { p.Coordinates[0].Lat = 9.51 },
		func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["LicenseShortName"] = commonsMeta{Value: "CC BY-SA 4.0"}
		},
		func(p *commonsPage) {
			p.Title = "File:Different Hotel.jpg"
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Different Hotel 25 Shore Road"}
		},
		func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Example Hotel 26 Shore Road"}
		},
		func(p *commonsPage) { p.ImageInfo[0].ThumbURL = "https://booking.com/private.jpg" },
		func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["Restrictions"] = commonsMeta{Value: "Personality rights"}
		},
	} {
		p := candidate()
		mutate(&p)
		if got := chooseCommonsPhoto(req, []commonsPage{p}); got != nil {
			t.Fatal(got)
		}
	}
}

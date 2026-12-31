package pictures

import (
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func TestNYCCommonsExactAddressAndIdentity(t *testing.T) {
	req := citymap.ResearchRequest{City: "nyc", Name: "Empire State Building", Address: "350 5 ave", Scope: "building", ExplicitPhoto: true}
	page := func(title, desc string) commonsPage {
		return commonsPage{Title: title, ImageInfo: []commonsImage{{ExtMetadata: map[string]commonsMeta{"ImageDescription": {Value: desc}}}}}
	}
	names := []string{"empire state building"}
	positive := page("File:Empire State Building Manhattan exterior.jpg", "Exterior of Empire State Building at 350 Fifth Avenue, Manhattan, New York.")
	if !nycCommonsIdentity(req, positive, names, false) {
		t.Fatal("exact licensed photo identity rejected")
	}
	for _, bad := range []commonsPage{
		page("File:Empire State Building Manhattan exterior.jpg", "Exterior of Empire State Building at 351 Fifth Avenue, Manhattan, New York."),
		page("File:Empire State Building Manhattan exterior.jpg", "Exterior of Empire State Building at 350-352 Fifth Avenue, Manhattan."),
		page("File:Empire State Building exterior.jpg", "Exterior of Empire State Building at 350 Fifth Avenue, Brooklyn, New York."),
		page("File:Empire State Building Manhattan exterior.jpg", "Exterior of Empire State Building at 350 Fifth Avenue 352, Manhattan."),
		page("File:Empire State Building Manhattan exterior.jpg", "Interior of Empire State Building at 350 Fifth Avenue, Manhattan."),
		page("File:Empire State Building Manhattan exterior.jpg", "Exterior of a building beside Empire State Building at 350 Fifth Avenue, Manhattan."),
		page("File:Empire State Building exterior.jpg", "Exterior of Empire State Building at 350 Fifth Avenue."),
	} {
		if nycCommonsIdentity(req, bad, names, false) {
			t.Fatal("unsafe NYC photo identity accepted", bad)
		}
	}
	req.Name = ""
	addressOnly := page("File:350 Fifth Avenue Manhattan exterior.jpg", "Exterior of building at 350 5th Ave, Manhattan.")
	if !nycCommonsIdentity(req, addressOnly, nil, true) {
		t.Fatal("current exact address-only photo rejected")
	}
	for _, bad := range []commonsPage{
		page("File:350 Fifth Avenue Manhattan exterior.jpg", "Exterior of building at 350 Fifth Avenue, Manhattan; 351 Fifth Avenue."),
		page("File:350 Fifth Avenue and 352 Fifth Avenue exterior.jpg", "Exterior at 350 Fifth Avenue, Manhattan."),
		page("File:Near 350 Fifth Avenue exterior.jpg", "Exterior near 350 Fifth Avenue, Manhattan."),
		page("File:350 Fifth Avenue Manhattan.jpg", "Interior at 350 5th Avenue, Manhattan."),
	} {
		if nycCommonsIdentity(req, bad, nil, true) {
			t.Fatal("unsafe address-only photo", bad)
		}
	}
	if _, _, ok := nycPhotoAddress("636 6 ave", "636 Avenue of the Americas, Manhattan"); !ok {
		t.Fatal("official street alias was not recognized")
	}
}

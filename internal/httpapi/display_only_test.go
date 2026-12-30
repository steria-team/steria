package httpapi

import (
	"encoding/json"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
	"net/http/httptest"
	"testing"
)

type displayOnlyIndex struct{ h houses.House }

func (i displayOnlyIndex) ByID(string) (houses.House, bool) { return i.h, true }
func TestDisplayOnlyPhotoHTTPNeverStartsEitherDrawing(t *testing.T) {
	h := houses.House{CityID: "msk", FeatureID: "display-test", Photo: &houses.Photo{Usage: houses.PhotoDisplayOnly, License: "CC BY-SA 4.0", Page: "https://commons.wikimedia.org/wiki/File:Example.jpg", Author: "Author", LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/"}}
	f := &betaIllustrator{beta: pictures.Picture{Status: pictures.Absent}}
	f.picture = pictures.Picture{Status: pictures.Absent}
	if got := illustrate(f, h); got.Illustration != "" || got.IllustrationBeta != "" || got.Photo == nil {
		t.Fatal(got)
	}
	for _, p := range []string{"/v1/illustration/test", "/v1/illustration/test/beta"} {
		r := httptest.NewRequest("POST", p, nil)
		r.SetPathValue("id", "test")
		w := httptest.NewRecorder()
		startIllustration(displayOnlyIndex{h}, f, nil)(w, r)
		var body struct{ Reason string }
		if w.Code != 404 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Reason != "photo_display_only" {
			t.Fatal(w.Code, w.Body)
		}
	}
	if f.pairStarts != 0 || f.betaStarts != 0 {
		t.Fatal("AI launched")
	}
}

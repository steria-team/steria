package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

// mapIndex finds a map building only by its contour, like a card without a
// photo.
type mapIndex struct{ h houses.House }

func (i mapIndex) ByID(string) (houses.House, bool) { return houses.House{}, false }
func (i mapIndex) ApproximateByID(id, city, feature string) (houses.House, bool) {
	return i.h, id == i.h.ID() && city == i.h.CityID && feature == i.h.FeatureID
}

func TestDrawingsDoNotDependOnThePhoto(t *testing.T) {
	h := houses.House{CityID: "msk", FeatureID: "msk-osm-way-1", Address: "Тверская улица, 1"}
	f := &betaIllustrator{beta: pictures.Picture{Status: pictures.Absent}}
	f.picture = pictures.Picture{Status: pictures.Absent}

	pinned := h
	pinned.Photo = &houses.Photo{Usage: houses.PhotoDisplayOnly, License: "CC BY-SA 4.0", Page: "https://commons.wikimedia.org/wiki/File:Example.jpg", Author: "Author"}
	got := illustrate(f, pinned)
	if got.Illustration == "" || got.IllustrationBeta == "" || strings.Contains(got.Illustration, "feature_id") {
		t.Fatal(got.Illustration, got.IllustrationBeta)
	}
	if raw, err := json.Marshal(got.Photo); err != nil || strings.Contains(string(raw), "usage") || strings.Contains(string(raw), "generation_eligible") {
		t.Fatal(string(raw), err)
	}

	got = illustrate(f, h)
	for i, address := range []string{got.Illustration, got.IllustrationBeta} {
		target, err := url.Parse(address)
		if err != nil || target.Query().Get("city") != "msk" || target.Query().Get("feature_id") != h.FeatureID {
			t.Fatal(address, err)
		}
		// Without the header of an explicit action nothing is paid for.
		for _, explicit := range []bool{false, true} {
			r := httptest.NewRequest("POST", address, nil)
			r.SetPathValue("id", h.ID())
			if explicit {
				r.Header.Set("X-Steria-Intent", "explicit-search")
			}
			w := httptest.NewRecorder()
			illustration(mapIndex{h}, f)(w, r)
			if !explicit && w.Code != 428 || explicit && w.Code != 202 {
				t.Fatal(address, explicit, w.Code, w.Body)
			}
		}
		if f.pairStarts+f.betaStarts != i+1 {
			t.Fatal("starts", f.pairStarts, f.betaStarts)
		}
		// Another contour finds nothing.
		r := httptest.NewRequest("GET", strings.Replace(address, "way-1", "way-2", 1), nil)
		r.SetPathValue("id", h.ID())
		w := httptest.NewRecorder()
		illustration(mapIndex{h}, f)(w, r)
		if w.Code != 404 {
			t.Fatal(w.Code)
		}
	}
}

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

func TestExactLegacyHousePublicRead(t *testing.T) {
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	purposes := &fakePurposes{status: pictures.Absent}
	illustrator := &fakeIllustrator{picture: pictures.Picture{Status: pictures.Absent}}
	app := New(index, illustrator, nil, purposes, "", nil)
	singer, ok := index.Find("Невский 28")
	if !ok {
		t.Fatal("known building missing")
	}
	var first, second *houses.House
	sameAddress := map[string]houses.House{}
	index.EachMapPoint(func(h *houses.House) {
		if first != nil {
			return
		}
		if old, ok := sameAddress[h.Address]; ok && old.ID() != h.ID() && (*old.Lat != *h.Lat || *old.Lon != *h.Lon) {
			a, b := old, *h
			first, second = &a, &b
		}
		sameAddress[h.Address] = *h
	})
	if first == nil {
		t.Fatal("no real identical-address distinct-coordinate pair in data")
	}
	for _, expected := range []houses.House{singer, *first, *second} {
		path := "/v1/house/id/" + expected.ID()
		for _, query := range []string{"", "?city=spb"} {
			res := request(app, "GET", path+query, "")
			var got struct {
				houses.House
				LegacyID string `json:"legacy_id"`
			}
			if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &got) != nil || got.LegacyID != expected.ID() || got.House.ID() != expected.ID() || got.Address != expected.Address || !reflect.DeepEqual(got.Lat, expected.Lat) || !reflect.DeepEqual(got.Lon, expected.Lon) || got.BuildingFacts == nil || res.Header().Get("X-Data-Attribution") == "" || res.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("exact legacy lookup failed: %s %d %s", path, res.Code, res.Body)
			}
		}
		if request(app, "HEAD", path, "").Code != 200 {
			t.Fatal("HEAD failed")
		}
		if request(app, "POST", path, "").Code != http.StatusMethodNotAllowed {
			t.Fatal("POST accepted")
		}
	}
	for _, path := range []string{
		singer.ID() + "?city=msk", singer.ID() + "?city=spb&city=msk", singer.ID() + "?address=another", "0000000000000000", "msk-osm-way-1", "nyc-oti-1", "%2F", "ABCDEF1234567890", "x",
	} {
		if res := request(app, "GET", "/v1/house/id/"+path, ""); res.Code != 404 {
			t.Fatalf("unexpected accepted ID %s: %d", path, res.Code)
		}
	}
	if res := request(app, "OPTIONS", "/v1/house/id/"+singer.ID(), ""); res.Code != http.StatusNoContent || res.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("CORS preflight %d", res.Code)
	}
	if purposes.started != 0 || illustrator.started != 0 {
		t.Fatal("public read spent credits")
	}
}

func TestExactLegacyHouseSameUnifiedProjectionAsAddress(t *testing.T) {
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	const id = "3e7bb3794d43ee29"
	original, ok := index.ByID(id)
	if !ok || original.Style != nil {
		t.Fatal("reviewed fixture changed")
	}
	m := &citymap.Map{}
	defer m.Close()
	m.SetUnifiedFreeClaims(func(city, gotID string) map[string][]citymap.Fact {
		if city != "spb" || gotID != id {
			return nil
		}
		return map[string][]citymap.Fact{"style": {{Value: "Сведения открытого источника", Source: citymap.Source{URL: "https://example.org/a"}, Confidence: "source_reported"}}}
	})
	var paid atomic.Int32
	if err = m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, true, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		paid.Add(1)
		return citymap.ResearchResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	app := New(index, nil, nil, nil, "", nil, m)
	exact := request(app, "GET", "/v1/house/id/"+id, "")
	old := request(app, "GET", "/v1/house?address="+url.QueryEscape(original.Address), "")
	var exactCard, oldCard houses.House
	if exact.Code != 200 || old.Code != 200 || json.Unmarshal(exact.Body.Bytes(), &exactCard) != nil || json.Unmarshal(old.Body.Bytes(), &oldCard) != nil {
		t.Fatal(exact.Code, exact.Body, old.Code, old.Body)
	}
	if exactCard.ID() != id || oldCard.ID() != id || !reflect.DeepEqual(exactCard.BuildingFacts, oldCard.BuildingFacts) || exactCard.BuildingFacts["style"].Value != "Сведения открытого источника" || exactCard.BuildingFacts["style"].Confidence != "source_reported" || exactCard.Style != nil || paid.Load() != 0 {
		t.Fatal("shared/normal card projection mismatch or paid work", exactCard, oldCard, paid.Load())
	}
}

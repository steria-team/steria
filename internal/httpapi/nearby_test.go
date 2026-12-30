package httpapi

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func TestNearby(test *testing.T) {
	index, err := loadHouses()
	if err != nil {
		test.Fatal(err)
	}
	handler := New(index, nil, nil, nil, "", nil)
	response := request(handler, "GET", "/v1/house/nearby?address="+url.QueryEscape("Невский 28"), "")
	var got struct {
		House  houses.House
		Nearby []houses.Neighbor
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &got) != nil {
		test.Fatalf("got %d: %s", response.Code, response.Body)
	}
	if got.House.Address != "г.Санкт-Петербург, Невский проспект, дом 28, литера А" || len(got.Nearby) != nearbyLimit {
		test.Fatalf("unexpected answer: %s", response.Body)
	}
	for position, house := range got.Nearby {
		if house.Lat == nil || house.Lon == nil || position > 0 && house.Distance < got.Nearby[position-1].Distance {
			test.Errorf("unexpected neighbour %d: %s", position, response.Body)
		}
	}
	if response.Header().Get("X-Data-Attribution") == "" {
		test.Error("missing attribution")
	}

	for query, status := range map[string]int{
		"address=":                      400,
		"address=a&lat=59.9":            400,
		"address=a&lat=x&lon=30":        400,
		"address=a&lat=NaN&lon=30":      400,
		"address=bad":                   404,
		"address=bad&lat=59.9&lon=30.3": 404,
	} {
		if response := request(handler, "GET", "/v1/house/nearby?"+query, ""); response.Code != status {
			test.Errorf("%s: got %d, want %d", query, response.Code, status)
		}
	}
}

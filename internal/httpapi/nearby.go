package httpapi

import (
	"errors"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

const nearbyLimit = 5

func nearby(index *houses.Index, illustrator Illustrator, purposes Purposes) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		address := query.Get("address")
		if address == "" {
			writeError(writer, http.StatusBadRequest, "address is required")
			return
		}
		near, err := point(query)
		if err != nil {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		house, neighbors, ok := index.Nearby(address, near, nearbyLimit)
		if !ok {
			log.Printf("house not found or ambiguous: address=%.256q", address)
			writeError(writer, http.StatusNotFound, "Could not get information at this address: "+address)
			return
		}
		house = describe(illustrator, purposes, house)
		for i := range neighbors {
			neighbors[i].House = describe(illustrator, purposes, neighbors[i].House)
		}
		attribute(writer)
		writeJSON(writer, http.StatusOK, map[string]any{"house": house, "nearby": neighbors})
	}
}

// point reads lat and lon, which are optional but only make sense together.
func point(query url.Values) (*houses.Point, error) {
	if !query.Has("lat") && !query.Has("lon") {
		return nil, nil
	}
	lat, latErr := strconv.ParseFloat(query.Get("lat"), 64)
	lon, lonErr := strconv.ParseFloat(query.Get("lon"), 64)
	if latErr != nil || lonErr != nil || !(math.Abs(lat) <= 90) || !(math.Abs(lon) <= 180) {
		return nil, errors.New("lat and lon must be coordinates in degrees")
	}
	return &houses.Point{Lat: lat, Lon: lon}, nil
}

func writeError(writer http.ResponseWriter, status int, text string) {
	writeJSON(writer, status, map[string]any{"message": map[string]string{"Error": text}})
}

func cityNearby(m *citymap.Map, illustrator Illustrator, purposes Purposes) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		city, id := query.Get("city"), query.Get("feature_id")
		origin, err := point(query)
		if err != nil {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		if id == "" && origin == nil {
			writeError(writer, http.StatusBadRequest, "feature_id or lat and lon required")
			return
		}
		result, err := m.Nearby(city, id, origin)
		if err != nil {
			status := http.StatusNotFound
			if errors.Is(err, citymap.ErrNearbyBusy) {
				status = http.StatusServiceUnavailable
			}
			writeError(writer, status, err.Error())
			return
		}
		if id != "" {
			result.House = describe(illustrator, purposes, result.House)
		}
		for i := range result.Nearby {
			result.Nearby[i].House = describe(illustrator, purposes, result.Nearby[i].House)
		}
		mapCityAttribution(writer, city)
		writer.Header().Set("Cache-Control", "no-store")
		writeJSON(writer, http.StatusOK, result)
	}
}

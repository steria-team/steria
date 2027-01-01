package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

// Both owner and guest routes share the original local query validation and
// exact persisted catalog/viewport data. This object has no request auth,
// provider-start, trace or mutation path.
type cityLocalReads struct {
	m           *citymap.Map
	illustrator Illustrator
	purposes    Purposes
}
type cityFeedResult struct {
	FeaturedHouses *[]houses.House `json:"featured_houses,omitempty"`
	Houses         []houses.House  `json:"houses"`
	Total          int             `json:"total"`
	NextOffset     *int            `json:"next_offset,omitempty"`
}

func (reads cityLocalReads) feed(r *http.Request) (cityFeedResult, int, string) {
	q := r.URL.Query()
	city := q.Get("city")
	if city != "samui" && !citymap.MetroCity(city) {
		return cityFeedResult{}, 400, "unsupported city"
	}
	if !reads.m.CityAvailable(city) {
		return cityFeedResult{}, 404, "city unavailable"
	}
	offset, limit := 0, 20
	var err error
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil || offset < 0 {
			return cityFeedResult{}, 400, "invalid offset"
		}
	}
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			return cityFeedResult{}, 400, "invalid limit"
		}
	}
	result, total, next := reads.m.HouseFeed(city, offset, limit)
	for i, h := range result {
		result[i] = describe(reads.illustrator, reads.purposes, h)
	}
	var featured *[]houses.House
	if offset == 0 {
		rows := reads.m.FeaturedHouses(city)
		for i, h := range rows {
			rows[i] = describe(reads.illustrator, reads.purposes, h)
		}
		featured = &rows
	}
	return cityFeedResult{featured, result, total, next}, http.StatusOK, ""
}

func (reads cityLocalReads) viewport(r *http.Request) (citymap.FeatureCollection, int, string) {
	q := r.URL.Query()
	city := q.Get("city")
	if !citymap.ValidCity(city) {
		return citymap.FeatureCollection{}, 400, "unsupported city"
	}
	if !reads.m.CityAvailable(city) {
		return citymap.FeatureCollection{}, 404, "city unavailable"
	}
	pieces := strings.Split(q.Get("bbox"), ",")
	var b citymap.Bounds
	if len(pieces) != 4 {
		return citymap.FeatureCollection{}, 400, "bbox must be west,south,east,north"
	}
	for i, p := range pieces {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return citymap.FeatureCollection{}, 400, "invalid bbox"
		}
		b[i] = v
	}
	zoom, err := strconv.Atoi(q.Get("zoom"))
	if err != nil || zoom < 1 || zoom > 22 || !b.Valid() {
		return citymap.FeatureCollection{}, 400, "invalid bbox or zoom"
	}
	return reads.m.Features(city, b, zoom), http.StatusOK, ""
}

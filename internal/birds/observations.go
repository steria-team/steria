package birds

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"math/bits"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type rawObservation struct {
	SpeciesCode, LocID, LocName, ObsDt string
	HowMany                            int
	Lat, Lng                           float64
	ObsValid, LocationPrivate          bool
}
type rawHotspot struct {
	LocID, LocName, Subnational1Code, LatestObsDt string
	Lat, Lng                                      float64
	NumSpeciesAllTime                             int
}
type nearby struct {
	lat, lng float64
	radius   int
}

func parseScope(q url.Values) (string, *nearby, error) {
	region := q.Get("region")
	if !q.Has("lat") && !q.Has("lng") && !q.Has("radius") {
		if region == "" {
			region = home
		}
		if region != "TH" && provinces[region] == "" {
			return "", nil, errInvalid
		}
		return region, nil, nil
	}
	lat, e1 := strconv.ParseFloat(q.Get("lat"), 64)
	lng, e2 := strconv.ParseFloat(q.Get("lng"), 64)
	km, e3 := strconv.Atoi(q.Get("radius"))
	if e1 != nil || e2 != nil || e3 != nil || q.Has("region") || !pointOK(lat, lng) || (km != 1 && km != 5 && km != 10 && km != 50) {
		return "", nil, errInvalid
	}
	return "TH", &nearby{lat, lng, km}, nil
}
func (s *Service) placeName(id, name string) string {
	if value := strings.TrimSpace(s.placeNames[id]); value != "" {
		return value
	}
	switch strings.TrimSpace(name) {
	case "Chaweng Lake", "Ko Samui--Chaweng Lake", "Koh Samui--Chaweng Lake":
		return "Озеро Чавенг"
	case "Ko Mat Lang", "Koh Mat Lang":
		return "Ко-Матланг"
	case "Chaweng Noi":
		return "Чавенг-Ной"
	}
	return name
}
func (s *Service) hotspots(ctx context.Context) (snapshot[[]Hotspot], error) {
	return cached(ctx, s, "hotspots", day, func() ([]Hotspot, error) {
		var rows []rawHotspot
		if err := s.api.get(ctx, "hotspots", "ref/hotspot/TH", url.Values{"fmt": {"json"}}, &rows); err != nil {
			return nil, err
		}
		list := []Hotspot{}
		for _, h := range rows {
			if !placeID.MatchString(h.LocID) || provinces[h.Subnational1Code] == "" || !pointOK(h.Lat, h.Lng) || h.LocName == "" {
				continue
			}
			list = append(list, Hotspot{ID: h.LocID, Name: s.placeName(h.LocID, h.LocName), Region: h.Subnational1Code, Lat: h.Lat, Lng: h.Lng, SpeciesCount: h.NumSpeciesAllTime, LastSeen: thaiDate(h.LatestObsDt)})
		}
		if len(rows) > 0 && len(list) == 0 {
			return nil, errSource
		}
		return list, nil
	})
}
func (s *Service) hotspotInfo(ctx context.Context, h Hotspot) (snapshot[Hotspot], error) {
	return cached(ctx, s, "info_"+h.ID, day, func() (Hotspot, error) {
		var row struct {
			LocID, CountryCode, Name string
			Latitude, Longitude      float64
			IsHotspot                bool
		}
		if err := s.api.get(ctx, "info", "ref/hotspot/info/"+h.ID, nil, &row); err != nil {
			return h, err
		}
		if !row.IsHotspot || row.LocID != h.ID || row.CountryCode != "TH" || !pointOK(row.Latitude, row.Longitude) {
			return h, errMissing
		}
		h.Lat = row.Latitude
		h.Lng = row.Longitude
		if row.Name != "" {
			h.Name = s.placeName(h.ID, row.Name)
		}
		return h, nil
	})
}
func (s *Service) observations(ctx context.Context, region, code string, geo *nearby, notable bool) (snapshot[[]Observation], error) {
	scope := region
	q := url.Values{"back": {"30"}, "sppLocale": {"ru"}}
	if geo != nil {
		// Use a stable ~5 km grid, expand the query to the farthest corner,
		// then always filter again against the exact user position.
		lat, lng := math.Round(geo.lat*20)/20, math.Round(geo.lng*20)/20
		dist := geo.radius + 4
		if dist > 50 {
			dist = 50
		}
		q.Set("lat", fmt.Sprintf("%.2f", lat))
		q.Set("lng", fmt.Sprintf("%.2f", lng))
		q.Set("dist", strconv.Itoa(dist))
		scope = "geo"
	}
	path := "data/obs/" + scope + "/recent"
	if notable {
		q.Set("detail", "full")
		path += "/notable"
	} else {
		q.Set("cat", "species")
	}
	if code != "" {
		path += "/" + code
		q.Del("cat")
	}
	key := "obs_" + strings.ReplaceAll(path, "/", "_")
	if geo != nil {
		key += "_" + q.Get("lat") + "_" + q.Get("lng") + "_" + q.Get("dist")
	}
	data, err := cached(ctx, s, key, observationTTL, func() ([]Observation, error) {
		var rows []rawObservation
		if geo != nil && geo.radius == 50 {
			// eBird accepts two decimal places and caps dist at 50 km. Cover
			// the whole grid cell by four overlapping circles, then clip exactly.
			centers := [][2]float64{{.06, 0}, {-.06, 0}, {0, .06}, {0, -.06}}
			lat, lng := math.Round(geo.lat*20)/20, math.Round(geo.lng*20)/20
			seen := map[rawObservation]bool{}
			for _, c := range centers {
				q.Set("lat", fmt.Sprintf("%.2f", lat+c[0]))
				q.Set("lng", fmt.Sprintf("%.2f", lng+c[1]))
				var part []rawObservation
				if err := s.api.get(ctx, "observations", path, q, &part); err != nil {
					return nil, err
				}
				for _, o := range part {
					if !seen[o] {
						rows = append(rows, o)
						seen[o] = true
					}
				}
			}
		} else if err := s.api.get(ctx, "observations", path, q, &rows); err != nil {
			return nil, err
		}
		list := []Observation{}
		for _, v := range rows {
			date := thaiDate(v.ObsDt)
			if date == "" || !speciesID.MatchString(v.SpeciesCode) || v.LocationPrivate || !pointOK(v.Lat, v.Lng) || !placeID.MatchString(v.LocID) {
				continue
			}
			if code != "" && v.SpeciesCode != code || placeID.MatchString(region) && v.LocID != region {
				continue
			}
			list = append(list, Observation{Code: v.SpeciesCode, LocationID: v.LocID, Location: s.placeName(v.LocID, v.LocName), ObservedAt: date, Lat: v.Lat, Lng: v.Lng, Count: v.HowMany, Valid: v.ObsValid, Notable: notable})
		}
		slices.SortStableFunc(list, func(a, b Observation) int { return cmp.Compare(b.ObservedAt, a.ObservedAt) })
		if geo == nil {
			s.remember(region, list)
		}
		return list, nil
	})
	if geo != nil && err == nil {
		selected := []Observation{}
		for _, row := range data.Data {
			if distance(geo.lat, geo.lng, row.Lat, row.Lng) <= float64(geo.radius) {
				selected = append(selected, row)
			}
		}
		data.Data = selected
	}
	return data, err
}

// Rolling occupancy masks, never observation histories. A day counts once
// even when the same sighting occurs in several cache scopes.
type tally struct {
	Day    int64
	Counts map[string]map[string]uint32
}

func dayIndex(t time.Time) int64 { return (t.Unix() + 7*3600) / 86400 }
func (s *Service) counts() tally {
	t, _ := read[tally](s.dir, "frequency")
	today := dayIndex(time.Now())
	if t.Counts == nil || t.Day > today || today-t.Day >= 30 {
		return tally{today, map[string]map[string]uint32{}}
	}
	if t.Day != today {
		for key, codes := range t.Counts {
			for code, n := range codes {
				n = (n << uint(today-t.Day)) & ((1 << 30) - 1)
				if n == 0 {
					delete(codes, code)
				} else {
					codes[code] = n
				}
			}
			if len(codes) == 0 {
				delete(t.Counts, key)
			}
		}
	}
	t.Day = today
	return t
}
func (s *Service) remember(region string, obs []Observation) {
	if len(obs) == 0 {
		return
	}
	s.tallyMu.Lock()
	defer s.tallyMu.Unlock()
	t := s.counts()
	for _, o := range obs {
		date, err := time.ParseInLocation(time.DateOnly, o.ObservedAt[:10], thai)
		age := t.Day - dayIndex(date)
		if err != nil || age < 0 || age >= 30 {
			continue
		}
		for _, key := range []string{region, o.LocationID, "TH"} {
			if t.Counts[key] == nil {
				t.Counts[key] = map[string]uint32{}
			}
			t.Counts[key][o.Code] |= 1 << uint(age)
		}
	}
	_ = save(s.dir, "frequency", t)
}
func (t tally) top(id string) string {
	best, maxDays := "", 0
	for code, v := range t.Counts[id] {
		days := bits.OnesCount32(v)
		if days > maxDays || days == maxDays && code < best {
			best = code
			maxDays = days
		}
	}
	return best
}
func (t tally) scope(list []Hotspot, region string, geo *nearby) []Hotspot {
	out := []Hotspot{}
	for _, h := range list {
		if region != "TH" && h.Region != region {
			continue
		}
		if geo != nil {
			h.DistanceKM = distance(h.Lat, h.Lng, geo.lat, geo.lng)
			if h.DistanceKM > float64(geo.radius) {
				continue
			}
		}
		h.TopSpecies = t.top(h.ID)
		out = append(out, h)
	}
	slices.SortStableFunc(out, func(a, b Hotspot) int { return cmp.Compare(a.DistanceKM, b.DistanceKM) })
	return out
}

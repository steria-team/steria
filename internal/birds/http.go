package birds

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/bits"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type result map[string]any

// Handle must be mounted behind the dedicated owner gate, even when the
// original building API's emergency compatibility mode is enabled.
func (s *Service) Handle(r *http.Request) (int, any) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	path := strings.TrimPrefix(r.URL.Path, "/v1/birds/")
	if r.URL.Path != r.URL.EscapedPath() || path == r.URL.Path {
		return 404, nil
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && (path != "settings" || r.Method != http.MethodPost) {
		return 405, nil
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return 400, nil
	}
	for _, values := range q {
		if len(values) != 1 {
			return 400, nil
		}
	}
	var payload any
	switch path {
	case "settings":
		if r.Method == http.MethodPost {
			var body struct {
				Enabled *bool `json:"enabled"`
			}
			data, e := io.ReadAll(io.LimitReader(r.Body, 1025))
			if e != nil || len(data) > 1024 {
				return 400, nil
			}
			decoder := json.NewDecoder(strings.NewReader(string(data)))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&body) != nil || body.Enabled == nil || decoder.Decode(&struct{}{}) != io.EOF {
				return 400, nil
			}
			err = s.set(*body.Enabled)
		}
		payload = s.Settings()
	case "stats":
		days := 1
		if q.Get("days") == "7" {
			days = 7
		} else if q.Has("days") && q.Get("days") != "1" {
			return 400, nil
		}
		payload = result{"stats": s.stats.totals(days)}
	default:
		if !s.Settings().Enabled {
			return 404, nil
		}
		payload, err = s.query(ctx, path, q)
	}
	switch {
	case errors.Is(err, errMissing):
		return 404, nil
	case errors.Is(err, errInvalid):
		return 400, nil
	case err != nil:
		return 503, nil
	default:
		return 200, payload
	}
}
func (s *Service) query(ctx context.Context, path string, q url.Values) (result, error) {
	region, geo, err := parseScope(q)
	if err != nil {
		return nil, err
	}
	name, id, detail := strings.Cut(path, "/")
	if detail && id == "" || geo != nil && (detail || name != "hotspots" && name != "observations") {
		return nil, errInvalid
	}
	switch name {
	case "regions":
		if detail {
			return nil, errMissing
		}
		return result{"regions": regionList()}, nil
	case "species":
		if detail && !speciesID.MatchString(id) {
			return nil, errInvalid
		}
		return s.species(ctx, region, id)
	case "observations":
		if detail || q.Has("notable") && q.Get("notable") != "true" && q.Get("notable") != "false" {
			return nil, errInvalid
		}
		obs, e := s.observations(ctx, region, "", geo, q.Get("notable") == "true")
		return result{"observations": obs.Data, "updated_at": obs.At, "stale": obs.Stale}, e
	case "hotspots":
		if detail && !placeID.MatchString(id) {
			return nil, errInvalid
		}
		spots, err := s.hotspots(ctx)
		if err != nil {
			return nil, err
		}
		if detail {
			return s.place(ctx, spots, id)
		}
		return result{"hotspots": s.counts().scope(spots.Data, region, geo), "updated_at": spots.At, "stale": spots.Stale}, nil
	}
	return nil, errMissing
}
func (s *Service) species(ctx context.Context, region, id string) (result, error) {
	list, err := s.list(ctx, region)
	if err != nil {
		return nil, err
	}
	if id != "" && !slices.Contains(list.Data, id) {
		return nil, errMissing
	}
	if len(list.Data) == 0 {
		return result{"species": []Species{}, "updated_at": list.At, "stale": list.Stale}, nil
	}
	taxa, err := s.taxonomy(ctx)
	if err != nil {
		return nil, err
	}
	if id != "" && taxa.Data.Species[id].Code == "" {
		return nil, errMissing
	}
	obs, obsErr := s.observations(ctx, region, id, nil, false)
	stale := list.Stale || taxa.Stale || obs.Stale || obsErr != nil
	at := obs.At
	if at.IsZero() || list.Stale {
		at = list.At
	}
	if taxa.Stale && taxa.At.Before(at) {
		at = taxa.At
	}
	codes := list.Data
	if id != "" {
		codes = []string{id}
	}
	rows := s.cards(taxa.Data, codes, region, obs.Data, id != "")
	resp := result{"species": rows, "updated_at": at, "stale": stale}
	if id != "" {
		resp["species"] = rows[0]
		resp["observations"] = nonNil(obs.Data)
		places := []Hotspot{}
		spots, e := s.hotspots(ctx)
		if e != nil || spots.Stale {
			resp["stale"] = true
		}
		available := map[string]Hotspot{}
		for _, h := range spots.Data {
			available[h.ID] = h
		}
		for _, o := range obs.Data {
			if h, ok := available[o.LocationID]; ok {
				places = append(places, h)
				delete(available, h.ID)
			}
		}
		resp["hotspots"] = places
	}
	return resp, nil
}
func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}
func (s *Service) cards(taxa taxonomy, codes []string, region string, obs []Observation, detail bool) []Species {
	out := []Species{}
	latest := map[string]Observation{}
	for _, row := range obs {
		if row.ObservedAt > latest[row.Code].ObservedAt {
			latest[row.Code] = row
		}
	}
	tally := s.counts()
	seen := map[string]bool{}
	for _, code := range codes {
		t, ok := taxa.Species[code]
		if !ok || seen[code] {
			continue
		}
		seen[code] = true
		s.mu.RLock()
		a := s.assets[code]
		s.mu.RUnlock()
		if a.Scientific != t.Scientific {
			a = asset{}
		}
		row := s.project(t, a.Data, detail)
		row.Frequency = bits.OnesCount32(tally.Counts[region][code])
		row.LastSeen = latest[code].ObservedAt
		row.Location = latest[code].Location
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(a, b Species) int { return cmp.Compare(b.LastSeen, a.LastSeen) })
	return out
}
func (s *Service) place(ctx context.Context, spots snapshot[[]Hotspot], id string) (result, error) {
	var h Hotspot
	for _, v := range spots.Data {
		if v.ID == id {
			h = v
			break
		}
	}
	if h.ID == "" {
		return nil, errMissing
	}
	info, infoErr := s.hotspotInfo(ctx, h)
	if errors.Is(infoErr, errMissing) {
		return nil, errMissing
	}
	if infoErr == nil {
		h.Lat, h.Lng, h.Name = info.Data.Lat, info.Data.Lng, info.Data.Name
	}
	obs, e := s.observations(ctx, id, "", nil, false)
	at := obs.At
	if at.IsZero() {
		at = spots.At
	}
	current := []Observation{}
	codes := []string{}
	start := time.Now().In(thai).AddDate(0, 0, -13).Format(time.DateOnly)
	for _, o := range obs.Data {
		if o.ObservedAt >= start {
			current = append(current, o)
			codes = append(codes, o.Code)
		}
	}
	taxa, taxErr := s.taxonomy(ctx)
	// A place can be viewed while taxonomy is warming up. Never manufacture a
	// species for an unknown code, or borrow a sighting from the next place.
	stale := spots.Stale || info.Stale || obs.Stale || taxa.Stale || infoErr != nil || taxErr != nil || e != nil
	h.TopSpecies = s.counts().top(id)
	return result{"hotspot": h, "observations": current, "species": s.cards(taxa.Data, codes, id, current, false), "updated_at": at, "stale": stale}, nil
}

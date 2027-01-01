package citymap

import (
	"errors"
	"math"
	"sort"

	"github.com/steria-team/steria/internal/houses"
)

var ErrNearbyOrigin = errors.New("building or coordinates outside available city")
var ErrNearbyBusy = errors.New("city map busy; retry later")

const nearbyScanLimit = 5000
const nearbyResultLimit = 5

type nearbyCandidate struct {
	id      string
	ordinal int
	dist    float64
}

type NearbyResult struct {
	House     houses.House      `json:"house"`
	Nearby    []houses.Neighbor `json:"nearby"`
	Truncated bool              `json:"truncated,omitempty"`
}

// Nearby is a read-only query against the selected city's saved map index.
// It never resolves coordinates to a guessed building, fetches a remote map,
// or starts research. A supplied feature ID is the canonical centre.
func (m *Map) Nearby(city, id string, point *houses.Point) (NearbyResult, error) {
	out := NearbyResult{Nearby: []houses.Neighbor{}}
	if m == nil || city == "" || city == "spb" || !m.CityAvailable(city) {
		return out, ErrNearbyOrigin
	}
	disk := m.metro[city]
	if disk != nil && disk.slots != nil {
		if !disk.takeSlot() {
			return out, ErrNearbyBusy
		}
		// disk may become the extension below; it shares these slots.
		slots := disk.slots
		defer func() { <-slots }()
	}
	if id != "" {
		d, ok := m.Detail(city, id)
		if !ok {
			return out, ErrNearbyOrigin
		}
		h, ok := d.House.(houses.House)
		if !ok {
			return out, ErrNearbyOrigin
		}
		out.House = h
		point = &houses.Point{Lat: d.Lat, Lon: d.Lon}
	} else {
		if point == nil {
			return out, ErrNearbyOrigin
		}
		out.House = houses.House{CityID: city, Lat: &point.Lat, Lon: &point.Lon}
	}
	// Nearby is local to the selected extension; base Moscow remains unchanged.
	if disk != nil && disk.mytishchi != nil && disk.mytishchiBounds.contains(point.Lon, point.Lat) {
		if id == "" || disk.mytishchi.hasIDLocal(id) {
			disk = disk.mytishchi
		}
	}
	idx := m.indexes[city]
	valid := false
	for _, c := range m.cities {
		if c.ID == city {
			valid = (disk != nil || idx != nil && len(idx.features) > 0) && c.Bounds.contains(point.Lon, point.Lat)
			break
		}
	}
	if !valid {
		return out, ErrNearbyOrigin
	}
	// Expand only when a smaller circle does not provide five neighbours.
	// Keep the outer radius bounded (3 km), and never read more than 5000
	// postings per circle. If incomplete, expose that instead of asserting
	// that the returned features are the exact nearest ones.
	var candidates []nearbyCandidate
	for _, radius := range []float64{300, 1500, 3000} {
		var truncated bool
		candidates, truncated = nearbyCandidates(disk, idx, *point, id, radius)
		out.Truncated = out.Truncated || truncated
		if len(candidates) >= nearbyResultLimit || truncated {
			break
		}
	}
	for _, candidate := range candidates {
		if len(out.Nearby) >= nearbyResultLimit {
			break
		}
		var detail Detail
		var ok bool
		if disk != nil {
			var f *Feature
			f, ok = disk.feature(candidate.ordinal)
			if ok {
				detail = m.canonicalDetail(m.attachPurpose(m.attachPhoto(m.attachMoscowResearch(metroDetail(city, f, disk.manifest.Snapshot)))))
			}
		} else {
			detail, ok = m.Detail(city, candidate.id)
		}
		if h, valid := detail.House.(houses.House); ok && valid {
			out.Nearby = append(out.Nearby, houses.Neighbor{House: h, Distance: int(math.Round(candidate.dist))})
		} else {
			out.Truncated = true
		}
	}
	return out, nil
}

func nearbyCandidates(d *diskCity, idx *cityIndex, p houses.Point, excluded string, radius float64) ([]nearbyCandidate, bool) {
	const degree = 111195.0
	cos := math.Cos(p.Lat * math.Pi / 180)
	dx, dy := radius/(degree*cos), radius/degree
	b := Bounds{p.Lon - dx, p.Lat - dy, p.Lon + dx, p.Lat + dy}
	var out []nearbyCandidate
	seen := make(map[string]bool)
	scanned := 0
	truncated := false
	add := func(id string, ordinal int, lon, lat float64) {
		if id == excluded || seen[id] {
			return
		}
		seen[id] = true
		distance := degree * math.Hypot((lon-p.Lon)*cos, lat-p.Lat)
		if distance <= radius && !(excluded == "" && distance < .001) {
			out = append(out, nearbyCandidate{id: id, ordinal: ordinal, dist: distance})
		}
	}
	if d != nil {
		x, y, X, Y := metroCells(b)
		visit := func(c cell) {
			ids, partial := d.ordinals(c, nearbyScanLimit-scanned)
			truncated = truncated || partial
			for _, ordinal := range ids {
				scanned++
				a, ok := d.entry(int(ordinal))
				if !ok {
					truncated = true
					continue
				}
				add(a.id, int(ordinal), (a.box[0]+a.box[2])/2, (a.box[1]+a.box[3])/2)
			}
		}
		for i := x; i <= X && scanned < nearbyScanLimit; i++ {
			for j := y; j <= Y && scanned < nearbyScanLimit; j++ {
				visit(cell{i, j})
			}
		}
		visit(largeTile)
	} else if idx != nil {
		x, y, X, Y := cells(b)
		visit := func(features []*Feature) {
			for _, f := range features {
				if scanned >= nearbyScanLimit {
					truncated = true
					break
				}
				scanned++
				add(f.ID, -1, f.center[0], f.center[1])
			}
		}
		for i := x; i <= X && scanned < nearbyScanLimit; i++ {
			for j := y; j <= Y && scanned < nearbyScanLimit; j++ {
				visit(idx.grid[cell{i, j}])
			}
		}
		visit(idx.large)
	}
	truncated = truncated || scanned >= nearbyScanLimit
	sort.Slice(out, func(i, j int) bool {
		if out[i].dist != out[j].dist {
			return out[i].dist < out[j].dist
		}
		return out[i].id < out[j].id
	})
	return out, truncated
}

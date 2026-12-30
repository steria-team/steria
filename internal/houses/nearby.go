package houses

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

type Neighbor struct {
	House
	Distance int `json:"distance_m"`
}

type Point struct {
	Lat, Lon float64
}

// How far to look, in metres. Most houses have enough neighbours in the first circle.
var radii = []float64{300, 1500, 8000, 50000}

const metresPerDegree = 111195

func latitudeBand(latitude float64) int {
	return int(math.Floor(latitude * 100))
}

// Service buildings that nobody opens a card for, unless they have a known architect.
var service = []string{"трансформат", "подстанц", "котельн", "гараж", "туалет"}

// Nearby returns the house at the address and up to limit houses around it, nearest first.
// Several houses can share an address: near, if set, picks the one closest to it.
func (index *Index) Nearby(text string, near *Point, limit int) (House, []Neighbor, bool) {
	center := index.findEntry(text)
	if center == nil {
		return House{}, nil, false
	}
	if near != nil {
		center = index.closestNamesake(center, *near)
	}
	neighbors := []Neighbor{}
	origin, ok := center.point()
	if !ok || limit <= 0 {
		return center.house, neighbors, true
	}
	for _, radius := range radii {
		neighbors = index.around(center, origin, radius)
		if len(neighbors) >= limit {
			neighbors = neighbors[:limit]
			break
		}
	}
	return center.house, neighbors, true
}

func (index *Index) closestNamesake(item *entry, near Point) *entry {
	best, distance := item, math.Inf(1)
	for _, candidate := range index.byWord[item.street[0]] {
		if point, ok := candidate.point(); ok && candidate.sameHouse(item) {
			if metres := near.distance(point); metres < distance {
				best, distance = candidate, metres
			}
		}
	}
	return best
}

// around lists the houses within the radius, one entry for all letters of a house.
func (index *Index) around(center *entry, origin Point, radius float64) []Neighbor {
	found := map[string]int{}
	span := radius / metresPerDegree
	last := latitudeBand(origin.Lat + span)
	for band := latitudeBand(origin.Lat - span); band <= last; band++ {
		for _, position := range index.latitudeBands[band] {
			item := index.entries[position]
			point, _ := item.point()
			if origin.distance(point) > radius || item.sameHouse(center) || item.service() {
				continue
			}
			key := item.key()
			previous, exists := found[key]
			if !exists || item.preferredTo(index.entries[previous]) ||
				(position < previous && !index.entries[previous].preferredTo(item)) {
				found[key] = position
			}
		}
	}
	neighbors := make([]Neighbor, 0, len(found))
	for _, position := range found {
		item := index.entries[position]
		point, _ := item.point()
		neighbors = append(neighbors, Neighbor{item.house, int(math.Round(origin.distance(point)))})
	}
	slices.SortFunc(neighbors, func(a, b Neighbor) int {
		return cmp.Or(cmp.Compare(a.Distance, b.Distance), cmp.Compare(a.Address, b.Address))
	})
	return neighbors
}

func (item *entry) point() (Point, bool) {
	if item.house.Lat == nil || item.house.Lon == nil {
		return Point{}, false
	}
	return Point{*item.house.Lat, *item.house.Lon}, true
}

// distance is in metres. The Earth is flat enough within one city.
func (from Point) distance(to Point) float64 {
	return metresPerDegree * math.Hypot(to.Lat-from.Lat, (to.Lon-from.Lon)*math.Cos(from.Lat*math.Pi/180))
}

func (item *entry) sameHouse(other *entry) bool {
	return item.number == other.number && item.building == other.building &&
		item.kind == other.kind && slices.Equal(item.street, other.street)
}

// key is equal for the entries that sameHouse matches.
func (item *entry) key() string {
	return strings.Join(append([]string{item.kind, item.number, item.building}, item.street...), "|")
}

func (item *entry) service() bool {
	if item.house.Architect != nil {
		return false
	}
	name := strings.ToLower(item.house.Name)
	return slices.ContainsFunc(service, func(word string) bool {
		return strings.Contains(name, word)
	})
}

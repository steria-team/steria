package citymap

import (
	"encoding/json"
	"math"
)

// Bind a source point to the selected exact frozen physical polygon, not
// nearest building or map label. Reject boundaries and holes; this callback
// is ephemeral and never serialized or used to alter legacy photo identity.
func unifiedPhysicalPointMatcher(f *Feature) func(lon, lat float64) bool {
	if f == nil || (f.Geometry.Type != "Polygon" && f.Geometry.Type != "MultiPolygon") {
		return nil
	}
	rings := f.rings
	if len(rings) == 0 {
		if f.Geometry.Type == "Polygon" {
			var p [][][]float64
			if json.Unmarshal(f.Geometry.Coordinates, &p) != nil {
				return nil
			}
			rings = [][][][]float64{p}
		} else if json.Unmarshal(f.Geometry.Coordinates, &rings) != nil {
			return nil
		}
	}
	if len(rings) == 0 {
		return nil
	}
	// Validate shape before using the established point-in-feature reader.
	for _, p := range rings {
		if len(p) == 0 {
			return nil
		}
		for _, r := range p {
			if len(r) < 4 {
				return nil
			}
			for _, pt := range r {
				if len(pt) != 2 {
					return nil
				}
			}
		}
	}
	return func(lon, lat float64) bool {
		if math.IsNaN(lon) || math.IsNaN(lat) || math.IsInf(lon, 0) || math.IsInf(lat, 0) || !f.includes(lon, lat) {
			return false
		}
		const epsilon = 1e-9 // reject source points indistinguishable from wall/edge
		for _, p := range rings {
			for _, r := range p {
				for i := 1; i < len(r); i++ {
					a, b := r[i-1], r[i]
					dx, dy := b[0]-a[0], b[1]-a[1]
					length := math.Hypot(dx, dy)
					if length == 0 {
						if math.Hypot(lon-a[0], lat-a[1]) <= epsilon {
							return false
						}
						continue
					}
					cross := math.Abs((lon-a[0])*dy-(lat-a[1])*dx) / length
					dot := (lon-a[0])*dx + (lat-a[1])*dy
					if cross <= epsilon && dot >= -epsilon*length && dot <= length*length+epsilon*length {
						return false
					}
				}
			}
		}
		return true
	}
}

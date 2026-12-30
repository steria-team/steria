package pictures

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/steria-team/steria/internal/citymap"
)

// moscowSubjectReviewInput is a future manually/offline verified crosswalk,
// not raw model/OSM nearby hints. It can prioritize human review only, never
// convert image metadata/camera proximity into a LicensedPhoto. The present
// serving pack does not preserve per-footprint QID/subject-point proof.
type moscowSubjectReviewInput struct {
	FeatureID, SourceURL, Snapshot, QID, Category string
	Scope                                         string
	ExactAnchorReviewed, UniqueFootprint          bool
	Geometry                                      citymap.Geometry
	SubjectLat, SubjectLon, PrecisionMeters       float64
	SubjectPointSource                            string // independently verified object point, not camera
	Depicts                                       []string
	Page                                          commonsPage
}

// A subject point is distinct from Commons geo/camera coordinates. Its
// uncertainty radius must lie strictly inside one polygon, outside holes.
// No widening of the generic 40m camera threshold.
func subjectPointInside(geometry citymap.Geometry, lat, lon, precision float64) bool {
	if math.IsNaN(lat) || math.IsNaN(lon) || math.IsNaN(precision) || math.IsInf(precision, 0) ||
		lat < 55 || lat > 57 || lon < 36 || lon > 39 || precision <= 0 || precision > 20 {
		return false
	}
	var polygons [][][][]float64
	switch geometry.Type {
	case "Polygon":
		var p [][][]float64
		if json.Unmarshal(geometry.Coordinates, &p) != nil {
			return false
		}
		polygons = [][][][]float64{p}
	case "MultiPolygon":
		if json.Unmarshal(geometry.Coordinates, &polygons) != nil {
			return false
		}
	default:
		return false
	}
	// Conservative local tangent-plane metric around Moscow, reduced by 1%
	// to avoid the uncertainty circle barely crossing a polygon edge.
	latScale := 110574.0 * 0.99
	lonScale := 111320.0 * math.Cos(lat*math.Pi/180) * 0.99
	insideCount := 0
	clearanceOK := false
	points := 0
	for _, poly := range polygons {
		if len(poly) == 0 {
			return false
		}
		inside := false
		clearance := math.Inf(1)
		for ri, ring := range poly {
			if len(ring) < 4 || len(ring[0]) < 2 || len(ring[len(ring)-1]) < 2 ||
				ring[0][0] != ring[len(ring)-1][0] || ring[0][1] != ring[len(ring)-1][1] {
				return false
			}
			points += len(ring)
			if points > 20000 {
				return false
			}
			in := false
			for j := 0; j < len(ring); j++ {
				a, b := ring[j], ring[(j+1)%len(ring)]
				if len(a) < 2 || len(b) < 2 || math.IsNaN(a[0]) || math.IsNaN(a[1]) || math.Abs(a[0]-lon) > 1 || math.Abs(a[1]-lat) > 1 {
					return false
				}
				x1, y1 := (a[0]-lon)*lonScale, (a[1]-lat)*latScale
				x2, y2 := (b[0]-lon)*lonScale, (b[1]-lat)*latScale
				if (y1 > 0) != (y2 > 0) && x1+(x2-x1)*(-y1)/(y2-y1) > 0 {
					in = !in
				}
				dx, dy := x2-x1, y2-y1
				t := 0.0
				if d := dx*dx + dy*dy; d > 0 {
					t = math.Max(0, math.Min(1, -(x1*dx+y1*dy)/d))
				}
				clearance = math.Min(clearance, math.Hypot(x1+t*dx, y1+t*dy))
			}
			if ri == 0 {
				inside = in
			} else if in {
				inside = false
			}
		}
		if inside {
			insideCount++
			clearanceOK = clearance > precision
		}
	}
	return insideCount == 1 && clearanceOK
}

// Only a candidate worthy of visual review: even exact P180 and subject
// coordinate metadata do not prove the selected building dominates a photo.
func moscowSubjectReviewCandidate(in moscowSubjectReviewInput, req citymap.ResearchRequest) bool {
	if req.City != "msk" || req.Scope != "building" || in.Scope != "building" ||
		!in.ExactAnchorReviewed || !in.UniqueFootprint || in.FeatureID != req.ID ||
		in.SourceURL != req.PhotoSourceURL || in.Snapshot != req.PhotoSnapshot ||
		in.SourceURL == "" || in.Snapshot == "" || !commonsQID.MatchString(in.QID) ||
		in.SubjectPointSource != "verified_object_location" || len(in.Depicts) != 1 || in.Depicts[0] != in.QID ||
		in.Category == "" || !subjectPointInside(in.Geometry, in.SubjectLat, in.SubjectLon, in.PrecisionMeters) ||
		len(in.Page.ImageInfo) != 1 {
		return false
	}
	p := in.Page
	i := p.ImageInfo[0]
	m := i.ExtMetadata
	category := false
	for _, c := range p.Categories {
		if c.Title == in.Category {
			category = true
			break
		}
	}
	if !category || !strings.HasPrefix(p.Title, "File:") || i.MediaType != "BITMAP" || i.MIME != "image/jpeg" && i.MIME != "image/png" ||
		i.Width < 300 || i.Height < 300 || !permittedCommonsLicense(photoText(m["LicenseShortName"].Value), photoText(m["LicenseUrl"].Value)) ||
		photoText(m["Artist"].Value) == "" || photoText(m["Restrictions"].Value) != "" {
		return false
	}
	src := normalizeCommonsThumb(i.ThumbURL)
	if src == "" || !sameCommonsFile(p.Title, src, i.DescriptionURL) {
		return false
	}
	// An exact name or a full canonical address must still be in metadata.
	if a, ok := parseMoscowAddress(req.Address); ok && req.Name == "" {
		return mskAddressExteriorIdentity(a, p)
	}
	return managedPhotoIdentity(req, p, managedCommonsNames(req, CommonsPhotoHints{})) &&
		moscowExteriorAndSingleSubject(normalizeEvidence(p.Title+" "+m["ImageDescription"].Value))
}

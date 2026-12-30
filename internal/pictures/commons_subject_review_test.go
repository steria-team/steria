package pictures

import (
	"encoding/json"
	"github.com/steria-team/steria/internal/citymap"
	"testing"
)

func TestMoscowSubjectPointAndReviewOnly(t *testing.T) {
	geom := citymap.Geometry{Type: "Polygon", Coordinates: json.RawMessage(`[[[37.61,55.75],[37.612,55.75],[37.612,55.752],[37.61,55.752],[37.61,55.75]],[[37.6108,55.7508],[37.6112,55.7508],[37.6112,55.7512],[37.6108,55.7512],[37.6108,55.7508]]]`)}
	if !subjectPointInside(geom, 55.7504, 37.6104, 5) {
		t.Fatal("point inside rejected")
	}
	for _, p := range [][]float64{{55.751, 37.611, 2}, {55.750001, 37.6104, 5}, {55.7521, 37.611, 5}, {55.7504, 37.6104, 100}} {
		if subjectPointInside(geom, p[0], p[1], p[2]) {
			t.Fatal("hole/edge/outside/imprecise accepted", p)
		}
	}
	req := citymap.ResearchRequest{City: "msk", Scope: "building", ID: "msk-osm-way-1", Name: "Example Museum", Address: "", PhotoSourceURL: "https://www.openstreetmap.org/way/1", PhotoSnapshot: "2026-12-29T00:11:00Z"}
	p := managedCandidate("Example Museum facade", "Example Museum exterior")
	p.Categories = []commonsCategory{{Title: "Category:Example Museum"}}
	// Camera is not object point and intentionally far away.
	p.Coordinates = []commonsCoord{{55.75, 37.65}}
	in := moscowSubjectReviewInput{FeatureID: req.ID, SourceURL: req.PhotoSourceURL, Snapshot: req.PhotoSnapshot, QID: "Q1234", Scope: "building", Category: "Category:Example Museum", ExactAnchorReviewed: true, UniqueFootprint: true, Geometry: geom, SubjectLat: 55.7504, SubjectLon: 37.6104, PrecisionMeters: 5, SubjectPointSource: "verified_object_location", Depicts: []string{"Q1234"}, Page: p}
	if !moscowSubjectReviewCandidate(in, req) {
		t.Fatal("review candidate rejected")
	}
	for _, mutate := range []func(*moscowSubjectReviewInput){
		func(i *moscowSubjectReviewInput) { i.Depicts = []string{"Q1234", "Q5678"} },
		func(i *moscowSubjectReviewInput) { i.Depicts = []string{"Q5678"} },
		func(i *moscowSubjectReviewInput) { i.SubjectPointSource = "camera" },
		func(i *moscowSubjectReviewInput) { i.UniqueFootprint = false },
		func(i *moscowSubjectReviewInput) { i.Scope = "site" },
		func(i *moscowSubjectReviewInput) { i.Category = "Category:Nearby Museum" },
		func(i *moscowSubjectReviewInput) { i.ExactAnchorReviewed = false },
		func(i *moscowSubjectReviewInput) { i.SubjectLat = 55.751; i.SubjectLon = 37.611 },
	} {
		copy := in
		mutate(&copy)
		if moscowSubjectReviewCandidate(copy, req) {
			t.Fatal("unsafe review candidate accepted", copy)
		}
	}
}

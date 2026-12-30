package citymap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

type hoithRow struct {
	FeatureID string  `json:"feature_id"`
	SourceFID int64   `json:"source_fid"`
	Match     string  `json:"match"`
	IoU       float64 `json:"iou"`
	Name      string  `json:"r_name"`
	Address   string  `json:"r_adress"`
	Architect string  `json:"r_architect"`
	Style     string  `json:"r_style"`
	Years     string  `json:"r_years_string"`
	Precision string  `json:"year_precision"`
}
type hoithSidecar struct {
	Version          int
	City             string
	Source           string
	SourceURL        string `json:"source_url"`
	DatasetSnapshot  string `json:"dataset_snapshot"`
	License          string
	Attribution      string
	FootprintsSHA256 string `json:"footprints_sha256"`
	Records          []hoithRow
}
type landmarkClaim struct {
	Value     json.RawMessage
	SourceURL string `json:"source_url"`
	Publisher string
}
type landmarkCard struct {
	ID                 string
	NameEN             string `json:"name_en"`
	NameTH             string `json:"name_th"`
	Scope              string
	RelatedFootprintID string `json:"related_footprint_id"`
	LinkSemantics      string `json:"link_semantics"`
	Claims             map[string]landmarkClaim
}
type landmarkSidecar struct {
	Version int
	City    string
	Cards   []landmarkCard
}
type metroEnrichment struct {
	snapshot                 string
	hoith                    *hoithSidecar
	historical               map[string]hoithRow
	landmarks                map[string]landmarkCard
	osm                      *osmSidecar
	poiAnchors               map[string]osmPOI
	seenHOITH, seenLandmarks int
}

func decodeBounded(path string, limit int64, dst any) error {
	f, e := openMetroSource(path)
	if e != nil {
		return e
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, limit+1))
	if e = dec.Decode(dst); e != nil {
		return e
	}
	var trailing any
	if e = dec.Decode(&trailing); e != io.EOF {
		return errors.New("invalid sidecar trailing data")
	}
	return nil
}
func loadMetroEnrichment(o PackBuildOptions, city City) (*metroEnrichment, error) {
	e := &metroEnrichment{snapshot: o.Snapshot, historical: map[string]hoithRow{}, landmarks: map[string]landmarkCard{}, poiAnchors: map[string]osmPOI{}}
	if o.HOITH != "" {
		if city.ID != "msk" {
			return nil, errors.New("HOITH sidecar only for Moscow")
		}
		var sc hoithSidecar
		if err := decodeBounded(o.HOITH, 128<<20, &sc); err != nil {
			return nil, err
		}
		if sc.Version != 1 || sc.City != city.ID || sc.Source != "how-old-is-this.house" || sc.SourceURL != "https://kontikimaps.ru/how-old/cities250/datasets/" || sc.License != "ODbL-1.0" || len(sc.FootprintsSHA256) != 64 || len(sc.Records) > diskMaxCount || sc.DatasetSnapshot == "" {
			return nil, errors.New("invalid HOITH provenance")
		}
		for _, r := range sc.Records {
			if !strings.HasPrefix(r.FeatureID, "msk-osm-") || r.SourceFID <= 0 || r.Match != "exact_address_geometry" && r.Match != "exact_name_geometry" || r.IoU < 0.65 || r.IoU > 1 || r.Match == "exact_name_geometry" && r.IoU < 0.85 || e.historical[r.FeatureID].FeatureID != "" {
				return nil, errors.New("invalid HOITH exact link")
			}
			e.historical[r.FeatureID] = r
		}
		sc.Records = nil
		e.hoith = &sc
	}
	if o.Landmarks != "" {
		if city.ID != "bangkok" {
			return nil, errors.New("landmarks city mismatch")
		}
		var sc landmarkSidecar
		if err := decodeBounded(o.Landmarks, 2<<20, &sc); err != nil {
			return nil, err
		}
		if sc.City != "bangkok" || sc.Version != 1 || len(sc.Cards) > 1000 {
			return nil, errors.New("invalid landmarks")
		}
		for _, r := range sc.Cards {
			if !strings.HasPrefix(r.RelatedFootprintID, "bangkok-osm-") || e.landmarks[r.RelatedFootprintID].ID != "" || r.ID == "" {
				return nil, errors.New("invalid landmark link")
			}
			if r.Scope == "building" && r.LinkSemantics != "mapped physical building" {
				return nil, errors.New("unproven landmark building link")
			}
			if r.Scope != "building" && r.Scope != "site" && r.Scope != "organization" {
				return nil, errors.New("invalid landmark scope")
			}
			e.landmarks[r.RelatedFootprintID] = r
		}
	}
	if o.OSM != "" {
		if city.ID != "bangkok" {
			return nil, errors.New("new OSM sidecar only Bangkok")
		}
		var sc osmSidecar
		if err := decodeBounded(o.OSM, 8<<20, &sc); err != nil {
			return nil, err
		}
		if sc.Version != 1 || sc.City != city.ID || sc.MaskID != "osm:bangkok:historic-river-core" || sc.License != "ODbL-1.0" || len(sc.POIs) > 10000 || len(sc.BuildingsSHA256) != 64 {
			return nil, errors.New("invalid Bangkok OSM sidecar")
		}
		e.osm = &sc
	}
	return e, nil
}
func validMetroPOI(p osmPOI, city City) bool {
	if !osmNodeID.MatchString(p.SourceID) || p.SourceVersion < 1 || !city.Bounds.contains(p.Lon, p.Lat) || !safeOSMText(p.Name, 160) || strings.TrimSpace(p.Name) == "" || !safeOSMText(p.Address, 400) || !safeOSMText(p.Locality, 400) || len(p.Aliases) > 2 || !publicOSMKinds[p.Kind] {
		return false
	}
	for _, a := range p.Aliases {
		if !safeOSMText(a, 160) || strings.TrimSpace(a) == "" {
			return false
		}
	}
	return true
}
func (e *metroEnrichment) preparePOIs(o PackBuildOptions, city City) error {
	if e.osm == nil {
		return nil
	}
	sc := e.osm
	points := map[cell][]int{}
	seen := map[string]bool{}
	for i, p := range sc.POIs {
		if !validMetroPOI(p, city) || seen[p.SourceID] {
			return errors.New("invalid public POI")
		}
		seen[p.SourceID] = true
		x, y, _, _ := cells(Bounds{p.Lon, p.Lat, p.Lon, p.Lat})
		points[cell{x, y}] = append(points[cell{x, y}], i)
	}
	hitCount := make([]int, len(sc.POIs))
	featureHits := map[string][]int{}
	blocked := map[string]bool{}
	for _, id := range sc.BlockedFootprints {
		blocked[id] = true
	}
	eligible := map[string]bool{}
	in, err := openMetroSource(o.Input)
	if err != nil {
		return err
	}
	defer in.Close()
	if err = walkMetroFeatures(in, func(f *Feature) error {
		if err := validateMetroFeature(city, f); err != nil {
			return err
		}
		x, y, X, Y := cells(f.box)
		var hits []int
		if (X-x+1)*(Y-y+1) > 500 {
			return errors.New("oversized POI containment feature")
		}
		for i := x; i <= X; i++ {
			for j := y; j <= Y; j++ {
				for _, n := range points[cell{i, j}] {
					p := sc.POIs[n]
					if f.includes(p.Lon, p.Lat) {
						hitCount[n]++
						hits = append(hits, n)
					}
				}
			}
		}
		if len(hits) > 0 {
			featureHits[f.ID] = hits
		}
		if len(hits) == 1 && !blocked[f.ID] {
			p := sc.POIs[hits[0]]
			typ := sc.BuildingTypes[f.ID]
			if typ == "" {
				typ = "yes"
			}
			eligible[f.ID] = !privateOSMBuilding(typ) && compatibleOSMBuilding(typ, p.Kind) && (f.Properties.Name == "" || osmNameMatches(f.Properties.Name, p)) && !osmAddressConflict(f.Properties.Address, p.Address)
		}
		return nil
	}); err != nil {
		return err
	}
	for id, hits := range featureHits {
		if eligible[id] && len(hits) == 1 && hitCount[hits[0]] == 1 {
			e.poiAnchors[id] = sc.POIs[hits[0]]
		}
	}
	return nil
}
func sourced(value string, src Source, snapshot, evidence string) Fact {
	verified := false
	return Fact{Value: strings.TrimSpace(value), Source: src, CheckedAt: snapshot, Confidence: "source_reported", Verified: &verified, Evidence: evidence}
}
func safeSourceField(v string) bool { return strings.TrimSpace(v) != "" && safeOSMText(v, 600) }
func publicSourceURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Port() == ""
}
func (e *metroEnrichment) apply(f *Feature) error {
	facts := map[string]Fact{}
	site := map[string]Fact{}
	if r, ok := e.historical[f.ID]; ok {
		e.seenHOITH++
		src := Source{URL: e.hoith.SourceURL, Title: e.hoith.Attribution, SourceID: strconv.FormatInt(r.SourceFID, 10), Match: r.Match, License: e.hoith.License, LicenseURL: "https://opendatacommons.org/licenses/odbl/1-0/", Snapshot: e.hoith.DatasetSnapshot}
		for field, v := range map[string]string{"name": r.Name, "address": r.Address, "architect": r.Architect, "style": r.Style, "years": r.Years} {
			if safeSourceField(v) {
				fact := sourced(v, src, e.snapshot, "source_dataset")
				if field == "years" {
					fact.Precision = r.Precision
				}
				facts[field] = fact
			}
		}
	}
	if r, ok := e.landmarks[f.ID]; ok {
		e.seenLandmarks++
		target := facts
		if r.Scope != "building" {
			target = site
		}
		// Every retained fact uses its own cited publisher and URL. Building
		// dates only from explicitly construction-named source claims.
		convert := func(key, field string) {
			claim, ok := r.Claims[key]
			if !ok || !publicSourceURL(claim.SourceURL) || !safeSourceField(claim.Publisher) {
				return
			}
			var v string
			if json.Unmarshal(claim.Value, &v) != nil {
				var n int
				if json.Unmarshal(claim.Value, &n) != nil || n < 1000 || n > 2026 {
					return
				}
				v = strconv.Itoa(n)
			}
			if safeSourceField(v) {
				target[field] = sourced(v, Source{URL: claim.SourceURL, Title: claim.Publisher, SourceID: r.ID, Match: r.LinkSemantics}, e.snapshot, "public_source")
			}
		}
		if r.Scope == "building" {
			convert("architect", "architect")
			convert("architectural_style", "style")
			convert("construction_completion", "years")
			convert("current_use", "purpose")
			convert("original_use", "original_purpose")
			// Preserve exact source construction start+completion if same publisher.
			if start, ok := r.Claims["construction_start"]; ok {
				if end, ok := r.Claims["construction_completion"]; ok && start.SourceURL == end.SourceURL && start.Publisher == end.Publisher {
					var a, b int
					if json.Unmarshal(start.Value, &a) == nil && json.Unmarshal(end.Value, &b) == nil && a >= 1000 && a <= b && b <= 2026 && target["years"].Value != "" {
						v := target["years"]
						v.Value = fmt.Sprintf("%d–%d", a, b)
						target["years"] = v
					}
				}
			}
		} else {
			convert("current_use", "purpose")
			f.Properties.SiteScope = r.Scope
		}
		// Curated public label is scoped to the linked entity. It is not used
		// as the canonical geometry name unless the building mapping is exact.
		var nameSource Source
		for _, field := range []string{"purpose", "original_purpose", "years", "architect", "style"} {
			if v, ok := target[field]; ok {
				nameSource = v.Source
				break
			}
		}
		if nameSource.URL != "" && safeSourceField(r.NameEN) {
			target["name"] = sourced(r.NameEN, nameSource, e.snapshot, "public_source")
			if r.Scope == "building" && safeSourceField(r.NameTH) {
				f.Properties.Aliases = append(f.Properties.Aliases, r.NameTH)
			}
		}
	}
	if e.osm != nil {
		if meta, ok := e.osm.BuildingMetadata[f.ID]; ok && publicOSMBuilding(e.osm.BuildingTypes[f.ID]) && validOSMBuildingMeta(f, meta) {
			f.Properties.Aliases = append(f.Properties.Aliases, meta.Aliases...)
		}
		if poi, ok := e.poiAnchors[f.ID]; ok && (len(site) == 0 || site["name"].Value != "" && osmNameMatches(site["name"].Value, poi)) {
			src := Source{URL: "https://www.openstreetmap.org/" + poi.SourceID, Title: "OpenStreetMap", SourceID: poi.SourceID, Match: "unique_public_poi_inside", License: "ODbL-1.0", LicenseURL: "https://opendatacommons.org/licenses/odbl/1-0/", Snapshot: e.osm.Snapshot}
			f.Properties.SiteIdentity = &OSMIdentity{Name: poi.Name, Aliases: append([]string(nil), poi.Aliases...), Address: poi.Address, Locality: poi.Locality, Scope: "site", Decision: "accepted", SourceURL: src.URL, SourceID: poi.SourceID, SourceVersion: poi.SourceVersion, BuildingType: e.osm.BuildingTypes[f.ID], Purpose: poi.Kind, Snapshot: e.osm.Snapshot, Provenance: "osm", Reason: "unique_public_poi_inside"}
			if len(site) == 0 {
				f.Properties.SiteScope = "site"
				site["name"] = sourced(poi.Name, src, e.osm.Snapshot, "source_dataset")
				site["purpose"] = sourced(poi.Kind, src, e.osm.Snapshot, "source_dataset")
			}
		}
	}
	if len(facts) > 0 {
		f.Properties.Reported = facts
	}
	if len(site) > 0 {
		f.Properties.SiteReported = site
	}
	return nil
}
func (e *metroEnrichment) verify(hash string, count int) error {
	if e.hoith != nil && (hash != e.hoith.FootprintsSHA256 || e.seenHOITH != len(e.historical)) {
		return errors.New("HOITH sidecar mismatch")
	}
	if e.osm != nil && (hash != e.osm.BuildingsSHA256 || count != e.osm.BuildingCount) {
		return errors.New("OSM sidecar mismatch")
	}
	if e.seenLandmarks != len(e.landmarks) {
		return errors.New("landmark footprint link missing")
	}
	return nil
}

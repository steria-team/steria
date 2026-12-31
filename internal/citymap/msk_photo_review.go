package citymap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const mskReviewSHA = "86eae93105b6848ca8fc9704f67e9479d2a22cd5b5d70d4bc81e4c2f431a2b95"
const mskReviewPackSHA = "731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade"
const mskReviewSourceSHA = "55e6a17c989acec42f4cb0f714232d675e7e011449e4a8649062f570d44c10e9"

var reviewID = regexp.MustCompile("^[0-9a-f]{32}$")
var reviewDecimal = regexp.MustCompile("^[1-9][0-9]{0,19}$")
var reviewBuilding = regexp.MustCompile("^msk-osm-(way|relation)-[1-9][0-9]*$")
var ErrPhotoReviewUnavailable = errors.New("photo review unavailable")
var ErrPhotoReviewNotFound = errors.New("candidate not found")
var ErrPhotoReviewConflict = errors.New("candidate cannot be approved or changed")
var ErrPhotoReviewInvalid = errors.New("invalid explicit review")

type mskReviewRow struct {
	CandidateID       string    `json:"candidate_id"`
	HeritageID        string    `json:"heritage_id"`
	Address           string    `json:"address"`
	AddressKey        []string  `json:"address_key"`
	Point             []float64 `json:"point"`
	FileTitle         string    `json:"file_title"`
	SourceRevisionURL string    `json:"source_revision_url"`
	SourceRevision    string    `json:"source_revision"`
	SourceDate        string    `json:"source_date"`
	RecordDigest      string    `json:"record_digest"`
	Scope             string    `json:"scope"`
	Priority          string    `json:"priority"`
	DisplayAllowed    bool      `json:"display_allowed"`
	GenerationAllowed bool      `json:"generation_allowed"`
}
type mskReviewSidecar struct {
	Version           int                     `json:"version"`
	City              string                  `json:"city"`
	Source            string                  `json:"source"`
	SourceLicense     string                  `json:"source_license"`
	SourceLicenseURL  string                  `json:"source_license_url"`
	SourceSnapshot    string                  `json:"source_snapshot"`
	SourceDatasetSHA  string                  `json:"source_dataset_sha256"`
	FootprintsSHA     string                  `json:"footprints_sha256"`
	FrameCount        int                     `json:"frame_count"`
	PointerCount      int                     `json:"pointer_count"`
	CategoryOnlyCount int                     `json:"category_only_count"`
	Records           map[string]mskReviewRow `json:"records"`
}
type ReviewPoint struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}
type PhotoReviewCandidate struct {
	CandidateID       string      `json:"candidate_id"`
	City              string      `json:"city"`
	BuildingID        string      `json:"building_id"`
	Address           string      `json:"address"`
	BuildingPoint     ReviewPoint `json:"building_point"`
	BuildingGeometry  *Geometry   `json:"building_geometry,omitempty"`
	SourceTitle       string      `json:"source_title"`
	SourcePage        string      `json:"source_page"`
	SourcePoint       ReviewPoint `json:"source_point"`
	SourceRevisionURL string      `json:"source_revision_url"`
	SourceLicense     string      `json:"source_attribution_license"`
	IdentityState     string      `json:"identity_state"`
	Priority          string      `json:"priority"`
	GeometryVerified  bool        `json:"geometry_verified"`
	LicenseState      string      `json:"license_state"`
	PreviewAllowed    bool        `json:"preview_allowed"`
	Decision          string      `json:"decision"`
	Reason            string      `json:"reason,omitempty"`
	ReviewedAt        *time.Time  `json:"reviewed_at,omitempty"`
}
type PhotoReviewPage struct {
	Version           int                    `json:"version"`
	Enabled           bool                   `json:"enabled"`
	Total             int                    `json:"total"`
	Pending           int                    `json:"pending"`
	Accepted          int                    `json:"accepted"`
	Rejected          int                    `json:"rejected"`
	Unknown           int                    `json:"unknown"`
	Offset            int                    `json:"offset"`
	NextOffset        *int                   `json:"next_offset"`
	FrameCount        int                    `json:"frame_count"`
	PointerCount      int                    `json:"pointer_count"`
	CategoryOnlyCount int                    `json:"category_only_count"`
	Candidates        []PhotoReviewCandidate `json:"candidates"`
}
type PhotoReviewInput struct {
	Decision        string `json:"decision"`
	Confirm         bool   `json:"confirm"`
	Reason          string `json:"reason,omitempty"`
	VisualConfirmed bool   `json:"visual_confirmed,omitempty"`
	RightsConfirmed bool   `json:"rights_confirmed,omitempty"`
}
type reviewAudit struct {
	CandidateID string    `json:"candidate_id"`
	Digest      string    `json:"record_digest"`
	Decision    string    `json:"decision"`
	Reason      string    `json:"reason,omitempty"`
	At          time.Time `json:"at"`
}
type reviewJournal struct {
	Version    int           `json:"version"`
	SidecarSHA string        `json:"sidecar_sha256"`
	Events     []reviewAudit `json:"events"`
}
type mskPhotoReview struct {
	mu      sync.Mutex
	rows    []PhotoReviewCandidate
	index   map[string]int
	digests map[string]string
	current map[string]reviewAudit
	file    string
	lock    *os.File
	journal reviewJournal
	invalid bool
}

func reviewSHA(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func boundedReviewRead(path string, max int64) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, max+1))
	if e != nil || int64(len(b)) > max {
		return nil, ErrPhotoReviewUnavailable
	}
	return b, nil
}
func (m *Map) EnableMskPhotoReview(dataDir, journalDir string) error {
	if m == nil || m.metro["msk"] == nil || m.metro["msk"].manifest.FootprintsSHA256 != mskReviewPackSHA || journalDir == "" {
		return ErrPhotoReviewUnavailable
	}
	b, e := boundedReviewRead(filepath.Join(dataDir, "msk-wlm-photo-review-v1.json"), 2<<20)
	if e != nil || reviewSHA(string(b)) != mskReviewSHA {
		return ErrPhotoReviewUnavailable
	}
	var s mskReviewSidecar
	if json.Unmarshal(b, &s) != nil || s.Version != 1 || s.City != "msk" || s.Source != "Wikimedia Commons WLM" || s.SourceLicense != "CC BY-SA 4.0" || s.SourceLicenseURL != "https://creativecommons.org/licenses/by-sa/4.0/" || s.SourceSnapshot != "ruwikivoyage-20261201" || s.SourceDatasetSHA != mskReviewSourceSHA || s.FootprintsSHA != mskReviewPackSHA || s.FrameCount != 9524 || s.PointerCount != 1214 || s.CategoryOnlyCount != 407 || len(s.Records) != 1214 {
		return ErrPhotoReviewUnavailable
	}
	q := &mskPhotoReview{index: map[string]int{}, digests: map[string]string{}, file: filepath.Join(journalDir, "msk-photo-review-v1.json")}
	names := map[string]bool{}
	for id, r := range s.Records {
		hash := reviewSHA("msk-wlm-review-v1/" + id + "/" + r.HeritageID + "/" + r.FileTitle)
		digest := reviewSHA(strings.Join([]string{r.CandidateID, id, r.HeritageID, r.Address, r.FileTitle, r.SourceRevisionURL, r.SourceRevision}, "\n"))
		if !reviewBuilding.MatchString(id) || !reviewID.MatchString(r.CandidateID) || r.CandidateID != hash[:32] || r.RecordDigest != digest || q.digests[r.CandidateID] != "" || !reviewDecimal.MatchString(r.HeritageID) || !reviewDecimal.MatchString(r.SourceRevision) || r.SourceRevisionURL != "https://ru.wikivoyage.org/wiki/Special:PermanentLink/"+r.SourceRevision || !validMskCandidateTitle(r.FileTitle) || names[strings.ToLower(r.FileTitle)] || len(r.AddressKey) != 4 || r.AddressKey[0] == "" || r.AddressKey[1] == "" || r.Address == "" || len(r.Point) != 2 || r.Scope != "building" || r.DisplayAllowed || r.GenerationAllowed || (r.Priority != "exact_filename_address" && r.Priority != "exact_wlm_address_point") {
			return ErrPhotoReviewUnavailable
		}
		f, ok := m.Feature("msk", id)
		if !ok || f.Properties.Address != r.Address || len(f.center) != 2 {
			return ErrPhotoReviewUnavailable
		}
		p := unifiedPhysicalPointMatcher(f)
		if p == nil || !p(r.Point[0], r.Point[1]) {
			return ErrPhotoReviewUnavailable
		}
		names[strings.ToLower(r.FileTitle)] = true
		q.digests[r.CandidateID] = digest
		q.rows = append(q.rows, PhotoReviewCandidate{CandidateID: r.CandidateID, City: "msk", BuildingID: id, Address: r.Address, BuildingPoint: ReviewPoint{Lat: f.center[1], Lon: f.center[0]}, SourceTitle: r.FileTitle, SourcePage: "https://commons.wikimedia.org/wiki/" + url.PathEscape(strings.ReplaceAll(r.FileTitle, " ", "_")), SourcePoint: ReviewPoint{Lat: r.Point[1], Lon: r.Point[0]}, SourceRevisionURL: r.SourceRevisionURL, SourceLicense: s.SourceLicense, IdentityState: "exact_unique", Priority: r.Priority, GeometryVerified: true, LicenseState: "unverified", Decision: "pending"})
	}
	sort.Slice(q.rows, func(i, j int) bool {
		a, b := q.rows[i], q.rows[j]
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		return a.CandidateID < b.CandidateID
	})
	for i, r := range q.rows {
		q.index[r.CandidateID] = i
	}
	if e := os.MkdirAll(journalDir, 0700); e != nil {
		return e
	}
	m.mskPhotoReview = q
	// Acquire lazily on first authorized read/decision, permitting rolling
	// deploy overlap. No journal or provider work on unauthenticated routes.
	return nil
}
func (q *mskPhotoReview) ready() error {
	if q.invalid {
		return ErrPhotoReviewUnavailable
	}
	if q.lock != nil {
		return nil
	}
	l, e := openUnifiedLock(q.file + ".lock")
	if e != nil {
		return ErrPhotoReviewUnavailable
	}
	j := reviewJournal{Version: 1, SidecarSHA: mskReviewSHA, Events: []reviewAudit{}}
	b, e := boundedReviewRead(q.file, 2<<20)
	if e == nil {
		if json.Unmarshal(b, &j) != nil {
			q.invalid = true
		}
	} else if !os.IsNotExist(e) {
		q.invalid = true
	}
	if j.Version != 1 || j.SidecarSHA != mskReviewSHA || len(j.Events) > len(q.rows)*2 {
		q.invalid = true
	}
	current := map[string]reviewAudit{}
	for _, v := range j.Events {
		old := current[v.CandidateID]
		if q.digests[v.CandidateID] == "" || q.digests[v.CandidateID] != v.Digest || v.At.IsZero() || old.Decision == "rejected" || old.Decision == v.Decision || !validReviewEvent(v) {
			q.invalid = true
			break
		}
		current[v.CandidateID] = v
	}
	if q.invalid {
		l.Close()
		return ErrPhotoReviewUnavailable
	}
	q.lock = l
	q.journal = j
	q.current = current
	return nil
}
func validReviewEvent(v reviewAudit) bool {
	if v.Decision == "unknown" {
		return v.Reason == "" || v.Reason == "unclear_identity" || v.Reason == "license_unverified"
	}
	if v.Decision != "rejected" {
		return false
	}
	switch v.Reason {
	case "wrong_building", "unclear_identity", "license_unverified", "poor_quality", "duplicate", "other":
		return true
	}
	return false
}
func (q *mskPhotoReview) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.lock != nil {
		q.lock.Close()
		q.lock = nil
	}
}
func (q *mskPhotoReview) candidate(i int) PhotoReviewCandidate {
	c := q.rows[i]
	if v, ok := q.current[c.CandidateID]; ok {
		c.Decision = v.Decision
		c.Reason = v.Reason
		t := v.At
		c.ReviewedAt = &t
	}
	return c
}
func (q *mskPhotoReview) page(offset, limit int) PhotoReviewPage {
	p := PhotoReviewPage{Version: 1, Enabled: true, Total: len(q.rows), Offset: offset, FrameCount: 9524, PointerCount: 1214, CategoryOnlyCount: 407, Candidates: []PhotoReviewCandidate{}}
	for _, v := range q.current {
		if v.Decision == "rejected" {
			p.Rejected++
		} else {
			p.Unknown++
		}
	}
	p.Pending = p.Total - p.Rejected - p.Unknown
	end := min(p.Total, offset+limit)
	for i := offset; i < end; i++ {
		p.Candidates = append(p.Candidates, q.candidate(i))
	}
	if end < p.Total {
		p.NextOffset = &end
	}
	return p
}
func (m *Map) MskPhotoReviewPage(offset, limit int) (PhotoReviewPage, error) {
	q := m.mskPhotoReview
	if q == nil {
		return PhotoReviewPage{}, ErrPhotoReviewUnavailable
	}
	if offset < 0 || offset > 1214 || limit < 1 || limit > 50 {
		return PhotoReviewPage{}, ErrPhotoReviewInvalid
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if e := q.ready(); e != nil {
		return PhotoReviewPage{}, e
	}
	return q.page(offset, limit), nil
}
func (m *Map) MskPhotoReviewDetail(id string) (PhotoReviewCandidate, error) {
	q := m.mskPhotoReview
	if q == nil {
		return PhotoReviewCandidate{}, ErrPhotoReviewUnavailable
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if e := q.ready(); e != nil {
		return PhotoReviewCandidate{}, e
	}
	i, ok := q.index[id]
	if !ok {
		return PhotoReviewCandidate{}, ErrPhotoReviewNotFound
	}
	c := q.candidate(i)
	if f, ok := m.Feature("msk", c.BuildingID); ok && len(f.Geometry.Coordinates) <= 65536 {
		g := f.Geometry
		c.BuildingGeometry = &g
	}
	return c, nil
}
func (q *mskPhotoReview) save(j reviewJournal) error {
	b, e := json.Marshal(j)
	if e != nil || len(b) > 2<<20 {
		return ErrPhotoReviewUnavailable
	}
	d := filepath.Dir(q.file)
	f, e := os.CreateTemp(d, ".msk-photo-review-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	if x := f.Close(); e == nil {
		e = x
	}
	if e != nil {
		return e
	}
	if e = os.Rename(tmp, q.file); e != nil {
		return e
	}
	dir, e := os.Open(d)
	if e != nil {
		return e
	}
	defer dir.Close()
	return dir.Sync()
}
func (m *Map) MskPhotoReviewDecide(id string, in PhotoReviewInput) (PhotoReviewCandidate, PhotoReviewPage, error) {
	q := m.mskPhotoReview
	if q == nil {
		return PhotoReviewCandidate{}, PhotoReviewPage{}, ErrPhotoReviewUnavailable
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if e := q.ready(); e != nil {
		return PhotoReviewCandidate{}, PhotoReviewPage{}, e
	}
	i, ok := q.index[id]
	if !ok {
		return PhotoReviewCandidate{}, PhotoReviewPage{}, ErrPhotoReviewNotFound
	}
	if !in.Confirm {
		return PhotoReviewCandidate{}, PhotoReviewPage{}, ErrPhotoReviewInvalid
	}
	if in.Decision == "accept" {
		return PhotoReviewCandidate{}, PhotoReviewPage{}, ErrPhotoReviewConflict
	}
	state := map[string]string{"reject": "rejected", "skip": "unknown"}[in.Decision]
	v := reviewAudit{CandidateID: id, Digest: q.digests[id], Decision: state, Reason: in.Reason, At: time.Now().UTC()}
	if !validReviewEvent(v) || in.VisualConfirmed || in.RightsConfirmed {
		return PhotoReviewCandidate{}, PhotoReviewPage{}, ErrPhotoReviewInvalid
	}
	old := q.current[id]
	if old.Decision == state && old.Reason == v.Reason {
		return q.candidate(i), q.page(0, 0), nil
	}
	if old.Decision == "rejected" || old.Decision == state {
		return PhotoReviewCandidate{}, PhotoReviewPage{}, ErrPhotoReviewConflict
	}
	j := q.journal
	j.Events = append(append([]reviewAudit{}, j.Events...), v)
	if e := q.save(j); e != nil {
		q.invalid = true
		return PhotoReviewCandidate{}, PhotoReviewPage{}, ErrPhotoReviewUnavailable
	}
	q.journal = j
	q.current[id] = v
	return q.candidate(i), q.page(0, 0), nil
}

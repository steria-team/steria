package citymap

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/houses"
)

const OwnerLocalPhotoInputLimit = 8 << 20
const ownerLocalPhotoOutputLimit = 4 << 20
const ownerLocalPhotoJournalLimit = 2 << 20
const ownerLocalPhotoTotalLimit = 256 << 20
const ownerLocalPhotoMaxStages = 200
const ownerLocalPhotoLicense = "Owner-provided publication permission"

var ErrOwnerLocalDisabled = errors.New("owner local photo unavailable")
var ErrOwnerLocalInvalid = errors.New("invalid local photo request")
var ErrOwnerLocalConflict = errors.New("photo already exists, busy, or stale stage")
var ErrOwnerLocalNotFound = errors.New("local photo stage not found")
var ErrOwnerLocalTooLarge = errors.New("local photo exceeds size or dimensions")

type OwnerLocalPhotoInput struct {
	RequestID           string `json:"request_id"`
	TargetFingerprint   string `json:"target_fingerprint"`
	Author              string `json:"author"`
	RightsBasis         string `json:"rights_basis"`
	PermissionReference string `json:"permission_reference,omitempty"`
	CaptureDate         string `json:"capture_date,omitempty"`
	RightsAttested      bool   `json:"rights_attested"`
}

type OwnerLocalPhotoDecision struct {
	StageID           string `json:"stage_id"`
	TargetFingerprint string `json:"target_fingerprint"`
	SHA256            string `json:"sha256"`
	ConfirmRights     bool   `json:"confirm_rights,omitempty"`
	ConfirmVisual     bool   `json:"confirm_visual,omitempty"`
	Confirm           bool   `json:"confirm,omitempty"`
}

type OwnerLocalPhotoStage struct {
	StageID    string               `json:"stage_id"`
	BuildingID string               `json:"building_id"`
	HouseID    string               `json:"house_id"`
	Input      OwnerLocalPhotoInput `json:"input"`
	SHA256     string               `json:"sha256"`
	Bytes      int                  `json:"bytes"`
	Width      int                  `json:"width"`
	Height     int                  `json:"height"`
	CreatedAt  time.Time            `json:"created_at"`
	State      string               `json:"state,omitempty"`
	DecidedAt  *time.Time           `json:"decided_at,omitempty"`
}

type OwnerLocalPhotoTarget struct {
	Version           int                   `json:"version"`
	City              string                `json:"city"`
	BuildingID        string                `json:"building_id"`
	Address           string                `json:"address"`
	BuildingGeometry  Geometry              `json:"building_geometry"`
	TargetFingerprint string                `json:"target_fingerprint"`
	BlockedReason     string                `json:"blocked_reason,omitempty"`
	Stage             *OwnerLocalPhotoStage `json:"stage,omitempty"`
	houseID           string
}

type ownerLocalPhotoEvent struct {
	StageID          string    `json:"stage_id"`
	Decision         string    `json:"decision"`
	At               time.Time `json:"at"`
	RightsConfirmed  bool      `json:"rights_confirmed,omitempty"`
	VisualConfirmed  bool      `json:"visual_confirmed,omitempty"`
	DiscardConfirmed bool      `json:"discard_confirmed,omitempty"`
}

type ownerLocalPhotoJournal struct {
	Version int                    `json:"version"`
	Stages  []OwnerLocalPhotoStage `json:"stages"`
	Events  []ownerLocalPhotoEvent `json:"events"`
}

type ownerLocalPhotoStore struct {
	mu      sync.Mutex
	dir     string
	lock    *os.File
	invalid bool
	slots   chan struct{}
}

func ownerLocalHash(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func ownerLocalDigest(s string) bool {
	if len(s) != 64 || s != strings.ToLower(s) {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
func ownerLocalText(s string, limit int) bool {
	if len(s) > limit || !utf8.ValidString(s) || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return false
		}
	}
	return true
}
func ownerLocalValidInput(v OwnerLocalPhotoInput, now time.Time) bool {
	if !reviewID.MatchString(v.RequestID) || !ownerLocalDigest(v.TargetFingerprint) || !v.RightsAttested || v.Author == "" || !ownerLocalText(v.Author, 240) || !ownerLocalText(v.PermissionReference, 512) {
		return false
	}
	// Permission reference is private administrative evidence; never a URL,
	// filesystem path, original filename, or external image lookup.
	if strings.Contains(v.PermissionReference, "://") || strings.Contains(v.PermissionReference, "\\") {
		return false
	}
	switch v.RightsBasis {
	case "owner_created":
	case "explicit_permission":
		if v.PermissionReference == "" {
			return false
		}
	default:
		return false
	}
	if v.CaptureDate != "" {
		t, e := time.Parse(time.DateOnly, v.CaptureDate)
		if e != nil || t.Year() < 1800 || t.After(now.UTC().Truncate(24*time.Hour)) || t.Format(time.DateOnly) != v.CaptureDate {
			return false
		}
	}
	return true
}

type ownerLocalBoundedBuffer struct{ bytes.Buffer }

func (b *ownerLocalBoundedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > ownerLocalPhotoOutputLimit {
		return 0, ErrOwnerLocalTooLarge
	}
	return b.Buffer.Write(p)
}

// Reencode the decoded pixels; original file bytes, names, EXIF, GPS and
// ancillary chunks never reach durable storage or the public image route.
func normalizeOwnerLocalPhoto(input []byte) ([]byte, int, int, error) {
	if len(input) > OwnerLocalPhotoInputLimit {
		return nil, 0, 0, ErrOwnerLocalTooLarge
	}
	if len(input) == 0 {
		return nil, 0, 0, ErrOwnerLocalInvalid
	}
	cfg, kind, e := image.DecodeConfig(bytes.NewReader(input))
	if e != nil || (kind != "jpeg" && kind != "png") {
		return nil, 0, 0, ErrOwnerLocalInvalid
	}
	if cfg.Width < 32 || cfg.Height < 32 || cfg.Width > 4096 || cfg.Height > 4096 || int64(cfg.Width)*int64(cfg.Height) > 12_000_000 {
		return nil, 0, 0, ErrOwnerLocalTooLarge
	}
	// Animated PNG has more than one visual subject; reject rather than
	// silently choose a frame. Detect a valid chunk marker conservatively.
	if kind == "png" && bytes.Contains(input, []byte("acTL")) {
		return nil, 0, 0, ErrOwnerLocalInvalid
	}
	decoded, kind2, e := image.Decode(bytes.NewReader(input))
	if e != nil || kind2 != kind || decoded.Bounds().Dx() != cfg.Width || decoded.Bounds().Dy() != cfg.Height {
		return nil, 0, 0, ErrOwnerLocalInvalid
	}
	dst := image.NewRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), decoded, decoded.Bounds().Min, draw.Over)
	var out ownerLocalBoundedBuffer
	if e = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 88}); e != nil {
		if errors.Is(e, ErrOwnerLocalTooLarge) {
			return nil, 0, 0, e
		}
		return nil, 0, 0, ErrOwnerLocalInvalid
	}
	return out.Bytes(), cfg.Width, cfg.Height, nil
}
func ownerLocalStageID(id string, in OwnerLocalPhotoInput, sha string) string {
	return ownerLocalHash([]byte(id + "\n" + in.TargetFingerprint + "\n" + in.RequestID + "\n" + sha))[:32]
}
func ownerLocalJournalEmpty() ownerLocalPhotoJournal {
	return ownerLocalPhotoJournal{Version: 1, Stages: []OwnerLocalPhotoStage{}, Events: []ownerLocalPhotoEvent{}}
}
func ownerLocalJournalValid(j ownerLocalPhotoJournal) bool {
	if j.Version != 1 || len(j.Stages) > ownerLocalPhotoMaxStages || len(j.Events) > len(j.Stages) {
		return false
	}
	stages := map[string]OwnerLocalPhotoStage{}
	requests := map[string]bool{}
	contentOwner := map[string]string{}
	var total int64
	for _, r := range j.Stages {
		if !reviewBuilding.MatchString(r.BuildingID) || !houses.MapHouseID(r.HouseID) || !ownerLocalValidInput(r.Input, r.CreatedAt) || !ownerLocalDigest(r.SHA256) || r.StageID != ownerLocalStageID(r.BuildingID, r.Input, r.SHA256) || r.Bytes <= 0 || r.Bytes > ownerLocalPhotoOutputLimit || r.Width < 32 || r.Height < 32 || r.Width > 4096 || r.Height > 4096 || int64(r.Width)*int64(r.Height) > 12_000_000 || r.CreatedAt.IsZero() || r.State != "" || r.DecidedAt != nil || requests[r.Input.RequestID] || stages[r.StageID].StageID != "" {
			return false
		}
		if prior := contentOwner[r.SHA256]; prior != "" && prior != r.BuildingID {
			return false
		}
		contentOwner[r.SHA256] = r.BuildingID
		stages[r.StageID] = r
		requests[r.Input.RequestID] = true
		total += int64(r.Bytes)
	}
	if total > ownerLocalPhotoTotalLimit {
		return false
	}
	decided := map[string]bool{}
	published := map[string]bool{}
	for _, ev := range j.Events {
		r := stages[ev.StageID]
		if r.StageID == "" || decided[ev.StageID] || ev.At.Before(r.CreatedAt) || ev.At.IsZero() || (ev.Decision != "published" && ev.Decision != "discarded") {
			return false
		}
		if ev.Decision == "published" {
			if !ev.RightsConfirmed || !ev.VisualConfirmed || ev.DiscardConfirmed {
				return false
			}
			if published[r.BuildingID] {
				return false
			}
			published[r.BuildingID] = true
		} else if !ev.DiscardConfirmed || ev.RightsConfirmed || ev.VisualConfirmed {
			return false
		}
		decided[ev.StageID] = true
	}
	active := map[string]bool{}
	for _, r := range j.Stages {
		if !decided[r.StageID] {
			if active[r.BuildingID] || published[r.BuildingID] {
				return false
			}
			active[r.BuildingID] = true
		}
	}
	return true
}
func (q *ownerLocalPhotoStore) journalPath() string { return filepath.Join(q.dir, "journal-v1.json") }
func ownerLocalReadRegular(path string, max int64) ([]byte, error) {
	s, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !s.Mode().IsRegular() || s.Size() > max {
		return nil, ErrOwnerLocalDisabled
	}
	return boundedReviewRead(path, max)
}
func (q *ownerLocalPhotoStore) load() (ownerLocalPhotoJournal, error) {
	if q.invalid {
		return ownerLocalPhotoJournal{}, ErrOwnerLocalDisabled
	}
	b, e := ownerLocalReadRegular(q.journalPath(), ownerLocalPhotoJournalLimit)
	if os.IsNotExist(e) {
		return ownerLocalJournalEmpty(), nil
	}
	var j ownerLocalPhotoJournal
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e != nil || d.Decode(&j) != nil || d.Decode(new(any)) != io.EOF || !ownerLocalJournalValid(j) {
		q.invalid = true
		return ownerLocalPhotoJournal{}, ErrOwnerLocalDisabled
	}
	return j, nil
}
func (q *ownerLocalPhotoStore) writable() (ownerLocalPhotoJournal, error) {
	if q.invalid {
		return ownerLocalPhotoJournal{}, ErrOwnerLocalDisabled
	}
	if q.lock == nil {
		l, e := openUnifiedLock(q.journalPath() + ".lock")
		if e != nil {
			return ownerLocalPhotoJournal{}, ErrOwnerLocalDisabled
		}
		q.lock = l
	}
	return q.load()
}
func ownerLocalAtomicWrite(dir, path string, b []byte) error {
	f, e := os.CreateTemp(dir, ".owner-local-")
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
	if e = os.Rename(tmp, path); e != nil {
		return e
	}
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func (q *ownerLocalPhotoStore) save(j ownerLocalPhotoJournal) error {
	b, e := json.Marshal(j)
	if e != nil || len(b) > ownerLocalPhotoJournalLimit || !ownerLocalJournalValid(j) {
		q.invalid = true
		return ErrOwnerLocalDisabled
	}
	if e = ownerLocalAtomicWrite(q.dir, q.journalPath(), b); e != nil {
		q.invalid = true
		return ErrOwnerLocalDisabled
	}
	return nil
}
func (q *ownerLocalPhotoStore) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.lock != nil {
		q.lock.Close()
		q.lock = nil
	}
}
func (j ownerLocalPhotoJournal) stage(r OwnerLocalPhotoStage) OwnerLocalPhotoStage {
	r.State = "staged"
	for _, e := range j.Events {
		if e.StageID == r.StageID {
			r.State = e.Decision
			t := e.At
			r.DecidedAt = &t
			break
		}
	}
	return r
}
func (j ownerLocalPhotoJournal) find(id string) (OwnerLocalPhotoStage, bool) {
	for _, r := range j.Stages {
		if r.StageID == id {
			return j.stage(r), true
		}
	}
	return OwnerLocalPhotoStage{}, false
}
func (j ownerLocalPhotoJournal) current(id string) *OwnerLocalPhotoStage {
	for i := len(j.Stages) - 1; i >= 0; i-- {
		if j.Stages[i].BuildingID == id {
			r := j.stage(j.Stages[i])
			if r.State != "discarded" {
				return &r
			}
		}
	}
	return nil
}
func (q *ownerLocalPhotoStore) bytes(r OwnerLocalPhotoStage) ([]byte, error) {
	if !reviewID.MatchString(r.StageID) || !ownerLocalDigest(r.SHA256) {
		return nil, ErrOwnerLocalDisabled
	}
	b, e := ownerLocalReadRegular(filepath.Join(q.dir, r.StageID+".jpg"), ownerLocalPhotoOutputLimit)
	if e != nil || len(b) != r.Bytes || ownerLocalHash(b) != r.SHA256 {
		return nil, ErrOwnerLocalDisabled
	}
	return b, nil
}
func (q *ownerLocalPhotoStore) stage(t OwnerLocalPhotoTarget, in OwnerLocalPhotoInput, body []byte, w, h int, now time.Time) (OwnerLocalPhotoStage, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j, e := q.writable()
	if e != nil {
		return OwnerLocalPhotoStage{}, e
	}
	sha := ownerLocalHash(body)
	sid := ownerLocalStageID(t.BuildingID, in, sha)
	for _, old := range j.Stages {
		if old.Input.RequestID == in.RequestID {
			if old.StageID == sid && old.Input == in && old.HouseID == t.houseID && old.Bytes == len(body) && old.Width == w && old.Height == h {
				if _, e = q.bytes(old); e != nil {
					return OwnerLocalPhotoStage{}, e
				}
				return j.stage(old), nil
			}
			return OwnerLocalPhotoStage{}, ErrOwnerLocalConflict
		}
	}
	for _, old := range j.Stages {
		if old.SHA256 == sha && old.BuildingID != t.BuildingID {
			return OwnerLocalPhotoStage{}, ErrOwnerLocalConflict
		}
	}
	if j.current(t.BuildingID) != nil {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalConflict
	}
	if len(j.Stages) >= ownerLocalPhotoMaxStages {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalTooLarge
	}
	// Count all local content including any crash orphan before admitting writes.
	files, e := os.ReadDir(q.dir)
	if e != nil {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalDisabled
	}
	var total int64
	exists := false
	for _, f := range files {
		if strings.HasSuffix(f.Name(), ".jpg") {
			s, e := f.Info()
			if e != nil || !s.Mode().IsRegular() {
				return OwnerLocalPhotoStage{}, ErrOwnerLocalDisabled
			}
			total += s.Size()
			if f.Name() == sid+".jpg" {
				exists = true
			}
		}
	}
	if !exists && total+int64(len(body)) > ownerLocalPhotoTotalLimit {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalTooLarge
	}
	r := OwnerLocalPhotoStage{StageID: sid, BuildingID: t.BuildingID, HouseID: t.houseID, Input: in, SHA256: sha, Bytes: len(body), Width: w, Height: h, CreatedAt: now}
	file := filepath.Join(q.dir, sid+".jpg")
	if exists {
		if _, e = q.bytes(r); e != nil {
			return OwnerLocalPhotoStage{}, e
		}
	} else if e = ownerLocalAtomicWrite(q.dir, file, body); e != nil {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalDisabled
	}
	j.Stages = append(j.Stages, r)
	if e = q.save(j); e != nil {
		return OwnerLocalPhotoStage{}, e
	}
	return j.stage(r), nil
}
func (q *ownerLocalPhotoStore) decide(t OwnerLocalPhotoTarget, in OwnerLocalPhotoDecision, state string, now time.Time) (OwnerLocalPhotoStage, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j, e := q.writable()
	if e != nil {
		return OwnerLocalPhotoStage{}, e
	}
	r, ok := j.find(in.StageID)
	if !ok || r.BuildingID != t.BuildingID {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalNotFound
	}
	if r.Input.TargetFingerprint != t.TargetFingerprint || in.TargetFingerprint != t.TargetFingerprint || r.SHA256 != in.SHA256 {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalConflict
	}
	if r.State == state {
		if state == "published" {
			if _, e = q.bytes(r); e != nil {
				return OwnerLocalPhotoStage{}, e
			}
		}
		return r, nil
	}
	if r.State != "staged" {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalConflict
	}
	if state == "published" {
		if _, e = q.bytes(r); e != nil {
			return OwnerLocalPhotoStage{}, e
		}
	}
	ev := ownerLocalPhotoEvent{StageID: r.StageID, Decision: state, At: now, RightsConfirmed: in.ConfirmRights, VisualConfirmed: in.ConfirmVisual, DiscardConfirmed: in.Confirm}
	j.Events = append(j.Events, ev)
	if e = q.save(j); e != nil {
		return OwnerLocalPhotoStage{}, e
	}
	r, _ = j.find(r.StageID)
	return r, nil
}

func (m *Map) EnableOwnerLocalPhotos(dir string) error {
	if m == nil || dir == "" || m.metro["msk"] == nil || m.metro["msk"].manifest.FootprintsSHA256 != mskReviewPackSHA {
		return ErrOwnerLocalDisabled
	}
	d := filepath.Join(dir, "msk-owner-local-photo-v1")
	if e := os.MkdirAll(d, 0700); e != nil {
		return e
	}
	s, e := os.Lstat(d)
	if e != nil || !s.IsDir() || s.Mode()&os.ModeSymlink != 0 {
		return ErrOwnerLocalDisabled
	}
	q := &ownerLocalPhotoStore{dir: d, slots: make(chan struct{}, 1)}
	if _, e = q.load(); e != nil {
		return e
	}
	m.ownerLocalPhotos = q
	return nil
}
func (m *Map) ownerLocalTarget(id string) (OwnerLocalPhotoTarget, error) {
	if m == nil || m.ownerLocalPhotos == nil || m.metro["msk"] == nil {
		return OwnerLocalPhotoTarget{}, ErrOwnerLocalDisabled
	}
	if !reviewBuilding.MatchString(id) {
		return OwnerLocalPhotoTarget{}, ErrOwnerLocalInvalid
	}
	pack := m.metro["msk"]
	if pack.manifest.FootprintsSHA256 != mskReviewPackSHA {
		return OwnerLocalPhotoTarget{}, ErrOwnerLocalDisabled
	}
	f, ok := m.Feature("msk", id)
	if !ok {
		return OwnerLocalPhotoTarget{}, ErrOwnerLocalNotFound
	}
	if len(f.Geometry.Coordinates) > 65536 || unifiedPhysicalPointMatcher(f) == nil {
		return OwnerLocalPhotoTarget{}, ErrOwnerLocalInvalid
	}
	d := metroDetail("msk", f, pack.manifest.Snapshot)
	h, ok := d.House.(houses.House)
	if !ok {
		return OwnerLocalPhotoTarget{}, ErrOwnerLocalInvalid
	}
	raw, e := json.Marshal(struct {
		City, ID, Pack, Snapshot, Address string
		Geometry                          Geometry
	}{"msk", id, pack.manifest.FootprintsSHA256, pack.manifest.Snapshot, f.Properties.Address, f.Geometry})
	if e != nil {
		return OwnerLocalPhotoTarget{}, ErrOwnerLocalInvalid
	}
	return OwnerLocalPhotoTarget{Version: 1, City: "msk", BuildingID: id, Address: f.Properties.Address, BuildingGeometry: f.Geometry, TargetFingerprint: ownerLocalHash(raw), houseID: h.ID()}, nil
}
func (m *Map) hasOwnerLocalPhotoConflict(id string) bool {
	// Even stale pinned or cached photos must not be overwritten by this path.
	if _, ok := FindMskDatedPhotoPin(id); ok {
		return true
	}
	if r := m.research; r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, key := range []string{photoKey("msk", id), key("msk", id), siteKey("msk", id), purposeKey("msk", id)} {
			v := r.db.Records[key]
			if v.Photo != nil || v.Status == "researching" {
				return true
			}
		}
	}
	return false
}
func (m *Map) OwnerLocalPhotoTarget(id string) (OwnerLocalPhotoTarget, error) {
	t, e := m.ownerLocalTarget(id)
	if e != nil {
		return t, e
	}
	q := m.ownerLocalPhotos
	q.mu.Lock()
	j, e := q.load()
	q.mu.Unlock()
	if e != nil {
		return t, e
	}
	t.Stage = j.current(id)
	if m.hasOwnerLocalPhotoConflict(id) {
		t.BlockedReason = "existing_photo_or_busy"
	}
	if t.Stage != nil && t.Stage.Input.TargetFingerprint != t.TargetFingerprint {
		t.BlockedReason = "stale_target"
	}
	return t, nil
}
func (m *Map) StageOwnerLocalPhoto(id string, in OwnerLocalPhotoInput, raw []byte) (OwnerLocalPhotoStage, error) {
	t, e := m.ownerLocalTarget(id)
	if e != nil {
		return OwnerLocalPhotoStage{}, e
	}
	now := time.Now().UTC()
	if !ownerLocalValidInput(in, now) {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalInvalid
	}
	if in.TargetFingerprint != t.TargetFingerprint {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalConflict
	}
	q := m.ownerLocalPhotos
	select {
	case q.slots <- struct{}{}:
		defer func() { <-q.slots }()
	default:
		return OwnerLocalPhotoStage{}, ErrOwnerLocalConflict
	}
	b, w, h, e := normalizeOwnerLocalPhoto(raw)
	if e != nil {
		return OwnerLocalPhotoStage{}, e
	}
	m.ownerLocalPhotoAdmission.Lock()
	defer m.ownerLocalPhotoAdmission.Unlock()
	if m.hasOwnerLocalPhotoConflict(id) {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalConflict
	}
	return q.stage(t, in, b, w, h, now)
}
func (m *Map) OwnerLocalPhotoPreview(id, sid string) ([]byte, error) {
	t, e := m.ownerLocalTarget(id)
	if e != nil {
		return nil, e
	}
	if !reviewID.MatchString(sid) {
		return nil, ErrOwnerLocalInvalid
	}
	q := m.ownerLocalPhotos
	q.mu.Lock()
	defer q.mu.Unlock()
	j, e := q.load()
	if e != nil {
		return nil, e
	}
	r, ok := j.find(sid)
	if !ok || r.BuildingID != id || r.State != "staged" || r.Input.TargetFingerprint != t.TargetFingerprint {
		return nil, ErrOwnerLocalNotFound
	}
	return q.bytes(r)
}
func (m *Map) DecideOwnerLocalPhoto(id string, in OwnerLocalPhotoDecision, state string) (OwnerLocalPhotoStage, error) {
	t, e := m.ownerLocalTarget(id)
	if e != nil {
		return OwnerLocalPhotoStage{}, e
	}
	if !reviewID.MatchString(in.StageID) || !ownerLocalDigest(in.SHA256) || !ownerLocalDigest(in.TargetFingerprint) {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalInvalid
	}
	if (state == "published" && (!in.ConfirmRights || !in.ConfirmVisual || in.Confirm)) || (state == "discarded" && (!in.Confirm || in.ConfirmRights || in.ConfirmVisual)) || (state != "published" && state != "discarded") {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalInvalid
	}
	m.ownerLocalPhotoAdmission.Lock()
	defer m.ownerLocalPhotoAdmission.Unlock()
	if state == "published" && m.hasOwnerLocalPhotoConflict(id) {
		return OwnerLocalPhotoStage{}, ErrOwnerLocalConflict
	}
	return m.ownerLocalPhotos.decide(t, in, state, time.Now().UTC())
}
func (m *Map) ownerLocalPublished(id string) (OwnerLocalPhotoStage, bool) {
	if m.ownerLocalPhotos == nil {
		return OwnerLocalPhotoStage{}, false
	}
	t, e := m.ownerLocalTarget(id)
	if e != nil {
		return OwnerLocalPhotoStage{}, false
	}
	q := m.ownerLocalPhotos
	q.mu.Lock()
	defer q.mu.Unlock()
	j, e := q.load()
	if e != nil {
		return OwnerLocalPhotoStage{}, false
	}
	r := j.current(id)
	if r == nil || r.State != "published" || r.Input.TargetFingerprint != t.TargetFingerprint || r.HouseID != t.houseID {
		return OwnerLocalPhotoStage{}, false
	}
	st, e := os.Lstat(filepath.Join(q.dir, r.StageID+".jpg"))
	if e != nil || !st.Mode().IsRegular() || st.Size() != int64(r.Bytes) {
		return OwnerLocalPhotoStage{}, false
	}
	return *r, true
}
func (m *Map) ownerLocalFeatureByHouseID(id string) (string, bool) {
	q := m.ownerLocalPhotos
	if q == nil {
		return "", false
	}
	q.mu.Lock()
	j, e := q.load()
	q.mu.Unlock()
	if e != nil {
		return "", false
	}
	for _, s := range j.Stages {
		if s.HouseID == id && j.stage(s).State == "published" {
			return s.BuildingID, true
		}
	}
	return "", false
}
func (m *Map) attachOwnerLocalPhoto(d Detail) Detail {
	if m.ownerLocalPhotos == nil || d.City != "msk" || d.PhotoStatus == "searching" {
		return d
	}
	h, ok := d.House.(houses.House)
	if !ok || h.Photo != nil {
		return d
	}
	r, ok := m.ownerLocalPublished(d.ID)
	if !ok {
		return d
	}
	no := false
	h.Photo = &houses.Photo{ID: h.ID(), LocalContentID: r.StageID, URL: houses.PhotoPath + h.ID(), Page: houses.PhotoPath + h.ID() + "/provenance", Author: r.Input.Author, License: ownerLocalPhotoLicense, CheckedAt: r.DecidedAt.Format(time.RFC3339), SourceSHA256: r.SHA256, SubjectID: r.BuildingID, CaptureDate: r.Input.CaptureDate, CurrentAppearanceVerified: &no, Usage: houses.PhotoDisplayOnly, GenerationEligible: &no, IdentityBasis: "owner_confirmed_exact_contour"}
	d.House = h
	d.PhotoStatus = "ready"
	d.PhotoReason = ""
	d.PhotoStage = ""
	d.PhotoRetryAt = nil
	d.PhotoSearchAvailable = &no
	d.AutoPhotoAvailable = &no
	d.YandexPhotoSearchAvailable = &no
	return d
}

// Public byte access is possible only through a card that currently resolves
// to the same published, fingerprint-bound local photo. No external fetch.
func (m *Map) OwnerLocalPhotoBytes(houseID, contentID string) ([]byte, error) {
	p, ok := m.Photo(houseID)
	if !ok || p.LocalContentID == "" || p.LocalContentID != contentID {
		return nil, ErrOwnerLocalNotFound
	}
	id, ok := m.ownerLocalFeatureByHouseID(houseID)
	if !ok {
		return nil, ErrOwnerLocalNotFound
	}
	r, ok := m.ownerLocalPublished(id)
	if !ok || r.StageID != contentID {
		return nil, ErrOwnerLocalNotFound
	}
	q := m.ownerLocalPhotos
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.bytes(r)
}

package citymap

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/steria-team/steria/internal/aiauto"
	"github.com/steria-team/steria/internal/houses"
)

// UnifiedSearch is intentionally separate from the old research/purpose and
// photo journals. Only the explicit unified action may spend its reservation.
const UnifiedJobReserveMilliRub = 3000
const unifiedTariffVersion = "2026-12-31-RUB-VAT"

// YEAR SEARCH, PROTECTED: see "Protected year search" in AGENTS.md.
// Raised when the search learns to find the year where it could not before.
const unifiedSearchRevision = 4

const unifiedMaxRecords = 20000
const unifiedMaxJournalBytes = 64 << 20

var unifiedFields = []string{"years", "style", "purpose", "original_purpose", "architect"}

type UnifiedProvider func(context.Context, ResearchRequest, func(string)) (ResearchResult, error)
type UnifiedFreeClaims func(city, id string) map[string][]Fact

type UnifiedQuota struct {
	DailyLimit              int       `json:"daily_limit"`
	Remaining               int       `json:"remaining"`
	GlobalRemaining         int       `json:"global_remaining"`
	ResetAt                 time.Time `json:"reset_at"`
	Owner                   bool      `json:"owner"`
	BudgetRemainingMilliRub int       `json:"budget_remaining_milli_rub"`
}
type UnifiedDetail struct {
	AutoImageStatus     string                         `json:"auto_image_status"`
	FactsRevision       string                         `json:"facts_revision,omitempty"`
	FreeStatus          string                         `json:"free_status"`
	FreeSearchAvailable bool                           `json:"free_search_available"`
	EntryAvailable      bool                           `json:"entry_available"`
	EntryReason         string                         `json:"entry_reason,omitempty"`
	EntryStage          string                         `json:"entry_stage,omitempty"`
	AutoStatus          string                         `json:"auto_status"`
	Accuracy            string                         `json:"accuracy"`
	FilteredFields      []string                       `json:"filtered_fields"`
	Diagnostics         *UnifiedDiagnostics            `json:"diagnostics,omitempty"`
	City                string                         `json:"city"`
	ID                  string                         `json:"id"`
	RequestedID         string                         `json:"requested_id"`
	Status              string                         `json:"status"`
	Stage               string                         `json:"stage,omitempty"`
	SearchAvailable     bool                           `json:"search_available"`
	Reason              string                         `json:"reason,omitempty"`
	MissingFields       []string                       `json:"missing_fields"`
	FoundFields         []string                       `json:"found_fields"`
	BuildingFacts       map[string]houses.BuildingFact `json:"building_facts"`
	Quota               UnifiedQuota                   `json:"quota"`
	JobID               string                         `json:"job_id,omitempty"`
	SearchedAt          *time.Time                     `json:"searched_at,omitempty"`
}
type UnifiedCall struct {
	ID                string     `json:"id"`
	Operation         string     `json:"operation"`
	ReservedMilliRub  int        `json:"reserved_milli_rub"`
	TariffVersion     string     `json:"tariff_version"`
	ReservedAt        time.Time  `json:"reserved_at"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
	Outcome           string     `json:"outcome"`
	HTTPStatus        int        `json:"http_status,omitempty"`
	InputTokens       *int       `json:"input_tokens,omitempty"`
	OutputTokens      *int       `json:"output_tokens,omitempty"`
	EstimatedMilliRub *int       `json:"estimated_milli_rub,omitempty"`
}
type unifiedJob struct {
	Revision        int                 `json:"revision,omitempty"`
	Automatic       bool                `json:"automatic,omitempty"`
	Diagnostics     *UnifiedDiagnostics `json:"diagnostics,omitempty"`
	At              time.Time           `json:"at"`
	ID              string              `json:"id"`
	Identity        string              `json:"identity"`
	Day             string              `json:"day"`
	UserHash        string              `json:"user_hash,omitempty"`
	Owner           bool                `json:"owner"`
	ReserveMilliRub int                 `json:"reserve_milli_rub"`
	Status          string              `json:"status"`
	Stage           string              `json:"stage,omitempty"`
	Reason          string              `json:"reason,omitempty"`
	Missing         []string            `json:"missing"`
	Claims          map[string][]Fact   `json:"claims,omitempty"`
	Calls           []UnifiedCall       `json:"calls"`
}
type unifiedJournal struct {
	Free    map[string]unifiedFreeJob `json:"free,omitempty"`
	Version int                       `json:"version"`
	Jobs    map[string]unifiedJob     `json:"jobs"`
}
type UnifiedResearch struct {
	freeProvider                         UnifiedProvider
	traces                               *traceStore // owner-only history, nil if it is off
	autoGuard                            *aiauto.Guard
	freeSlots                            chan struct{}
	lock                                 *os.File
	closeOnce                            sync.Once
	workers                              sync.WaitGroup
	ctx                                  context.Context
	cancel                               context.CancelFunc
	revision                             uint64
	mu                                   sync.Mutex
	filename                             string
	db                                   unifiedJournal
	provider                             UnifiedProvider
	paidReady                            func() bool
	now                                  func() time.Time
	perUser, global, budget, ownerBudget int
	enabled                              bool
	broken                               bool
	slots                                chan struct{}
}

func (m *Map) SetUnifiedFreeClaims(f UnifiedFreeClaims) {
	m.unifiedFreeClaims = f
	// At most the small immutable reviewed overlay, checked once after pack
	// load; no extra per-feature lookups on map viewport.
	m.viewportFreeKnown = map[string]bool{}
	if freeBuildingOverlayOK {
		for k := range freeBuildingOverlay.byLookup {
			city, id, ok := strings.Cut(k, "/")
			if ok && meaningfulClaims(m.FreeBuildingClaims(city, id)) {
				m.viewportFreeKnown[k] = true
			}
		}
	}
}

// SetUnifiedPaidReady installs the common accounting ledger gate before
// initializing the paid job journal. Existing source facts remain readable.
func (m *Map) SetUnifiedPaidReady(f func() bool) { m.unifiedPaidReady = f }

// SetUnifiedOwnerBudget raises the daily ceiling of reservations for the
// verified owner only; everyone else keeps the common one. Call it before
// EnableUnifiedResearch.
func (m *Map) SetUnifiedOwnerBudget(milliRub int) { m.unifiedOwnerBudget = milliRub }

// budgetFor is the daily ceiling of reservations. Both ceilings are compared
// with the same sum of all reservations of the day.
func (u *UnifiedResearch) budgetFor(owner bool) int {
	if owner {
		return max(u.budget, u.ownerBudget)
	}
	return u.budget
}
func (m *Map) EnableUnifiedResearch(dir string, perUser, global, budgetMilliRub int, paid bool, provider UnifiedProvider) error {
	m.unifiedConfigured = true
	if dir == "" || perUser < 1 || global < 1 || budgetMilliRub < 0 || (paid && provider == nil) {
		return errors.New("invalid unified research configuration")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, e := openUnifiedLock(filepath.Join(dir, "unified-research-v1.lock"))
	if e != nil {
		return e
	}
	success := false
	defer func() {
		if !success {
			lock.Close()
		}
	}()
	life, cancel := context.WithCancel(context.Background())
	defer func() {
		if !success {
			cancel()
		}
	}()
	u := &UnifiedResearch{lock: lock, ctx: life, cancel: cancel, filename: filepath.Join(dir, "unified-research-v1.json"), db: unifiedJournal{Version: 1, Jobs: map[string]unifiedJob{}, Free: map[string]unifiedFreeJob{}}, provider: provider, freeProvider: m.unifiedFreeProvider, autoGuard: m.unifiedAutoGuard, freeSlots: make(chan struct{}, 2), paidReady: m.unifiedPaidReady, now: time.Now, perUser: perUser, global: global, budget: budgetMilliRub, ownerBudget: m.unifiedOwnerBudget, enabled: paid, slots: make(chan struct{}, 2)}
	if m.research != nil {
		u.slots = m.research.slots
		u.traces = m.research.traces
	}
	f, err := os.Open(u.filename)
	var raw []byte
	if err == nil {
		raw, err = io.ReadAll(io.LimitReader(f, unifiedMaxJournalBytes+1))
		f.Close()
		if len(raw) > unifiedMaxJournalBytes {
			return errors.New("unified journal too large")
		}
	}
	if err == nil {
		if json.Unmarshal(raw, &u.db) != nil || u.db.Version != 1 || u.db.Jobs == nil || len(u.db.Jobs) > unifiedMaxRecords {
			return errors.New("invalid unified journal")
		}
		changed := false
		seen := map[string]bool{}
		for k, j := range u.db.Jobs {
			if !validUnifiedJob(k, j) || seen[j.ID] {
				return errors.New("invalid unified job")
			}
			seen[j.ID] = true
			if j.Status == "queued" || j.Status == "running" {
				// Even an apparently unstarted admission is not replayed after restart.
				j.Status = "unknown"
				j.Reason = "unknown_outcome"
				j.Stage = ""
				for i, c := range j.Calls {
					if c.Outcome == "reserved" {
						c.Outcome = "unknown"
						j.Calls[i] = c
					}
				}
				u.db.Jobs[k] = j
				changed = true
			}
		}
		if recovered, e := u.recoverFree(); e != nil {
			return e
		} else if recovered {
			changed = true
		}
		if changed {
			if err := u.save(); err != nil {
				return err
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	m.unified = u
	success = true
	return nil
}
func validUnifiedJob(k string, j unifiedJob) bool {
	if !validUnifiedDiagnostics(j.Diagnostics) {
		return false
	}
	if !strings.Contains(k, "/") || len(k) > 180 || len(j.ID) != 32 || len(j.Identity) != 64 || j.ReserveMilliRub != UnifiedJobReserveMilliRub || len(j.Calls) > 4 {
		return false
	}
	if _, e := hex.DecodeString(j.ID); e != nil {
		return false
	}
	if _, e := hex.DecodeString(j.Identity); e != nil {
		return false
	}
	if _, e := time.Parse(time.DateOnly, j.Day); e != nil {
		return false
	}
	if !j.Owner && len(j.UserHash) != 64 {
		return false
	}
	switch j.Status {
	case "queued", "running", "known", "partial", "not_found", "failed", "unknown":
	default:
		return false
	}
	used, search, extract := 0, 0, 0
	for i, c := range j.Calls {
		if c.ID != fmt.Sprintf("%s/%d", j.ID, i+1) || c.TariffVersion != unifiedTariffVersion || c.ReservedAt.IsZero() || c.ReservedAt.UTC().Format(time.DateOnly) != j.Day {
			return false
		}
		switch c.Operation {
		case "direct_web":
			search++
			if c.ReservedMilliRub != 488 {
				return false
			}
		case "flash_extract":
			extract++
			if c.ReservedMilliRub != 1300 {
				return false
			}
		default:
			return false
		}
		switch c.Outcome {
		case "reserved", "observed", "rejected", "unknown":
		case "not_dispatched":
			if c.CompletedAt == nil || c.HTTPStatus != 0 || c.EstimatedMilliRub != nil {
				return false
			}
		default:
			return false
		}
		used += c.ReservedMilliRub
	}
	return used <= j.ReserveMilliRub && search <= 3 && extract <= 1
}
func (u *UnifiedResearch) save() error {
	raw, err := json.Marshal(u.db)
	if len(raw) > unifiedMaxJournalBytes {
		return errors.New("unified journal too large")
	}
	if err != nil {
		return err
	}
	dir := filepath.Dir(u.filename)
	f, err := os.CreateTemp(dir, ".unified-research-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, u.filename)
	}
	if err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
func (u *UnifiedResearch) persist() error {
	u.revision++
	if e := u.save(); e != nil {
		u.broken = true
		return e
	}
	return nil
}
func uuidUnified() (string, error) {
	var b [16]byte
	_, e := rand.Read(b[:])
	return hex.EncodeToString(b[:]), e
}
func hashUnified(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func targetFields(f map[string]houses.BuildingFact) []string {
	out := []string{}
	for _, k := range unifiedFields {
		v := f[k]
		if v.Confidence == "" || v.Confidence == "unknown" && !v.Conflict {
			out = append(out, k)
		}
	}
	return out
}
func fieldIn(fields []string, k string) bool {
	for _, f := range fields {
		if f == k {
			return true
		}
	}
	return false
}
func claimsOf(f map[string]houses.BuildingFact) map[string][]Fact {
	out := map[string][]Fact{}
	for k, v := range f {
		out[k] = append([]Fact(nil), v.Sources...)
	}
	return out
}
func mergeMissing(base map[string]houses.BuildingFact, claims map[string][]Fact) map[string]houses.BuildingFact {
	merged := claimsOf(base)
	missing := targetFields(base)
	for _, field := range missing {
		merged[field] = append(merged[field], claims[field]...)
	}
	for _, field := range houses.RegisterFieldNames {
		if base[field].Value == "" {
			merged[field] = append(merged[field], claims[field]...)
		}
	}
	// Never change nonempty/conflicting facts, including a legacy fact with no
	// source in the newer projection.
	out := houses.BuildBuildingFacts(merged)
	for k, v := range base {
		if !fieldIn(missing, k) {
			out[k] = v
		}
	}
	return out
}

type unifiedTarget struct {
	key, id, requestedID, identity, reason string
	req                                    ResearchRequest
	facts                                  map[string]houses.BuildingFact
}

func (m *Map) unifiedTarget(city, id string, legacy *houses.Index, purpose func(houses.House) *houses.Purpose) (unifiedTarget, bool) {
	if city == "" || !ValidCity(city) || !validID.MatchString(id) {
		return unifiedTarget{}, false
	}
	var t unifiedTarget
	t.requestedID = id
	if city == "spb" {
		var h houses.House
		var ok bool
		if legacy != nil {
			if prefixed, yes := strings.CutPrefix(id, "spb-legacy-"); yes {
				h, ok = legacy.ByID(prefixed)
			} else {
				h, ok = legacy.ByID(id)
			}
		}
		if !ok {
			if f, yes := m.Feature(city, id); yes && f.house != nil {
				h, ok = *f.house, true
			}
		}
		if !ok {
			// Do not start a paid job for an unlinked Petersburg contour that
			// might refer to an existing legacy house.
			if d, yes := m.Detail(city, id); yes {
				t.id = id
				t.key = city + "/" + id
				t.facts = d.BuildingFacts
				if t.facts == nil {
					t.facts = houses.BuildBuildingFacts(nil)
				}
				t.reason = "unidentified_building"
				return t, true
			}
			return t, false
		}
		t.id = h.ID()
		if purpose != nil {
			h.Purpose = purpose(h)
		} else {
			h.Purpose = h.KnownPurpose()
		}
		t.facts = houses.LegacyBuildingFacts(h)
		if h.Lat == nil || h.Lon == nil || legacy == nil {
			t.reason = "unidentified_building"
		} else {
			exact, yes := legacy.Find(h.Address)
			if !yes || exact.ID() != h.ID() {
				t.reason = "ambiguous_building"
			}
			t.req = ResearchRequest{City: city, ID: t.id, Name: h.Name, Address: h.Address, Lat: *h.Lat, Lon: *h.Lon, Scope: "building"}
			if houses.GenericBuildingLabel(t.req.Name) {
				t.req.Name = ""
			}
		}
	} else {
		d, ok := m.EnrichedDetail(city, id)
		if !ok {
			return t, false
		}
		t.id = id
		t.facts = d.BuildingFacts
		req, reason := m.photoIdentity(d)
		if reason == "unsupported_locality" {
			req, reason = m.mytishchiIdentity(d)
		}
		t.reason = reason
		t.req = req
		// The approved Moscow catalogue may corroborate a physical point
		// only where the full address itself (not merely a name/POI alias)
		// uniquely selects this exact immutable footprint.
		if city == "msk" && reason == "" && req.Locality == "" && m.metro[city] != nil {
			if f, ok := m.metro[city].lookup(req.Address); ok && f.ID == id {
				t.req.UnifiedContainsPoint = unifiedPhysicalPointMatcher(f)
				t.req.UnifiedAddressKnown = func(address string) bool {
					_, known := m.metro[city].lookup(address)
					return known
				}
			}
		}
		if reason == "photo_search_disabled" {
			t.reason = "unidentified_building"
		}
	}
	t.key = city + "/" + t.id
	if t.facts == nil {
		t.facts = houses.BuildBuildingFacts(nil)
	}
	if m.unifiedFreeClaims != nil {
		t.facts = mergeMissing(t.facts, m.unifiedFreeClaims(city, t.id))
	}
	if t.reason == "" {
		// Only a precise numbered address or a separately proved physical
		// building anchor may authorize paid document research.
		if !strings.ContainsAny(t.req.Address, "0123456789") {
			t.reason = "unidentified_building"
		}
		if t.req.RetrievalIdentity != nil && t.req.RetrievalIdentity.Scope != "building" {
			t.reason = "unidentified_building"
		}
	}
	t.req.PhotoOnly = false
	t.req.ExplicitPhoto = false
	t.req.PurposeOnly = false
	t.req.SkipPhoto = true
	t.req.Managed = true
	t.req.Accuracy = "strict"
	t.req.Scope = "building"
	// Hash the normalized admission identity, not provider input or account PII.
	t.req.UnifiedSourceURLs = entrySourceURLs(t.facts)
	t.identity = m.unifiedIdentity(city, t.id, t.req)
	if t.identity == "" {
		t.reason = "unidentified_building"
	}
	return t, true
}
func (u *UnifiedResearch) quotaLocked(user string, owner bool) UnifiedQuota {
	now := u.now().UTC()
	day := now.Format(time.DateOnly)
	mine, total, reserve := 0, 0, 0
	userHash := hashUnified(user)
	for _, j := range u.db.Jobs {
		if j.Day != day {
			continue
		}
		reserve += j.ReserveMilliRub
		if !j.Owner {
			total++
			if user != "" && j.UserHash == userHash {
				mine++
			}
		}
	}
	q := UnifiedQuota{DailyLimit: u.perUser, Remaining: max(0, u.perUser-mine), GlobalRemaining: max(0, u.global-total), Owner: owner, ResetAt: time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC), BudgetRemainingMilliRub: max(0, u.budgetFor(owner)-reserve)}
	return q
}

// A finished search of an older revision that left the year empty may be
// made once more, only by the owner's explicit button. Unknown outcomes are
// never replayed and opening a card never repeats a search.
func supersededUnifiedJob(t unifiedTarget, j unifiedJob, owner bool) bool {
	return owner && j.Identity == t.identity && j.Revision < unifiedSearchRevision &&
		(j.Status == "not_found" || j.Status == "partial") && fieldIn(targetFields(mergeMissing(t.facts, j.Claims)), "years")
}
func (u *UnifiedResearch) viewLocked(t unifiedTarget, user string, owner bool) (out UnifiedDetail) {
	if f, ok := u.db.Free[t.key]; ok && f.Identity == t.identity {
		t.facts = mergeMissing(t.facts, f.Claims)
	}
	j, searched := u.db.Jobs[t.key]
	if searched && supersededUnifiedJob(t, j, owner) {
		t.facts = mergeMissing(t.facts, j.Claims)
		searched = false
	}
	out = UnifiedDetail{City: strings.SplitN(t.key, "/", 2)[0], ID: t.id, RequestedID: t.requestedID, Status: "not_tried", MissingFields: targetFields(t.facts), FoundFields: []string{}, BuildingFacts: t.facts, Quota: u.quotaLocked(user, owner)}
	defer u.decorateEntry(t, user, owner, &out)
	if searched {
		if u.broken && (j.Status == "queued" || j.Status == "running") {
			out.Status = "unknown"
			out.Reason = "storage_unavailable"
			return out
		}
		if t.identity != j.Identity {
			out.Status = "unknown"
			out.Reason = "identity_changed"
			return out
		}
		out.Status = j.Status
		out.Stage = j.Stage
		out.Reason = j.Reason
		out.JobID = j.ID
		// At is persisted by the worker upon completion; never infer a date
		// from queued/running/failed/uncertain or free-only data.
		if !j.At.IsZero() && (j.Status == "known" || j.Status == "partial" || j.Status == "not_found") {
			out.SearchedAt = &j.At
		}
		if owner {
			out.Diagnostics = j.Diagnostics
		}
		out.BuildingFacts = mergeMissing(t.facts, j.Claims)
		out.MissingFields = targetFields(out.BuildingFacts)
		for _, field := range j.Missing {
			if !fieldIn(out.MissingFields, field) && len(j.Claims[field]) > 0 {
				out.FoundFields = append(out.FoundFields, field)
			}
		}
		return out
	}
	if len(out.MissingFields) == 0 {
		out.Status = "known"
		out.Reason = "all_known"
		return out
	}
	switch {
	case t.reason != "":
		out.Reason = t.reason
	case u.broken:
		out.Reason = "storage_unavailable"
	case !u.enabled || u.provider == nil:
		out.Reason = "disabled"
	case user != "" && u.paidReady != nil && !u.paidReady():
		out.Reason = "storage_unavailable"
	case out.Quota.BudgetRemainingMilliRub < UnifiedJobReserveMilliRub:
		out.Reason = "budget_exhausted"
	case !owner && (out.Quota.Remaining == 0 || out.Quota.GlobalRemaining == 0):
		out.Reason = "quota_exhausted"
	default:
		out.SearchAvailable = true
		if user == "" {
			out.Reason = "auth_required"
		}
	}
	return out
}
func (m *Map) UnifiedRead(city, id, user string, owner bool, legacy *houses.Index, purpose func(houses.House) *houses.Purpose) (UnifiedDetail, bool) {
	t, ok := m.unifiedTarget(city, id, legacy, purpose)
	if !ok {
		return UnifiedDetail{}, false
	}
	if m.unified == nil {
		return UnifiedDetail{City: city, ID: t.id, RequestedID: t.requestedID, Status: "not_tried", Reason: "disabled", FreeStatus: "unavailable", AutoStatus: "disabled", AutoImageStatus: "disabled", EntryReason: "storage_unavailable", Quota: UnifiedQuota{Owner: owner}, MissingFields: targetFields(t.facts), FoundFields: []string{}, BuildingFacts: t.facts}, true
	}
	u := m.unified
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.viewLocked(t, user, owner), true
}
func (m *Map) UnifiedStart(city, id, user string, owner bool, legacy *houses.Index, purpose func(houses.House) *houses.Purpose) (UnifiedDetail, int, error) {
	if user != "" && m.unified != nil && m.unified.freeProvider != nil {
		t, ok := m.unifiedTarget(city, id, legacy, purpose)
		if ok {
			u := m.unified
			u.mu.Lock()
			_, hasPaid := u.db.Jobs[t.key]
			f, hasFree := u.db.Free[t.key]
			u.mu.Unlock()
			if !hasPaid && (!hasFree || f.Status == "running") {
				return m.unifiedEntry(city, id, user, owner, legacy, purpose, nil, true, 0)
			}

		}
	}
	return m.unifiedStart(city, id, user, owner, legacy, purpose, false, nil, 0)
}
func (m *Map) unifiedStart(city, id, user string, owner bool, legacy *houses.Index, purpose func(houses.House) *houses.Purpose, automatic bool, after entryAfter, intent uint64) (UnifiedDetail, int, error) {
	t, ok := m.unifiedTarget(city, id, legacy, purpose)
	if !ok {
		return UnifiedDetail{}, 404, nil
	}
	u := m.unified
	if u == nil {
		d, _ := m.UnifiedRead(city, id, user, owner, legacy, purpose)
		return d, 409, nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	d := u.viewLocked(t, user, owner)
	if user == "" {
		d.SearchAvailable = false
		d.Reason = "auth_required"
		return d, 401, nil
	}
	if automatic {
		f, ok := u.db.Free[t.key]
		if _, searched := u.db.Jobs[t.key]; searched || !owner || !ok || f.Identity != t.identity || (f.Status != "not_found" && f.Status != "unsupported") || u.autoGuard == nil || !fieldIn(d.MissingFields, "years") {
			d.SearchAvailable = false
			d.Reason = "automatic_not_allowed"
			return d, 409, nil
		}
	}
	if !d.SearchAvailable {
		switch d.Status {
		case "queued", "running":
			return d, 202, nil
		case "known", "partial", "not_found", "failed", "unknown":
			return d, 200, nil
		}
		switch d.Reason {
		case "budget_exhausted", "quota_exhausted":
			return d, 429, nil
		default:
			return d, 409, nil
		}
	}
	if len(u.db.Jobs) >= unifiedMaxRecords {
		d.SearchAvailable = false
		d.Reason = "storage_unavailable"
		return d, 503, nil
	}
	select {
	case u.slots <- struct{}{}:
	default:
		d.Reason = "busy"
		return d, 429, nil
	}
	jobID, err := uuidUnified()
	if err != nil {
		<-u.slots
		return d, 503, err
	}
	if automatic {
		if e := u.autoGuard.ReserveIntent(city, t.id, "facts", aiauto.JobMilliRub, intent); e != nil {
			<-u.slots
			d.EntryReason = "automatic_budget_unavailable"
			return d, 409, nil
		}
	}
	j := unifiedJob{Revision: unifiedSearchRevision, Automatic: automatic, At: u.now().UTC(), ID: jobID, Identity: t.identity, Day: u.now().UTC().Format(time.DateOnly), UserHash: hashUnified(user), Owner: owner, ReserveMilliRub: UnifiedJobReserveMilliRub, Status: "queued", Stage: "identify", Missing: append([]string(nil), d.MissingFields...), Calls: []UnifiedCall{}}
	if old, ok := u.db.Jobs[t.key]; ok {
		// Keep the money ledger of the earlier search; its facts move on.
		j.Claims, old.Claims = old.Claims, nil
		u.db.Jobs[t.key+"#"+old.ID[:8]] = old
	}
	u.db.Jobs[t.key] = j
	if err = u.persist(); err != nil {
		if automatic {
			_ = u.autoGuard.Finish(city, t.id, "facts", "unknown")
		}
		<-u.slots
		return d, 503, err
	}
	t.req.UnifiedFields = append([]string(nil), j.Missing...)
	d = u.viewLocked(t, user, owner)
	u.workers.Add(1)
	go u.run(t, j.ID, func() (unifiedTarget, bool) { return m.unifiedTarget(city, id, legacy, purpose) }, automatic, after)
	return d, 202, nil
}
func (u *UnifiedResearch) stage(key, id, stage string) error {
	switch stage {
	case "identify", "free_sources", "searching_web", "reading_sources", "extracting", "checking_sources", "saving":
	default:
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.broken {
		return errors.New("unified storage unavailable")
	}
	j := u.db.Jobs[key]
	if j.ID != id {
		return errors.New("unified job changed")
	}
	j.Status = "running"
	j.Stage = stage
	u.db.Jobs[key] = j
	return u.persist()
}
func (u *UnifiedResearch) run(t unifiedTarget, id string, refresh func() (unifiedTarget, bool), automatic bool, after entryAfter) {
	autoOutcome := "unknown"
	defer func() {
		<-u.slots
		defer u.workers.Done()
		if automatic {
			if e := u.autoGuard.Finish(t.req.City, t.id, "facts", autoOutcome); e != nil {
				return
			}
			if autoOutcome == "completed" && after != nil && u.ctx.Err() == nil {
				after()
			}
		}
	}()

	mode := "manual"
	if automatic {
		mode = "auto"
	}
	trace := u.beginTrace(t, mode, id)
	t.req.Trace = trace
	traceStatus, traceClaims, traceErr := "failed", map[string][]Fact(nil), error(nil)
	// Registered after the slot release above, so it runs before it; the
	// journal lock is already free then.
	defer func() { finishUnifiedTrace(trace, traceStatus, traceClaims, traceErr) }()
	if u.stage(t.key, id, "free_sources") != nil {
		return
	}
	ctx, cancel := context.WithTimeout(u.ctx, 2*time.Minute)
	defer cancel()
	ctx = context.WithValue(ctx, unifiedMeterKey{}, unifiedMeterContext{u, t.key, id})
	var claims map[string][]Fact
	var result ResearchResult
	var err error
	if fresh, ok := refresh(); !ok || fresh.identity != t.identity || fresh.reason != "" {
		err = errors.New("building identity changed")
	} else {
		t.facts = fresh.facts
		missing := targetFields(t.facts)
		var needed []string
		for _, f := range t.req.UnifiedFields {
			for _, v := range missing {
				if f == v {
					needed = append(needed, f)
					break
				}
			}
		}
		t.req.UnifiedFields = needed
		if len(needed) > 0 {
			result, err = u.provider(ctx, t.req, func(stage string) {
				trace.Stage(stage)
				if u.stage(t.key, id, stage) != nil {
					cancel()
				}
			})
		}
	}
	if err == nil {
		claims = map[string][]Fact{}
		for _, field := range t.req.UnifiedFields {
			for _, v := range result.Claims[field] {
				v = v.WithProvenance(false)
				claims[field] = append(claims[field], v)
			}
			if v, ok := result.Facts[field]; ok {
				v = v.WithProvenance(false)
				claims[field] = append(claims[field], v)
			}
		}
		claims = houses.MergeBuildingClaims(claims)
	}
	traceErr = err
	if err == nil {
		trace.Stage("saving") // a failed search keeps the step it failed at
	}
	if u.stage(t.key, id, "saving") != nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.broken {
		return
	}
	j := u.db.Jobs[t.key]
	if j.ID != id {
		return
	}
	j.Stage = ""
	j.At = u.now().UTC()
	j.Diagnostics = result.UnifiedDiagnostics
	unknown := false
	for _, c := range j.Calls {
		if c.Outcome == "reserved" || c.Outcome == "unknown" {
			unknown = true
		}
	}
	switch {
	case unknown:
		j.Status = "unknown"
		j.Reason = "unknown_outcome"
	case err != nil:
		j.Status = "failed"
		j.Reason = "research_failed"
	default:
		merged := map[string][]Fact{}
		for field, facts := range j.Claims {
			merged[field] = facts
		}
		for field, facts := range claims {
			merged[field] = facts
		}
		j.Claims = merged
		facts := mergeMissing(t.facts, merged)
		missing := targetFields(facts)
		if len(missing) == 0 {
			j.Status = "known"
		} else if len(missing) < len(j.Missing) {
			j.Status = "partial"
		} else {
			j.Status = "not_found"
		}
	}
	u.db.Jobs[t.key] = j
	if e := u.persist(); e != nil {
		j.Status = "unknown"
		j.Reason = "storage_unavailable"
		j.Claims = nil
		u.db.Jobs[t.key] = j
		return
	}
	traceStatus, traceClaims = j.Status, claims
	if j.Status == "unknown" {
		autoOutcome = "unknown"
	} else if j.Status == "failed" {
		autoOutcome = "failed"
	} else {
		autoOutcome = "completed"
	}
	for _, c := range j.Calls {
		if c.Outcome == "unknown" || c.Outcome == "reserved" {
			autoOutcome = "unknown"
			break
		}
		if c.Outcome != "observed" {
			autoOutcome = "failed"
		}
	}
}

type unifiedMeterKey struct{}
type unifiedMeterContext struct {
	u       *UnifiedResearch
	key, id string
}
type UnifiedCallOutcome struct {
	HTTPStatus                int
	Unknown                   bool
	NotDispatched             bool
	InputTokens, OutputTokens *int
}

// ReserveUnifiedProviderCall is a no-op for legacy operations. The new job
// passes a private context to its paid adapter. Reservation is committed and
// fsynced before transport dispatch, not just before higher level processing.
func ReserveUnifiedProviderCall(ctx context.Context, operation string, price int) (func(UnifiedCallOutcome) error, error) {
	met, ok := ctx.Value(unifiedMeterKey{}).(unifiedMeterContext)
	if !ok {
		return func(UnifiedCallOutcome) error { return nil }, nil
	}
	u := met.u
	u.mu.Lock()
	defer u.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if u.broken {
		return nil, errors.New("unified storage unavailable")
	}
	j, ok := u.db.Jobs[met.key]
	if !ok || j.ID != met.id || j.Status != "running" || j.Day != u.now().UTC().Format(time.DateOnly) {
		return nil, errors.New("unified reservation unavailable")
	}
	if j.Automatic && operation != "direct_web" {
		return nil, aiauto.ErrDenied
	}
	if j.Automatic && (u.autoGuard == nil || !u.autoGuard.CanDispatch(strings.SplitN(met.key, "/", 2)[0], strings.SplitN(met.key, "/", 2)[1], "facts")) {
		return nil, aiauto.ErrDenied
	}
	if (operation != "direct_web" || price != 488) && (operation != "flash_extract" || price != 1300) {
		return nil, errors.New("unapproved unified provider operation")
	}
	total, n := 0, 0
	for _, c := range j.Calls {
		total += c.ReservedMilliRub
		if c.Operation == operation {
			n++
		}
		if c.Outcome == "unknown" || c.Outcome == "reserved" || c.Outcome == "not_dispatched" || j.Automatic && c.Outcome != "observed" {
			return nil, errors.New("previous provider outcome unavailable")
		}
	}
	if total+price > j.ReserveMilliRub || operation == "direct_web" && n >= 3 || operation == "flash_extract" && n >= 1 {
		return nil, errors.New("unified job budget exhausted")
	}
	now := u.now().UTC()
	callID := fmt.Sprintf("%s/%d", j.ID, len(j.Calls)+1)
	j.Calls = append(j.Calls, UnifiedCall{ID: callID, Operation: operation, ReservedMilliRub: price, TariffVersion: unifiedTariffVersion, ReservedAt: now, Outcome: "reserved"})
	u.db.Jobs[met.key] = j
	if err := u.persist(); err != nil {
		return nil, err
	}
	return func(o UnifiedCallOutcome) error {
		u.mu.Lock()
		defer u.mu.Unlock()
		j := u.db.Jobs[met.key]
		if j.ID != met.id || u.broken {
			return errors.New("unified storage unavailable")
		}
		i := len(j.Calls) - 1
		if i < 0 || j.Calls[i].ID != callID || j.Calls[i].Outcome != "reserved" {
			return errors.New("unified call changed")
		}
		c := j.Calls[i]
		now := u.now().UTC()
		c.CompletedAt = &now
		if o.HTTPStatus >= 100 && o.HTTPStatus <= 599 {
			c.HTTPStatus = o.HTTPStatus
		}
		if o.NotDispatched {
			// The common expense journal refused the dispatch. Keep the
			// independent job reserve, but do not claim an HTTP call.
			c.Outcome = "not_dispatched"
			c.HTTPStatus = 0
		} else if o.Unknown || c.HTTPStatus == 0 {
			c.Outcome = "unknown"
		} else if c.HTTPStatus != http.StatusOK {
			c.Outcome = "rejected"
		} else {
			c.Outcome = "observed"
		}
		// Estimates are never billed totals; absent counters remain unknown.
		if operation == "direct_web" && c.Outcome == "observed" {
			v := 488
			c.EstimatedMilliRub = &v
		}
		if c.Outcome != "not_dispatched" && operation == "flash_extract" && o.InputTokens != nil && o.OutputTokens != nil && *o.InputTokens >= 0 && *o.InputTokens <= 10000 && *o.OutputTokens >= 0 && *o.OutputTokens <= 1500 {
			c.InputTokens = o.InputTokens
			c.OutputTokens = o.OutputTokens
			v := (*o.InputTokens + 2**o.OutputTokens + 9) / 10
			c.EstimatedMilliRub = &v
		} else if operation == "flash_extract" && c.Outcome == "observed" {
			c.Outcome = "unknown"
		}
		j.Calls[i] = c
		u.db.Jobs[met.key] = j
		if e := u.persist(); e != nil {
			return e
		}
		if c.Outcome == "unknown" {
			return errors.New("unified provider outcome unknown")
		}
		return nil
	}, nil
}

// UnifiedJobID correlates the common paid dispatch journal with this durable
// admission, without exposing account identity or provider inputs.
func UnifiedJobID(ctx context.Context) string {
	if met, ok := ctx.Value(unifiedMeterKey{}).(unifiedMeterContext); ok {
		return met.id
	}
	return ""
}

// UnifiedAutomaticContext identifies a durable auto-only admission.
func UnifiedAutomaticContext(ctx context.Context) bool {
	met, ok := ctx.Value(unifiedMeterKey{}).(unifiedMeterContext)
	if !ok {
		return false
	}
	met.u.mu.Lock()
	defer met.u.mu.Unlock()
	j, ok := met.u.db.Jobs[met.key]
	return ok && j.ID == met.id && j.Automatic
}
func UnifiedProviderContext(ctx context.Context) bool {
	_, ok := ctx.Value(unifiedMeterKey{}).(unifiedMeterContext)
	return ok
}

// Bind persisted findings to the exact physical footprint where one is
// used. A replaced or changed map contour cannot inherit paid claims.
func (m *Map) unifiedIdentity(city, id string, req ResearchRequest) string {
	raw := fmt.Sprintf("%s/%s\x00%s\x00%s\x00%f\x00%f", city, id, req.Name, req.Address, req.Lat, req.Lon)
	if city != "spb" {
		if f, ok := m.Feature(city, id); ok {
			coords := f.Geometry.Coordinates
			if f.bytes > 0 {
				idx := m.indexes[city]
				if idx == nil || idx.geometry == nil || f.bytes > diskMaxFeature {
					return ""
				}
				coords = make([]byte, f.bytes)
				if _, e := idx.geometry.ReadAt(coords, f.offset); e != nil {
					return ""
				}
			}
			raw += "\x00" + f.Properties.SourceURL + "\x00" + f.Geometry.Type + "\x00" + hashUnified(string(coords))
		} else {
			return ""
		}
	}
	return hashUnified(raw)
}
func (m *Map) unifiedProject(city, id, identity string, base map[string]houses.BuildingFact) map[string]houses.BuildingFact {
	if m.unifiedFreeClaims != nil {
		base = mergeMissing(base, m.unifiedFreeClaims(city, id))
	}
	if u := m.unified; u != nil && identity != "" {
		u.mu.Lock()
		j, ok := u.db.Jobs[city+"/"+id]
		f, free := u.db.Free[city+"/"+id]
		u.mu.Unlock()
		if free && f.Identity == identity && len(f.Claims) > 0 {
			base = mergeMissing(base, f.Claims)
		}
		if ok && j.Identity == identity && len(j.Claims) > 0 {
			base = mergeMissing(base, j.Claims)
		}
	}
	return base
}

// Canonical field projection only; preserve the old SPb raw data and API
// shapes. The separate unified endpoint supplies the job state.
func (m *Map) ProjectUnifiedLegacy(h houses.House) houses.House {
	if m.unified == nil && m.unifiedFreeClaims == nil {
		return h
	}
	if h.BuildingFacts == nil {
		h.BuildingFacts = houses.LegacyBuildingFacts(h)
	}
	req := ResearchRequest{City: "spb", ID: h.ID(), Name: h.Name, Address: h.Address, Scope: "building"}
	if houses.GenericBuildingLabel(req.Name) {
		req.Name = ""
	}
	if h.Lat != nil && h.Lon != nil {
		req.Lat = *h.Lat
		req.Lon = *h.Lon
	}
	h.BuildingFacts = m.unifiedProject("spb", h.ID(), m.unifiedIdentity("spb", h.ID(), req), h.BuildingFacts)
	return h
}
func (m *Map) unifiedFeed(city string) (uint64, map[string]time.Time) {
	u := m.unified
	if u == nil {
		return 0, nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	out := map[string]time.Time{}
	for k, f := range u.db.Free {
		if id, ok := strings.CutPrefix(k, city+"/"); ok && len(f.Claims) > 0 {
			out[id] = f.At
		}
	}
	for k, j := range u.db.Jobs {
		if id, ok := strings.CutPrefix(k, city+"/"); ok && len(j.Claims) > 0 {
			out[id] = j.At
		}
	}
	return u.revision, out
}

// UnifiedJobTrace is an owner-only read of an exact existing admission, with
// bounded diagnostic counts and the per-job guard journal. It contains no
// account hash, public building address, source path, query or prompt.
type UnifiedJobTrace struct {
	JobID               string              `json:"job_id"`
	Day                 string              `json:"day"`
	Status              string              `json:"status"`
	JobReservedMilliRub int                 `json:"job_reserved_milli_rub"`
	Calls               []UnifiedCall       `json:"calls"`
	Diagnostics         *UnifiedDiagnostics `json:"diagnostics,omitempty"`
}

func (m *Map) UnifiedJobTrace(id string) (UnifiedJobTrace, bool) {
	if m.unified == nil || len(id) != 32 {
		return UnifiedJobTrace{}, false
	}
	if _, e := hex.DecodeString(id); e != nil {
		return UnifiedJobTrace{}, false
	}
	u := m.unified
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, j := range u.db.Jobs {
		if j.ID != id {
			continue
		}
		status := j.Status
		if u.broken && (status == "queued" || status == "running") {
			status = "unknown"
		}
		return UnifiedJobTrace{JobID: j.ID, Day: j.Day, Status: status, JobReservedMilliRub: j.ReserveMilliRub, Calls: append([]UnifiedCall{}, j.Calls...), Diagnostics: j.Diagnostics}, true
	}
	return UnifiedJobTrace{}, false
}

// UnifiedUsage is an owner-only projection. No account identity, source
// excerpts, provider prompts, query strings or provider responses are exposed.
type UnifiedUsage struct {
	Day                         string        `json:"day"`
	Enabled                     bool          `json:"enabled"`
	JobReservedMilliRub         int           `json:"job_reserved_milli_rub"`
	BudgetMilliRub              int           `json:"budget_milli_rub"`
	ObservedEstimatedMilliRub   int           `json:"observed_estimated_milli_rub"`
	UnknownCallExposureMilliRub int           `json:"unknown_call_exposure_milli_rub"`
	CallCount                   int           `json:"call_count"`
	Calls                       []UnifiedCall `json:"calls"`
}

func (m *Map) UnifiedUsage(day string, offset, limit int) (UnifiedUsage, bool) {
	u := m.unified
	if u == nil {
		return UnifiedUsage{}, false
	}
	if day == "" {
		day = u.now().UTC().Format(time.DateOnly)
	}
	if _, e := time.Parse(time.DateOnly, day); e != nil {
		return UnifiedUsage{}, false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	out := UnifiedUsage{Day: day, Enabled: u.enabled && !u.broken && (u.paidReady == nil || u.paidReady()), BudgetMilliRub: u.budgetFor(true), Calls: []UnifiedCall{}}
	var calls []UnifiedCall
	for _, j := range u.db.Jobs {
		if j.Day != day {
			continue
		}
		out.JobReservedMilliRub += j.ReserveMilliRub
		for _, c := range j.Calls {
			calls = append(calls, c)
			if c.EstimatedMilliRub != nil {
				out.ObservedEstimatedMilliRub += *c.EstimatedMilliRub
			}
			if c.Outcome != "not_dispatched" && (c.Outcome == "unknown" || c.Outcome == "reserved" || c.EstimatedMilliRub == nil) {
				out.UnknownCallExposureMilliRub += c.ReservedMilliRub
			}
		}
	}
	sort.Slice(calls, func(i, j int) bool {
		if calls[i].ReservedAt.Equal(calls[j].ReservedAt) {
			return calls[i].ID < calls[j].ID
		}
		return calls[i].ReservedAt.Before(calls[j].ReservedAt)
	})
	out.CallCount = len(calls)
	offset = min(max(0, offset), len(calls))
	limit = min(max(1, limit), 200)
	out.Calls = append(out.Calls, calls[offset:min(offset+limit, len(calls))]...)
	return out, true
}

func (u *UnifiedResearch) close() {
	u.closeOnce.Do(func() {
		u.mu.Lock()
		u.enabled = false
		u.cancel()
		u.mu.Unlock()
		u.workers.Wait()
		_ = u.lock.Close()
	})
}

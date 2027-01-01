package citymap

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/aiauto"
	"github.com/steria-team/steria/internal/houses"
)

const freeEntryDailyLimit = 200

// The owner's explicit search starts with the free check, so a lower number
// here would stop it before the owner's money ceiling does.
const freeEntryOwnerDailyLimit = 1000

func freeEntryLimit(owner bool) int {
	if owner {
		return freeEntryOwnerDailyLimit
	}
	return freeEntryDailyLimit
}

type unifiedFreeJob struct {
	Identity string            `json:"identity"`
	At       time.Time         `json:"at"`
	Day      string            `json:"day"`
	Status   string            `json:"status"`
	Stage    string            `json:"stage,omitempty"`
	Missing  []string          `json:"missing"`
	Claims   map[string][]Fact `json:"claims,omitempty"`
}

func (m *Map) SetUnifiedFreeProvider(p UnifiedProvider) { m.unifiedFreeProvider = p }
func (m *Map) SetAutoAIGuard(g *aiauto.Guard)           { m.unifiedAutoGuard = g }
func (m *Map) AutoAIGuard() *aiauto.Guard {
	if m == nil {
		return nil
	}
	return m.unifiedAutoGuard
}
func (u *UnifiedResearch) freeCount() int {
	day := u.now().UTC().Format(time.DateOnly)
	n := 0
	for _, r := range u.db.Free {
		if r.Day == day {
			n++
		}
	}
	return n
}
func (u *UnifiedResearch) validFree(k string, j unifiedFreeJob) bool {
	if !strings.Contains(k, "/") || len(k) > 180 || len(j.Identity) != 64 || j.At.IsZero() || len(j.Missing) > len(unifiedFields) {
		return false
	}
	if _, e := hex.DecodeString(j.Identity); e != nil {
		return false
	}
	if _, e := time.Parse(time.DateOnly, j.Day); e != nil {
		return false
	}
	switch j.Status {
	case "running", "known", "not_found", "unsupported", "failed", "unknown":
	default:
		return false
	}
	if j.Status != "known" && len(j.Claims) > 0 {
		return false
	}
	for field, values := range j.Claims {
		if !fieldIn(j.Missing, field) || !fieldIn(unifiedFields, field) || len(values) > 15 {
			return false
		}
	}
	return true
}
func (u *UnifiedResearch) recoverFree() (bool, error) {
	if u.db.Free == nil {
		u.db.Free = map[string]unifiedFreeJob{}
	}
	if len(u.db.Free) > unifiedMaxRecords {
		return false, errors.New("invalid free entry journal")
	}
	changed := false
	for k, j := range u.db.Free {
		if !u.validFree(k, j) {
			return false, errors.New("invalid free entry job")
		}
		if j.Status == "running" {
			j.Status = "unknown"
			j.Stage = ""
			u.db.Free[k] = j
			changed = true
		}
	}
	return changed, nil
}
func entrySourceURLs(facts map[string]houses.BuildingFact) []string {
	// Only existing server-side public provenance. Never accept URLs from
	// the entry request, construct search queries, or dereference arbitrary hosts.
	seen := map[string]bool{}
	var urls []string
	for _, field := range facts {
		for _, claim := range field.Sources {
			s := claim.Source.URL
			if strings.HasPrefix(s, "https://") && len(s) <= 2048 && !seen[s] {
				seen[s] = true
				urls = append(urls, s)
			}
		}
	}
	sort.Strings(urls)
	return urls[:min(len(urls), 12)]
}
func (u *UnifiedResearch) decorateEntry(t unifiedTarget, user string, owner bool, out *UnifiedDetail) {
	// Stable canonical evidence fingerprint before accuracy projection; no
	// stage, mode, polling timestamps, or provider invocation enters it.
	b, _ := json.Marshal(out.BuildingFacts)
	out.FactsRevision = hashUnified(string(b))[:32]
	out.FreeStatus = "not_tried"
	out.AutoStatus = "disabled"
	j, hasPaid := u.db.Jobs[t.key]
	f, hasFree := u.db.Free[t.key]
	if hasFree {
		if f.Identity != t.identity {
			out.FreeStatus = "unknown"
			out.EntryReason = "identity_changed"
			return
		}
		out.FreeStatus = f.Status
		out.EntryStage = f.Stage
		for _, field := range f.Missing {
			if len(f.Claims[field]) > 0 && !fieldIn(out.MissingFields, field) && !fieldIn(out.FoundFields, field) {
				out.FoundFields = append(out.FoundFields, field)
			}
		}
	}
	if owner && u.autoGuard != nil {
		out.AutoStatus = u.autoGuard.AttemptStatus(out.City, t.id, "facts")
		if j.Automatic && (j.Status == "running" || j.Status == "queued") {
			out.AutoStatus = "running"
		}
	}
	if t.reason != "" || t.identity == "" || u.broken {
		if !hasFree {
			out.FreeStatus = "unavailable"
		}
		out.EntryReason = t.reason
		if u.broken {
			out.EntryReason = "storage_unavailable"
		}
		return
	}
	if hasPaid {
		if !hasFree && j.Status == "known" {
			out.FreeStatus = "known"
		}
		out.EntryReason = "existing_paid_cache"
		return
	}
	if len(out.MissingFields) == 0 || !fieldIn(out.MissingFields, "years") {
		if !hasFree {
			out.FreeStatus = "known"
		}
		out.EntryReason = "cache_year"
		if len(out.MissingFields) == 0 {
			out.EntryReason = "cache_complete"
		}
		return
	}
	if !hasFree {
		if u.freeProvider == nil && len(t.req.UnifiedSourceURLs) > 0 {
			out.FreeStatus = "unavailable"
			out.EntryReason = "free_reader_unavailable"
			return
		}
		if len(u.db.Free) >= unifiedMaxRecords || u.freeCount() >= freeEntryLimit(owner) {
			out.EntryReason = "free_limit"
			return
		}
		out.FreeSearchAvailable = true
		out.EntryAvailable = true
		return
	}
	if (f.Status == "not_found" || f.Status == "unsupported") && owner && user != "" && out.SearchAvailable && u.autoGuard.Available(out.City, t.id, "facts", aiauto.JobMilliRub) {
		out.EntryAvailable = true
		return
	}
	out.EntryReason = "free_" + f.Status
}

type entryAfter func()

func (m *Map) UnifiedEntry(city, id, user string, owner bool, legacy *houses.Index, purpose func(houses.House) *houses.Purpose, after entryAfter, captured ...uint64) (UnifiedDetail, int, error) {
	var intent uint64
	if owner && user != "" {
		if len(captured) > 0 {
			intent = captured[0]
		} else {
			intent = m.AutoAIGuard().Intent()
		}
	}
	return m.unifiedEntry(city, id, user, owner, legacy, purpose, after, false, intent)
}
func (m *Map) unifiedEntry(city, id, user string, owner bool, legacy *houses.Index, purpose func(houses.House) *houses.Purpose, after entryAfter, manual bool, intent uint64) (UnifiedDetail, int, error) {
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
	d := u.viewLocked(t, user, owner)
	// Free entry remains available while paused, but no later setting toggle
	// can convert that earlier free-only action into paid authorization.
	allowAuto := !manual && owner && user != "" && u.autoGuard.IntentValid(intent)
	if !allowAuto {
		after = nil
		intent = 0
	} else if after != nil {
		next := after
		after = func() {
			if u.autoGuard.IntentValid(intent) {
				next()
			}
		}
	}
	// Only the genuine owner entry callback may progress to image work, and
	// only after the fact attempt is definitively terminal/cache complete.
	if j, exists := u.db.Jobs[t.key]; exists {
		active := j.Status == "queued" || j.Status == "running"
		allowed := j.Identity == t.identity && (j.Status == "known" || j.Status == "partial" || j.Status == "not_found")
		u.mu.Unlock()
		if allowed && owner && after != nil {
			after()
		}
		if active {
			return d, 202, nil
		}
		return d, 200, nil
	}
	if t.reason != "" || t.identity == "" || u.broken || u.ctx.Err() != nil {
		u.mu.Unlock()
		return d, 409, nil
	}
	if len(d.MissingFields) == 0 || !manual && !fieldIn(d.MissingFields, "years") {
		u.mu.Unlock()
		if owner && after != nil {
			after()
		}
		return d, 200, nil
	}
	if f, exists := u.db.Free[t.key]; exists {
		u.mu.Unlock()
		if f.Identity != t.identity {
			return d, 409, nil
		}
		if f.Status == "running" {
			return d, 202, nil
		}
		if f.Status == "not_found" || f.Status == "unsupported" {
			if manual {
				return m.unifiedStart(city, id, user, owner, legacy, purpose, false, nil, 0)
			}
			if allowAuto && d.EntryAvailable {
				started, code, e := m.unifiedStart(city, id, user, owner, legacy, purpose, true, after, intent)
				if code == 202 {
					return started, code, e
				}
				// No paid attempt admitted; image callback independently checks the
				// shared budget/eligibility, never forces a paid action.
				if e == nil && after != nil {
					after()
				}
				return started, code, e
			}
			if owner && after != nil {
				after()
			}
		} else if f.Status == "known" && owner && after != nil {
			after()
		}
		return d, 200, nil
	}
	if !d.FreeSearchAvailable && !(manual && len(d.MissingFields) > 0 && u.freeCount() < freeEntryLimit(owner) && len(u.db.Free) < unifiedMaxRecords && (u.freeProvider != nil || len(t.req.UnifiedSourceURLs) == 0)) {
		u.mu.Unlock()
		return d, 409, nil
	}
	select {
	case u.freeSlots <- struct{}{}:
	default:
		u.mu.Unlock()
		d.EntryReason = "free_busy"
		return d, 429, nil
	}
	f := unifiedFreeJob{Identity: t.identity, At: u.now().UTC(), Day: u.now().UTC().Format(time.DateOnly), Status: "running", Stage: "free_sources", Missing: append([]string{}, d.MissingFields...)}
	u.db.Free[t.key] = f
	if e := u.persist(); e != nil {
		<-u.freeSlots
		u.mu.Unlock()
		return d, 503, e
	}
	d = u.viewLocked(t, user, owner)
	u.workers.Add(1)
	u.mu.Unlock()
	go func() {
		defer u.workers.Done()
		status := u.runFree(t, f)
		<-u.freeSlots
		if u.ctx.Err() != nil {
			return
		}
		if status == "not_found" || status == "unsupported" {
			if manual {
				_, _, _ = m.unifiedStart(city, id, user, owner, legacy, purpose, false, nil, 0)
				return
			}
			if allowAuto && u.autoGuard.IntentValid(intent) {
				_, code, e := m.unifiedStart(city, id, user, owner, legacy, purpose, true, after, intent)
				if code == 202 || e != nil {
					return
				}
				if after != nil {
					after()
				}
			}
		} else if status == "known" && owner && after != nil {
			after()
		}
	}()
	return d, 202, nil
}
func (u *UnifiedResearch) runFree(t unifiedTarget, f unifiedFreeJob) string {
	result := ResearchResult{UnifiedFreeUnsupported: len(t.req.UnifiedSourceURLs) == 0}
	var err error
	t.req.UnifiedFields = append([]string{}, f.Missing...)
	var trace *TraceRecorder
	traceStatus, traceClaims := "failed", map[string][]Fact(nil)
	defer func() { finishUnifiedTrace(trace, traceStatus, traceClaims, err) }()
	if len(t.req.UnifiedSourceURLs) > 0 && u.freeProvider != nil {
		// A building without known sources has nothing to read, so nothing to log.
		trace = u.beginTrace(t, "free", "")
		t.req.Trace = trace
		ctx, cancel := context.WithTimeout(u.ctx, 45*time.Second)
		result, err = u.freeProvider(ctx, t.req, func(stage string) {
			if stage != "free_sources" && stage != "reading_sources" && stage != "checking_sources" {
				return
			}
			trace.Stage(stage)
			u.mu.Lock()
			defer u.mu.Unlock()
			j := u.db.Free[t.key]
			if j.Identity != f.Identity || u.broken {
				return
			}
			j.Stage = stage
			u.db.Free[t.key] = j
			if u.persist() != nil {
				cancel()
			}
		})
		cancel()
	}
	claims := map[string][]Fact{}
	if err == nil {
		for _, field := range f.Missing {
			for _, v := range result.Claims[field] {
				if !v.IsVerified() {
					v = v.WithProvenance(false)
					v.Evidence = "free_source_literal"
					if v.Precision == "" {
						v.Precision = "free_source_literal"
					}
				}
				claims[field] = append(claims[field], v)
			}
			if v, ok := result.Facts[field]; ok {
				if !v.IsVerified() {
					v = v.WithProvenance(false)
					v.Evidence = "free_source_literal"
					if v.Precision == "" {
						v.Precision = "free_source_literal"
					}
				}
				claims[field] = append(claims[field], v)
			}
		}
		claims = houses.MergeBuildingClaims(claims)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	j := u.db.Free[t.key]
	if u.broken || j.Identity != f.Identity || j.Status != "running" {
		return "unknown"
	}
	j.Stage = ""
	j.At = u.now().UTC()
	switch {
	case err != nil:
		j.Status = "failed"
	case u.ctx.Err() != nil:
		j.Status = "unknown"
	default:
		j.Claims = claims
		j.Status = "not_found"
		if result.UnifiedFreeUnsupported {
			j.Status = "unsupported"
		}
		// Conflicting accepted evidence is still a meaningful source-backed
		// discovery; never run a paid fallback just to hide a conflict.
		for _, field := range f.Missing {
			if len(claims[field]) > 0 {
				j.Status = "known"
				break
			}
		}
	}
	u.db.Free[t.key] = j
	if u.persist() != nil {
		return "unknown"
	}
	traceStatus, traceClaims = j.Status, j.Claims
	return j.Status
}

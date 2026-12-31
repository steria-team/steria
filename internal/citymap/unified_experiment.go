package citymap

import (
	"errors"
	"os"
	"strings"
	"time"
)

const unifiedExperimentEmptyLimit = 10
const unifiedExperimentMaxBudget = 90000 // explicit <=30 admitted jobs, existing daily cap still applies
const unifiedExperimentMaxSessions = 32

var ErrUnifiedExperimentUnavailable = errors.New("owner experiment unavailable")
var ErrUnifiedExperimentConflict = errors.New("experiment state does not permit another action")
var ErrUnifiedExperimentInvalid = errors.New("invalid explicit experiment action")

type UnifiedExperimentAttempt struct {
	JobID           string   `json:"job_id"`
	BuildingKey     string   `json:"building_key"`
	Outcome         string   `json:"outcome"`
	CandidateFields []string `json:"candidate_fields"`
	Review          string   `json:"review,omitempty"`
	ReviewedField   string   `json:"reviewed_field,omitempty"`
}
type UnifiedExperimentSession struct {
	ID               string                     `json:"id"`
	StartedAt        time.Time                  `json:"started_at"`
	Status           string                     `json:"status"`
	Reason           string                     `json:"reason,omitempty"`
	BudgetMilliRub   int                        `json:"budget_milli_rub"`
	ReservedMilliRub int                        `json:"reserved_milli_rub"`
	ConsecutiveEmpty int                        `json:"consecutive_empty"`
	Attempts         []UnifiedExperimentAttempt `json:"attempts"`
}
type UnifiedExperimentState struct {
	Enabled    bool                       `json:"enabled"`
	EmptyLimit int                        `json:"empty_limit"`
	Sessions   []UnifiedExperimentSession `json:"sessions"`
}

func unifiedExperimentEnabled() bool { return os.Getenv("MAP_OWNER_TEXT_EXPERIMENT_ENABLED") == "true" }
func (u *UnifiedResearch) experimentSession(id string) *UnifiedExperimentSession {
	for i := range u.db.Experiments {
		if u.db.Experiments[i].ID == id {
			return &u.db.Experiments[i]
		}
	}
	return nil
}
func (u *UnifiedResearch) experimentStateLocked() UnifiedExperimentState {
	out := UnifiedExperimentState{Enabled: unifiedExperimentEnabled() && !u.broken && u.enabled && u.provider != nil, EmptyLimit: unifiedExperimentEmptyLimit, Sessions: []UnifiedExperimentSession{}}
	for _, s := range u.db.Experiments {
		x := s
		x.Attempts = make([]UnifiedExperimentAttempt, len(s.Attempts))
		copy(x.Attempts, s.Attempts)
		for i := range x.Attempts {
			x.Attempts[i].CandidateFields = append([]string{}, s.Attempts[i].CandidateFields...)
		}
		out.Sessions = append(out.Sessions, x)
	}
	return out
}
func (m *Map) UnifiedExperimentStatus() (UnifiedExperimentState, error) {
	u := m.unified
	if u == nil {
		return UnifiedExperimentState{}, ErrUnifiedExperimentUnavailable
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.experimentStateLocked(), nil
}
func (m *Map) UnifiedExperimentBegin(budget int) (UnifiedExperimentState, error) {
	u := m.unified
	if u == nil {
		return UnifiedExperimentState{}, ErrUnifiedExperimentUnavailable
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if !unifiedExperimentEnabled() || u.broken || !u.enabled || u.provider == nil || u.paidReady != nil && !u.paidReady() {
		return u.experimentStateLocked(), ErrUnifiedExperimentUnavailable
	}
	if budget < UnifiedJobReserveMilliRub || budget > unifiedExperimentMaxBudget || budget%UnifiedJobReserveMilliRub != 0 {
		return u.experimentStateLocked(), ErrUnifiedExperimentInvalid
	}
	if len(u.db.Experiments) >= unifiedExperimentMaxSessions {
		return u.experimentStateLocked(), ErrUnifiedExperimentConflict
	}
	for _, s := range u.db.Experiments {
		if s.Status == "active" || s.Status == "awaiting_review" || len(s.Attempts) > 0 && s.Attempts[len(s.Attempts)-1].Outcome == "pending" {
			return u.experimentStateLocked(), ErrUnifiedExperimentConflict
		}
	}
	id, e := uuidUnified()
	if e != nil {
		return u.experimentStateLocked(), e
	}
	u.db.Experiments = append(u.db.Experiments, UnifiedExperimentSession{ID: id, StartedAt: u.now().UTC(), Status: "active", BudgetMilliRub: budget, Attempts: []UnifiedExperimentAttempt{}})
	if e = u.persist(); e != nil {
		return u.experimentStateLocked(), e
	}
	return u.experimentStateLocked(), nil
}
func (m *Map) UnifiedExperimentStop(id string) (UnifiedExperimentState, error) {
	u := m.unified
	if u == nil {
		return UnifiedExperimentState{}, ErrUnifiedExperimentUnavailable
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.experimentSession(id)
	if u.broken || s == nil {
		return u.experimentStateLocked(), ErrUnifiedExperimentUnavailable
	}
	if s.Status == "stopped" || s.Status == "halted" {
		return u.experimentStateLocked(), nil
	}
	s.Status = "stopped"
	s.Reason = "owner_stopped"
	if e := u.persist(); e != nil {
		return u.experimentStateLocked(), e
	}
	return u.experimentStateLocked(), nil
}
func (u *UnifiedResearch) mayExperimentAdmit(id, city string, owner bool) bool {
	if !owner || city != "msk" || !unifiedExperimentEnabled() {
		return false
	}
	s := u.experimentSession(id)
	if s == nil || s.Status != "active" || s.ConsecutiveEmpty >= unifiedExperimentEmptyLimit || s.ReservedMilliRub+UnifiedJobReserveMilliRub > s.BudgetMilliRub {
		return false
	}
	return len(s.Attempts) == 0 || s.Attempts[len(s.Attempts)-1].Outcome != "pending"
}
func (u *UnifiedResearch) experimentAdmission(sid, key, job string) {
	s := u.experimentSession(sid)
	s.ReservedMilliRub += UnifiedJobReserveMilliRub
	s.Attempts = append(s.Attempts, UnifiedExperimentAttempt{JobID: job, BuildingKey: key, Outcome: "pending", CandidateFields: []string{}})
}
func (s *UnifiedExperimentSession) empty() {
	s.ConsecutiveEmpty++
	if s.ConsecutiveEmpty >= unifiedExperimentEmptyLimit {
		s.Status = "stopped"
		s.Reason = "ten_consecutive_empty"
	}
}
func (u *UnifiedResearch) finishExperiment(j unifiedJob, key string, t unifiedTarget) {
	if j.ExperimentID == "" {
		return
	}
	s := u.experimentSession(j.ExperimentID)
	if s == nil || len(s.Attempts) == 0 {
		return
	} // validated binding before dispatch
	a := &s.Attempts[len(s.Attempts)-1]
	if a.JobID != j.ID || a.BuildingKey != key || a.Outcome != "pending" {
		s.Status = "halted"
		s.Reason = "binding_mismatch"
		return
	}
	failed := j.Status == "unknown" || j.Status == "failed"
	paid := false
	for _, c := range j.Calls {
		if c.Outcome == "observed" {
			paid = true
		}
		if c.Outcome != "observed" {
			failed = true
		}
	}
	stopped := s.Status == "stopped" || s.Status == "halted"
	if failed {
		a.Outcome = "failed_or_unknown"
		if !stopped {
			s.Status = "halted"
			s.Reason = "failure_or_unknown"
		}
		return
	}
	if !paid {
		a.Outcome = "no_paid_dispatch"
		return
	}
	f := mergeMissing(t.facts, j.Claims)
	for _, field := range j.Missing {
		v := f[field]
		if fieldIn(t.req.UnifiedFields, field) && len(j.Claims[field]) > 0 && v.Value != "" && !v.Conflict {
			a.CandidateFields = append(a.CandidateFields, field)
		}
	}
	if len(a.CandidateFields) == 0 {
		a.Outcome = "empty"
		if !stopped {
			s.empty()
		}
		return
	}
	a.Outcome = "candidate"
	if !stopped {
		s.Status = "awaiting_review"
	}
}
func (m *Map) UnifiedExperimentReview(id, job, decision, field, source string) (UnifiedExperimentState, error) {
	u := m.unified
	if u == nil {
		return UnifiedExperimentState{}, ErrUnifiedExperimentUnavailable
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.experimentSession(id)
	if s == nil || u.broken || s.Status != "awaiting_review" || len(s.Attempts) == 0 {
		return u.experimentStateLocked(), ErrUnifiedExperimentConflict
	}
	a := &s.Attempts[len(s.Attempts)-1]
	j, ok := u.db.Jobs[a.BuildingKey]
	if !ok || j.ID != job || a.JobID != job || j.ExperimentID != id || a.Outcome != "candidate" || a.Review != "" {
		return u.experimentStateLocked(), ErrUnifiedExperimentInvalid
	}
	if decision == "confirmed" {
		if !fieldIn(a.CandidateFields, field) || source == "" {
			return u.experimentStateLocked(), ErrUnifiedExperimentInvalid
		}
		found := false
		for _, claim := range j.Claims[field] {
			if claim.Source.URL == source && claim.Value != "" {
				found = true
				break
			}
		}
		if !found {
			return u.experimentStateLocked(), ErrUnifiedExperimentInvalid
		}
		a.ReviewedField = field
		s.ConsecutiveEmpty = 0
		s.Status = "active"
	} else if decision == "rejected" && field == "" && source == "" {
		s.Status = "active"
		s.empty()
	} else {
		return u.experimentStateLocked(), ErrUnifiedExperimentInvalid
	}
	a.Review = decision
	if e := u.persist(); e != nil {
		return u.experimentStateLocked(), e
	}
	return u.experimentStateLocked(), nil
}

// Verify historic sessions against their exact job bindings, then halt every
// unfinished session on restart. No automatic replay or restart resets streak.
func (u *UnifiedResearch) recoverExperiments() (bool, error) {
	if len(u.db.Experiments) > unifiedExperimentMaxSessions {
		return false, ErrUnifiedExperimentInvalid
	}
	seen := map[string]bool{}
	jobs := map[string]bool{}
	changed := false
	for i := range u.db.Experiments {
		s := &u.db.Experiments[i]
		if len(s.ID) != 32 || seen[s.ID] || s.StartedAt.IsZero() || s.BudgetMilliRub < UnifiedJobReserveMilliRub || s.BudgetMilliRub > unifiedExperimentMaxBudget || s.BudgetMilliRub%UnifiedJobReserveMilliRub != 0 || s.ReservedMilliRub != len(s.Attempts)*UnifiedJobReserveMilliRub || s.ReservedMilliRub > s.BudgetMilliRub || s.ConsecutiveEmpty < 0 || s.ConsecutiveEmpty > unifiedExperimentEmptyLimit {
			return false, ErrUnifiedExperimentInvalid
		}
		seen[s.ID] = true
		switch s.Status {
		case "active", "awaiting_review", "stopped", "halted":
		default:
			return false, ErrUnifiedExperimentInvalid
		}
		for k := range s.Attempts {
			a := &s.Attempts[k]
			j, ok := u.db.Jobs[a.BuildingKey]
			if !ok || j.ID != a.JobID || j.ExperimentID != s.ID || !j.Owner || !strings.HasPrefix(a.BuildingKey, "msk/") || jobs[j.ID] {
				return false, ErrUnifiedExperimentInvalid
			}
			jobs[j.ID] = true
			switch a.Outcome {
			case "pending":
				if k != len(s.Attempts)-1 || j.Status != "unknown" {
					return false, ErrUnifiedExperimentInvalid
				}
				a.Outcome = "failed_or_unknown"
				changed = true
			case "empty", "candidate", "failed_or_unknown", "no_paid_dispatch":
			default:
				return false, ErrUnifiedExperimentInvalid
			}
			for _, field := range a.CandidateFields {
				if !fieldIn(j.Missing, field) || len(j.Claims[field]) == 0 {
					return false, ErrUnifiedExperimentInvalid
				}
			}
			if a.Review != "" && (a.Outcome != "candidate" || a.Review != "confirmed" && a.Review != "rejected") {
				return false, ErrUnifiedExperimentInvalid
			}
			if a.Review == "confirmed" && !fieldIn(a.CandidateFields, a.ReviewedField) {
				return false, ErrUnifiedExperimentInvalid
			}
		}
		if s.Status == "active" || s.Status == "awaiting_review" {
			s.Status = "halted"
			s.Reason = "restart_no_resume"
			changed = true
		}
	}
	for _, j := range u.db.Jobs {
		if j.ExperimentID != "" && !jobs[j.ID] {
			return false, ErrUnifiedExperimentInvalid
		}
	}
	return changed, nil
}

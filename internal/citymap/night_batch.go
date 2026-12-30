package citymap

import (
	"fmt"
	"time"
)

const nightBatchMax = 5

type NightBatchItem struct {
	City      string `json:"city"`
	FeatureID string `json:"feature_id"`
	Kind      string `json:"kind"`
	Status    string `json:"status,omitempty"`
	Reason    string `json:"reason,omitempty"`
}
type NightBatch struct {
	ID         string           `json:"id"`
	Status     string           `json:"status"`
	Reason     string           `json:"reason,omitempty"`
	Current    int              `json:"current"`
	Items      []NightBatchItem `json:"items"`
	StartedAt  time.Time        `json:"started_at"`
	FinishedAt time.Time        `json:"finished_at,omitzero"`
}

func (r *Research) batchBlocksLocked(batch string) bool {
	return r.db.NightBatch != nil && r.db.NightBatch.Status == "running" && r.db.NightBatch.ID != batch
}
func (m *Map) nightBatchReject(reason string, status int) (NightProgress, int, error) {
	out := m.NightProgress()
	out.RequestReason = reason
	return out, status, nil
}
func (m *Map) StartNightBatch(user string, owner bool, items []NightBatchItem) (NightProgress, int, error) {
	if user == "" {
		return NightProgress{}, 401, nil
	}
	if !owner {
		return NightProgress{}, 403, nil
	}
	r := m.research
	if r == nil {
		return m.nightBatchReject("night_disabled", 503)
	}
	if len(items) < 1 || len(items) > nightBatchMax {
		return m.nightBatchReject("night_invalid_batch", 400)
	}
	seen := map[string]bool{}
	for i, a := range items {
		if nightDrawingKind(a.Kind) || nightCost(a.Kind) == 0 || !nightAllowed(a.City, a.FeatureID, a.Kind) {
			return m.nightBatchReject("night_not_in_cohort", 400)
		}
		k := nightKey(a.City, a.FeatureID, a.Kind)
		if seen[k] {
			return m.nightBatchReject("night_duplicate_item", 400)
		}
		seen[k] = true
		items[i].Status = "pending"
		items[i].Reason = ""
	}
	r.mu.Lock()
	if r.batchBlocksLocked("") {
		r.mu.Unlock()
		return m.nightBatchReject("night_busy", 429)
	}
	// Validate the whole proposed batch against remaining budget and no
	// previously reserved item before accepting; reserve only as each starts.
	search, drawing, _ := r.nightTotalsLocked()
	for _, a := range items {
		if reason := r.nightCheckLocked(a.City, a.FeatureID, a.Kind); reason != "" {
			r.mu.Unlock()
			return m.nightBatchReject(reason, nightStatus(reason))
		}
		search += nightCost(a.Kind)
	}
	if search > nightSearchLimit || drawing > nightDrawingLimit {
		r.mu.Unlock()
		return m.nightBatchReject("night_budget", 429)
	}
	if !r.now().UTC().Add(120 * time.Second).Before(nightDeadline) {
		r.mu.Unlock()
		return m.nightBatchReject("night_deadline", 503)
	}
	old := r.db.NightBatch
	b := &NightBatch{ID: fmt.Sprintf("night-%d", r.now().UTC().UnixNano()), Status: "running", Items: append([]NightBatchItem(nil), items...), StartedAt: r.now().UTC()}
	r.db.NightBatch = b
	if err := r.save(); err != nil {
		r.db.NightBatch = old
		r.mu.Unlock()
		return m.NightProgress(), 500, err
	}
	id := b.ID
	r.mu.Unlock()
	go m.runNightBatch(id, user)
	return m.NightProgress(), 202, nil
}
func (r *Research) batchTerminalLocked(id, status, reason string) {
	b := r.db.NightBatch
	if b == nil || b.ID != id || b.Status != "running" {
		return
	}
	b.Status = status
	b.Reason = reason
	b.FinishedAt = r.now().UTC()
	if r.save() != nil {
		r.db.NightStoppedReason = "storage_failure"
	}
}
func (m *Map) runNightBatch(id, user string) {
	r := m.research
	for i := 0; ; i++ {
		r.mu.Lock()
		b := r.db.NightBatch
		if b == nil || b.ID != id || b.Status != "running" {
			r.mu.Unlock()
			return
		}
		if i >= len(b.Items) {
			r.batchTerminalLocked(id, "completed", "")
			r.mu.Unlock()
			return
		}
		if r.db.NightStoppedReason != "" || !r.now().UTC().Before(nightDeadline) {
			r.batchTerminalLocked(id, "stopped", "night_stopped_or_deadline")
			r.mu.Unlock()
			return
		}
		b.Current = i
		b.Items[i].Status = "starting"
		a := b.Items[i]
		if err := r.save(); err != nil {
			r.db.NightStoppedReason = "storage_failure"
			r.batchTerminalLocked(id, "stopped", "storage_failure")
			r.mu.Unlock()
			return
		}
		r.mu.Unlock()
		var d Detail
		var code int
		var err error
		if a.Kind == "photo" {
			d, code, err = m.startNightPhoto(a.City, a.FeatureID, user, true, id)
		} else {
			d, code, err = m.startNightResearch(a.City, a.FeatureID, user, true, a.Kind, id)
		}
		r.mu.Lock()
		b = r.db.NightBatch
		if err != nil || code != 202 && code != 200 {
			b.Items[i].Status = "stopped"
			b.Items[i].Reason = "night_start_rejected"
			if err != nil {
				r.db.NightStoppedReason = "storage_failure"
			}
			r.batchTerminalLocked(id, "stopped", "night_start_rejected")
			r.mu.Unlock()
			return
		}
		if code == 200 {
			// Exact identity rejection/search not applicable: no reservation,
			// no call, record a truthful skipped result rather than retrying.
			b.Items[i].Status = "skipped"
			if a.Kind == "photo" {
				b.Items[i].Reason = d.PhotoReason
			} else {
				b.Items[i].Reason = d.Reason
			}
			if err := r.save(); err != nil {
				r.db.NightStoppedReason = "storage_failure"
				r.batchTerminalLocked(id, "stopped", "storage_failure")
				r.mu.Unlock()
				return
			}
			r.mu.Unlock()
			continue
		}
		b.Items[i].Status = "running"
		if err := r.save(); err != nil {
			r.db.NightStoppedReason = "storage_failure"
			r.batchTerminalLocked(id, "stopped", "storage_failure")
			r.mu.Unlock()
			return
		}
		r.mu.Unlock()
		// Wait for this exact attempt, not the current feature status. The
		// worker owns its bounded deadline and never depends on the browser.
		k := nightKey(a.City, a.FeatureID, a.Kind)
		for {
			r.mu.Lock()
			b = r.db.NightBatch
			attempt, exists := r.db.NightAttempts[k]
			if !exists {
				r.db.NightStoppedReason = "interrupted_unknown"
				b.Items[i].Status = "interrupted_unknown"
				r.batchTerminalLocked(id, "stopped", "interrupted_unknown")
				r.mu.Unlock()
				return
			}
			if attempt.Status != "reserved" && len(r.slots) == 0 {
				b.Items[i].Status = attempt.Status
				b.Items[i].Reason = attempt.Reason
				if r.db.NightStoppedReason != "" || attempt.Status == "failed" || attempt.Status == "interrupted_unknown" {
					r.batchTerminalLocked(id, "stopped", "night_attempt_failed")
					r.mu.Unlock()
					return
				}
				if err := r.save(); err != nil {
					r.db.NightStoppedReason = "storage_failure"
					r.batchTerminalLocked(id, "stopped", "storage_failure")
					r.mu.Unlock()
					return
				}
				r.mu.Unlock()
				break
			}
			if !r.now().UTC().Before(nightDeadline) {
				// No next operation; the already reserved job retains its
				// maximum cost and own context cancellation.
				b.Items[i].Status = "stopped"
				b.Items[i].Reason = "night_deadline"
				r.batchTerminalLocked(id, "stopped", "night_deadline")
				r.mu.Unlock()
				return
			}
			r.mu.Unlock()
			time.Sleep(100 * time.Millisecond)
		}
	}
}

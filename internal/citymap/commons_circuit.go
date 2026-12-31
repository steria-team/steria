package citymap

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// CommonsCircuit is shared by all photo workers in one research service.
// A tiny private fsynced snapshot survives restart without touching the
// paid ledger. Healthy metadata requests are serialized; no retry sleeps.
type CommonsCircuit struct {
	mu            sync.Mutex
	slot          chan struct{}
	path          string
	now           func() time.Time
	state         commonsCircuitState
	storageFailed bool
	fresh         bool
}
type commonsCircuitState struct {
	Failures int       `json:"failures"`
	Until    time.Time `json:"until,omitzero"`
	Probing  bool      `json:"probing,omitempty"`
}

// OpenCommonsCircuit loads the durable gate without network requests.
func OpenCommonsCircuit(dir string, now func() time.Time) *CommonsCircuit {
	if now == nil {
		now = time.Now
	}
	c := &CommonsCircuit{path: filepath.Join(dir, "commons-circuit.json"), now: now, slot: make(chan struct{}, 1)}
	b, e := os.ReadFile(c.path)
	if errors.Is(e, os.ErrNotExist) {
		c.fresh = true
		return c
	}
	if e != nil || json.Unmarshal(b, &c.state) != nil || c.state.Failures < 0 || c.state.Failures > 6 || c.state.Failures == 0 && (!c.state.Until.IsZero() || c.state.Probing) || c.state.Failures > 0 && c.state.Until.IsZero() {
		c.storageFailed = true
		return c
	}
	if c.state.Probing {
		// A crashed half-open probe did not establish health. Never replay it.
		c.state.Probing = false
		later := now().UTC().Add(time.Minute)
		if c.state.Until.Before(later) {
			c.state.Until = later
		}
		if c.saveLocked() != nil {
			c.storageFailed = true
		}
	}
	return c
}

// On first deployment, a recent typed Commons failure already saved in the
// catalog is evidence that a free manual health check is needed, not evidence
// of a particular outage/cause. No provider calls are made on startup.
func (c *CommonsCircuit) seedRecent(records map[string]record) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.fresh || c.storageFailed {
		return
	}
	c.fresh = false
	now := c.now().UTC()
	var latest time.Time
	var retry time.Time
	for _, r := range records {
		switch r.PhotoFailureCode {
		case "commons_maxlag", "commons_rate_limited", "commons_unavailable", "commons_api_error", "commons_invalid_response", "commons_auth", "commons_redirect_denied":
		default:
			continue
		}
		if r.PhotoFailureAt.IsZero() || r.PhotoFailureAt.After(now) || now.Sub(r.PhotoFailureAt) > 24*time.Hour || !r.PhotoFailureAt.After(latest) {
			continue
		}
		latest = r.PhotoFailureAt
		retry = r.PhotoFailureRetryAt
	}
	if !latest.IsZero() {
		c.state.Failures = 1
		c.state.Until = latest.UTC().Add(10 * time.Minute)
		if retry.After(c.state.Until) {
			c.state.Until = retry.UTC()
		}
	}
	if c.saveLocked() != nil {
		c.storageFailed = true
	}
}

func (c *CommonsCircuit) saveLocked() error {
	raw, e := json.Marshal(c.state)
	if e != nil {
		return e
	}
	dir := filepath.Dir(c.path)
	f, e := os.CreateTemp(dir, ".commons-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(raw); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Rename(f.Name(), c.path); e != nil {
		return e
	}
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}

// Availability is a read-only admission hint, not a permit. A valid
// completed response (including zero matches) is the only health proof.
func (c *CommonsCircuit) Availability(manualFree bool) PhotoFailure {
	if c == nil {
		return PhotoFailure{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.availabilityLocked(manualFree)
}
func (c *CommonsCircuit) availabilityLocked(manualFree bool) PhotoFailure {
	if c.storageFailed {
		return PhotoFailure{Code: "commons_backoff", Detail: "storage"}
	}
	if c.state.Failures == 0 {
		return PhotoFailure{}
	}
	if c.state.Probing {
		return PhotoFailure{Code: "commons_backoff", Detail: "probe_busy"}
	}
	if c.now().UTC().Before(c.state.Until) {
		return PhotoFailure{Code: "commons_backoff", Detail: "circuit_open", RetryAt: c.state.Until}
	}
	if !manualFree {
		return PhotoFailure{Code: "commons_backoff", Detail: "manual_probe_required"}
	}
	return PhotoFailure{}
}

// Acquire gates one request. The returned closure must be called exactly
// once. confirmed is true only for a normal, validated Commons response;
// false permits a non-Commons protected operation to release without
// falsely declaring health. Caller context limits waiting; there is no retry.
func (c *CommonsCircuit) Acquire(ctx context.Context, manualFree bool) (func(PhotoFailure, bool) PhotoFailure, PhotoFailure) {
	passthrough := func(f PhotoFailure, _ bool) PhotoFailure { return f }
	if c == nil {
		return passthrough, PhotoFailure{}
	}
	if f := c.Availability(manualFree); f.Code != "" {
		return nil, f
	}
	select {
	case c.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, PhotoFailureFor(ctx.Err())
	}
	c.mu.Lock()
	if f := c.availabilityLocked(manualFree); f.Code != "" {
		c.mu.Unlock()
		<-c.slot
		return nil, f
	}
	if e := ctx.Err(); e != nil {
		c.mu.Unlock()
		<-c.slot
		return nil, PhotoFailureFor(e)
	}
	if c.state.Failures > 0 {
		c.state.Probing = true
		if e := c.saveLocked(); e != nil {
			c.storageFailed = true
			c.mu.Unlock()
			<-c.slot
			return nil, PhotoFailure{Code: "commons_backoff", Detail: "storage"}
		}
	}
	c.mu.Unlock()
	var once sync.Once
	var result PhotoFailure
	return func(f PhotoFailure, confirmed bool) PhotoFailure {
		once.Do(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			defer func() { <-c.slot }()
			result = c.finishLocked(f, confirmed)
		})
		return result
	}, PhotoFailure{}
}

func (c *CommonsCircuit) finishLocked(f PhotoFailure, confirmed bool) PhotoFailure {
	f = sanitizePhotoFailure(f)
	if confirmed && f.Code == "" {
		if c.state.Failures != 0 {
			c.state = commonsCircuitState{}
			if e := c.saveLocked(); e != nil {
				c.storageFailed = true
			}
		}
		return f
	}
	transient := false
	switch f.Code {
	case "commons_maxlag", "commons_rate_limited", "commons_unavailable", "commons_api_error", "commons_invalid_response", "commons_auth", "commons_redirect_denied", "photo_network", "photo_timeout":
		transient = true
	}
	if f.SearchOnly() {
		transient = false
	}
	if !f.RetryAt.IsZero() && f.RetryAt.After(c.now().UTC()) {
		transient = true
	}
	if transient || c.state.Probing {
		// Even deterministic request errors/cancellation cannot prove a half-open
		// provider healthy. A known invalid request on a healthy provider is a
		// per-request failure and does not open a global outage.
		if c.state.Failures < 6 {
			c.state.Failures++
		}
		c.state.Probing = false
		delay := time.Minute * time.Duration(1<<(c.state.Failures-1))
		if delay > 30*time.Minute {
			delay = 30 * time.Minute
		}
		until := c.now().UTC().Add(delay)
		if f.RetryAt.After(until) {
			until = f.RetryAt
		}
		if c.state.Until.After(until) {
			until = c.state.Until
		}
		c.state.Until = until
		if e := c.saveLocked(); e != nil {
			c.storageFailed = true
		}
		if f.Code != "" {
			f.RetryAt = until
		}
	}
	return f
}

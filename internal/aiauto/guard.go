// Package aiauto controls conservative, shared card-open reservations. It is
// separate from (and never replaces) the mandatory per-HTTP AI expense ledger.
package aiauto

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
	_ "time/tzdata"
)

const LimitMilliRub = 200000
const JobMilliRub = 3000
const maximumRecords = 50000
const maximumBytes = 16 << 20

var ErrUnavailable = errors.New("automatic card AI unavailable")
var ErrDenied = errors.New("automatic card AI not allowed")
var validID = regexp.MustCompile("^[A-Za-z0-9:_-]{1,120}$")
var moscow, _ = time.LoadLocation("Europe/Moscow")

type Attempt struct {
	City             string     `json:"city"`
	BuildingID       string     `json:"building_id"`
	Kind             string     `json:"kind"`
	Day              string     `json:"day"`
	ReservedMilliRub int        `json:"reserved_milli_rub"`
	Status           string     `json:"status"`
	At               time.Time  `json:"at"`
	FinishedAt       *time.Time `json:"finished_at,omitempty"`
}
type journal struct {
	Version  int                `json:"version"`
	Enabled  bool               `json:"enabled"`
	Halted   bool               `json:"halted"`
	Reason   string             `json:"reason,omitempty"`
	Attempts map[string]Attempt `json:"attempts"`
}
type State struct {
	OwnerEnabled            bool   `json:"owner_enabled"`
	Enabled                 bool   `json:"enabled"`
	Configured              bool   `json:"configured"`
	Day                     string `json:"day"`
	LimitMilliRub           int    `json:"limit_milli_rub"`
	ReservedMilliRub        int    `json:"reserved_milli_rub"`
	RemainingMilliRub       int    `json:"remaining_milli_rub"`
	UnknownExposureMilliRub int    `json:"unknown_exposure_milli_rub"`
	ActualMilliRub          *int   `json:"actual_milli_rub"`
	Halted                  bool   `json:"halted"`
	Reason                  string `json:"reason,omitempty"`
	FactsCount              int    `json:"facts_count"`
	ImageCount              int    `json:"image_count"`
}
type Guard struct {
	mu          sync.Mutex
	path        string
	lock        *os.File
	db          journal
	configured  bool
	initial     bool
	broken      bool
	now         func() time.Time
	intentEpoch uint64
	activeEpoch map[string]uint64
}

func Open(dir string, configured bool, initial ...bool) (*Guard, error) {
	if dir == "" || moscow == nil {
		return nil, ErrUnavailable
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	var raw [8]byte
	if _, e := rand.Read(raw[:]); e != nil {
		return nil, e
	}
	epoch := binary.LittleEndian.Uint64(raw[:])
	if epoch == 0 {
		return nil, ErrUnavailable
	}
	return &Guard{path: filepath.Join(dir, "card-auto-budget-v1.json"), configured: configured, initial: configured && len(initial) > 0 && initial[0], now: time.Now, intentEpoch: epoch, activeEpoch: map[string]uint64{}}, nil
}
func key(city, id, kind string) string { return city + "/" + id + "/" + kind }
func valid(city, id, kind string, cost int) bool {
	if !validID.MatchString(id) || cost != JobMilliRub || kind != "facts" && kind != "image" {
		return false
	}
	switch city {
	case "spb", "samui", "msk", "bangkok", "nyc":
		return true
	}
	return false
}
func (g *Guard) day() string { return g.now().In(moscow).Format(time.DateOnly) }
func (g *Guard) ready() error {
	if g.broken {
		return ErrUnavailable
	}
	if g.lock != nil {
		return nil
	}
	l, e := openLock(g.path + ".lock")
	if e != nil {
		return ErrUnavailable
	}
	d := journal{Version: 1, Enabled: g.initial, Attempts: map[string]Attempt{}}
	seed := false
	f, e := os.Open(g.path)
	if e == nil {
		b, x := io.ReadAll(io.LimitReader(f, maximumBytes+1))
		f.Close()
		if x != nil || len(b) > maximumBytes || json.Unmarshal(b, &d) != nil {
			l.Close()
			g.broken = true
			return ErrUnavailable
		}
	} else if !os.IsNotExist(e) {
		l.Close()
		return ErrUnavailable
	} else if g.initial {
		seed = true
	}
	if d.Version != 1 || d.Attempts == nil || len(d.Attempts) > maximumRecords {
		l.Close()
		g.broken = true
		return ErrUnavailable
	}
	changed := seed
	sums := map[string]int{}
	for k, a := range d.Attempts {
		_, dayErr := time.Parse(time.DateOnly, a.Day)
		if !valid(a.City, a.BuildingID, a.Kind, a.ReservedMilliRub) || k != key(a.City, a.BuildingID, a.Kind) || dayErr != nil || a.At.IsZero() || a.At.In(moscow).Format(time.DateOnly) != a.Day {
			l.Close()
			g.broken = true
			return ErrUnavailable
		}
		sums[a.Day] += a.ReservedMilliRub
		if sums[a.Day] > LimitMilliRub {
			l.Close()
			g.broken = true
			return ErrUnavailable
		}
		switch a.Status {
		case "reserved":
			if a.FinishedAt != nil {
				l.Close()
				g.broken = true
				return ErrUnavailable
			}
			a.Status = "unknown"
			now := g.now().UTC()
			a.FinishedAt = &now
			d.Attempts[k] = a
			d.Halted = true
			d.Reason = "interrupted_unknown"
			changed = true
		case "completed", "failed", "unknown":
			if a.FinishedAt == nil || a.FinishedAt.Before(a.At) {
				l.Close()
				g.broken = true
				return ErrUnavailable
			}
		default:
			l.Close()
			g.broken = true
			return ErrUnavailable
		}
	}
	g.lock = l
	g.db = d
	if changed {
		if e = g.save(); e != nil {
			g.broken = true
			return ErrUnavailable
		}
	}
	return nil
}
func (g *Guard) save() error {
	b, e := json.Marshal(g.db)
	if e != nil || len(b) > maximumBytes {
		return ErrUnavailable
	}
	d := filepath.Dir(g.path)
	f, e := os.CreateTemp(d, ".card-auto-")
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
	if e = os.Rename(tmp, g.path); e != nil {
		return e
	}
	dir, e := os.Open(d)
	if e != nil {
		return e
	}
	defer dir.Close()
	return dir.Sync()
}
func (g *Guard) state() State {
	out := State{OwnerEnabled: g.db.Enabled, Enabled: g.configured && g.db.Enabled && !g.broken && !g.db.Halted, Configured: g.configured, Day: g.day(), LimitMilliRub: LimitMilliRub, Halted: g.db.Halted || g.broken, Reason: g.db.Reason}
	if g.broken {
		out.Reason = "storage_unavailable"
	}
	for _, a := range g.db.Attempts {
		if a.Day != out.Day {
			continue
		}
		out.ReservedMilliRub += a.ReservedMilliRub
		if a.Status == "unknown" || a.Status == "reserved" {
			out.UnknownExposureMilliRub += a.ReservedMilliRub
		}
		if a.Kind == "facts" {
			out.FactsCount++
		} else {
			out.ImageCount++
		}
	}
	out.RemainingMilliRub = max(0, LimitMilliRub-out.ReservedMilliRub)
	return out
}
func (g *Guard) Status() (State, error) {
	if g == nil {
		return State{}, ErrUnavailable
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if e := g.ready(); e != nil {
		return State{}, e
	}
	return g.state(), nil
}

// Configure enables only the owner's explicit approval and only when the
// operator has enabled the fixed 200 RUB cap. A halt requires an explicit
// acknowledgment; it does not erase past reservations or permit retries.
func (g *Guard) Configure(enabled, acknowledge bool) (State, error) {
	if g == nil {
		return State{}, ErrUnavailable
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if e := g.ready(); e != nil {
		return State{}, e
	}
	if enabled && !g.configured {
		return g.state(), ErrDenied
	}
	if acknowledge {
		for _, a := range g.db.Attempts {
			if a.Status == "reserved" {
				return g.state(), ErrDenied
			}
		}
		g.db.Halted = false
		g.db.Reason = ""
	}
	g.db.Enabled = enabled
	// Every explicit settings action invalidates unfinished entry continuations.
	g.intentEpoch++
	if g.intentEpoch == 0 {
		g.broken = true
		return State{}, ErrUnavailable
	}
	if e := g.save(); e != nil {
		g.broken = true
		return State{}, ErrUnavailable
	}
	return g.state(), nil
}
func (g *Guard) available(city, id, kind string, cost int) bool {
	if !valid(city, id, kind, cost) || !g.state().Enabled || len(g.db.Attempts) >= maximumRecords {
		return false
	}
	if _, exists := g.db.Attempts[key(city, id, kind)]; exists {
		return false
	}
	// Only one automatic admission in flight globally, across facts and image.
	// Prevent concurrent spending after a failure that has not settled yet.
	for _, a := range g.db.Attempts {
		if a.Status == "reserved" {
			return false
		}
	}
	return g.state().RemainingMilliRub >= cost
}
func (g *Guard) Available(city, id, kind string, cost int) bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ready() == nil && g.available(city, id, kind, cost)
}
func (g *Guard) AttemptStatus(city, id, kind string) string {
	if g == nil {
		return "disabled"
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if e := g.ready(); e != nil {
		return "unknown"
	}
	if a, ok := g.db.Attempts[key(city, id, kind)]; ok {
		return a.Status
	}
	if !g.state().Enabled {
		return "disabled"
	}
	return "not_tried"
}

// Intent captures only a currently enabled genuine owner-entry continuation.
// Process restart invalidates outstanding work; no callback is replayed.
func (g *Guard) Intent() uint64 {
	if g == nil {
		return 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ready() != nil || !g.state().Enabled {
		return 0
	}
	return g.intentEpoch
}
func (g *Guard) IntentValid(epoch uint64) bool {
	if g == nil || epoch == 0 {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ready() == nil && g.state().Enabled && epoch == g.intentEpoch
}

// Reserve is a direct internal reservation helper; entry workflows must use
// ReserveIntent to bind the original owner-open authorization atomically.
func (g *Guard) Reserve(city, id, kind string, cost int) error {
	if g == nil {
		return ErrUnavailable
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if e := g.ready(); e != nil {
		return e
	}
	return g.reserveIntent(city, id, kind, cost, g.intentEpoch)
}
func (g *Guard) ReserveIntent(city, id, kind string, cost int, epoch uint64) error {
	if g == nil {
		return ErrUnavailable
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if e := g.ready(); e != nil {
		return e
	}
	return g.reserveIntent(city, id, kind, cost, epoch)
}
func (g *Guard) reserveIntent(city, id, kind string, cost int, epoch uint64) error {
	if epoch == 0 || epoch != g.intentEpoch || !g.available(city, id, kind, cost) {
		return ErrDenied
	}
	k := key(city, id, kind)
	g.db.Attempts[k] = Attempt{City: city, BuildingID: id, Kind: kind, Day: g.day(), ReservedMilliRub: cost, Status: "reserved", At: g.now().UTC()}
	g.activeEpoch[k] = epoch
	if e := g.save(); e != nil {
		g.broken = true
		return ErrUnavailable
	}
	return nil
}
func (g *Guard) Finish(city, id, kind, status string) error {
	if g == nil {
		return ErrUnavailable
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if e := g.ready(); e != nil {
		return e
	}
	if !valid(city, id, kind, JobMilliRub) || (status != "completed" && status != "failed" && status != "unknown") {
		return ErrDenied
	}
	k := key(city, id, kind)
	a, ok := g.db.Attempts[k]
	if !ok {
		return ErrDenied
	}
	if a.Status == status {
		return nil
	}
	if a.Status != "reserved" {
		return ErrDenied
	}
	t := g.now().UTC()
	a.Status = status
	a.FinishedAt = &t
	g.db.Attempts[k] = a
	delete(g.activeEpoch, k)
	if status != "completed" {
		g.intentEpoch++
		if g.intentEpoch == 0 {
			g.broken = true
			return ErrUnavailable
		}
		g.db.Halted = true
		g.db.Reason = status
	}
	if e := g.save(); e != nil {
		g.broken = true
		return ErrUnavailable
	}
	return nil
}

// CanDispatch prevents an in-flight multi-call workflow dispatching another
// physical call after disabling/halting or crossing the Moscow budget day.
func (g *Guard) CanDispatch(city, id, kind string) bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ready() != nil || !g.state().Enabled {
		return false
	}
	a, ok := g.db.Attempts[key(city, id, kind)]
	return ok && a.Status == "reserved" && a.Day == g.day() && g.activeEpoch[key(city, id, kind)] == g.intentEpoch
}
func (g *Guard) Close() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.lock != nil {
		g.lock.Close()
		g.lock = nil
	}
	g.broken = true
}

package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

const mskPhotoExperimentMax = 5
const mskPhotoExperimentReserve = 1000 // milli-RUB per physical call, including unknowns
var ErrMskPhotoExperimentDisabled = errors.New("Moscow photo experiment disabled or invalid configuration")
var ErrMskPhotoExperimentDenied = errors.New("Moscow photo experiment target or variant not authorized")
var ErrMskPhotoExperimentUnavailable = errors.New("Moscow photo experiment journal unavailable")
var ErrMskPhotoExperimentLimit = errors.New("Moscow photo experiment reservation exhausted, duplicate or unknown")

type MskPhotoCandidate struct {
	CommonsTitle string `json:"commons_title,omitempty"`
	SourcePage   string `json:"source_page,omitempty"`
}
type MskPhotoAttempt struct {
	ID          string               `json:"id"`
	Variant     int                  `json:"variant"`
	At          time.Time            `json:"at"`
	State       string               `json:"state"`
	Candidates  []MskPhotoCandidate  `json:"unverified_candidates,omitempty"`
	Diagnostics *MskPhotoDiagnostics `json:"diagnostics,omitempty"`
}
type MskPhotoExperimentStatus struct {
	Version          int               `json:"version"`
	Enabled          bool              `json:"enabled"`
	AllowedIDs       []string          `json:"allowed_ids,omitempty"`
	MaxVariant       int               `json:"max_variant,omitempty"`
	ReservedMilliRub int               `json:"reserved_milli_rub"`
	MaxMilliRub      int               `json:"max_milli_rub"`
	Attempts         []MskPhotoAttempt `json:"attempts"`
}

type mskPhotoExperimentConfig struct {
	IDs        map[string]bool
	MaxVariant int
}

func mskPhotoConfig() (mskPhotoExperimentConfig, bool) {
	if os.Getenv("MAP_MSK_PHOTO_EXPERIMENT_ENABLED") != "true" {
		return mskPhotoExperimentConfig{}, false
	}
	c := mskPhotoExperimentConfig{IDs: map[string]bool{}, MaxVariant: 1}
	for _, id := range strings.Split(os.Getenv("MAP_MSK_PHOTO_EXPERIMENT_IDS"), ",") {
		if c.IDs[id] || citymap.MoscowPhotoDevAddress(id) == "" {
			return c, false
		}
		c.IDs[id] = true
	}
	if v := os.Getenv("MAP_MSK_PHOTO_EXPERIMENT_MAX_VARIANT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return c, false
		}
		c.MaxVariant = n
	}
	return c, len(c.IDs) > 0 && len(c.IDs) <= 5 && c.MaxVariant == 1
}

// Only explicitly recognized, public SOURCE PAGE paths are returned as
// discovery-only links; raw image/thumbnail URLs are never returned/fetched.
func mskPhotoSourcePage(raw string) string {
	if len(raw) > 1000 {
		return ""
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return ""
	}
	p := strings.ToLower(u.Path)
	if strings.Contains(p, "..") || strings.Contains(p, "\\") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		return ""
	}
	switch u.Host {
	case "mos.ru", "www.mos.ru":
		if !strings.HasPrefix(p, "/news/") && !strings.HasPrefix(p, "/city/projects/") {
			return ""
		}
	case "pastvu.com":
		n, e := strconv.ParseUint(strings.TrimPrefix(p, "/p/"), 10, 64)
		if !strings.HasPrefix(p, "/p/") || e != nil || n == 0 {
			return ""
		}
	case "photobuildings.com":
		n, e := strconv.ParseUint(strings.Trim(strings.TrimPrefix(p, "/object/"), "/"), 10, 64)
		if !strings.HasPrefix(p, "/object/") || e != nil || n == 0 {
			return ""
		}
	default:
		return ""
	}
	for _, x := range []string{".jpg", ".jpeg", ".png", ".webp", ".gif", ".svg", ".pdf", ".zip"} {
		if strings.HasSuffix(p, x) {
			return ""
		}
	}
	return u.String()
}
func mskPhotoCandidates(results []WebPhoto) []MskPhotoCandidate {
	out := []MskPhotoCandidate{}
	seen := map[MskPhotoCandidate]bool{}
	for _, r := range results[:min(20, len(results))] {
		title := yandexCommonsFileTitle(r.Page)
		if title == "" {
			title = yandexCommonsImageTitle(r.Image)
		}
		c := MskPhotoCandidate{CommonsTitle: title, SourcePage: mskPhotoSourcePage(r.Page)}
		if (c.CommonsTitle != "" || c.SourcePage != "") && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}
func mskPhotoQuery(address string, variant int) string {
	switch variant {
	case 1:
		return address + " Москва фасад"
	}
	return ""
}

func mskPhotoExperimentLoad(dir string) (MskPhotoExperimentStatus, error) {
	s := MskPhotoExperimentStatus{Version: 1, MaxMilliRub: mskPhotoExperimentMax * mskPhotoExperimentReserve, Attempts: []MskPhotoAttempt{}}
	p := filepath.Join(dir, "msk-photo-experiment-v1.ledger")
	b, e := os.ReadFile(p)
	if errors.Is(e, os.ErrNotExist) {
		return s, nil
	}
	if e != nil || len(b) > 256000 || json.Unmarshal(b, &s) != nil || s.Version != 1 || len(s.Attempts) > mskPhotoExperimentMax || s.ReservedMilliRub != len(s.Attempts)*mskPhotoExperimentReserve || s.MaxMilliRub != mskPhotoExperimentMax*mskPhotoExperimentReserve {
		return s, ErrMskPhotoExperimentUnavailable
	}
	ids := map[string]bool{}
	pairs := map[string]bool{}
	for i, a := range s.Attempts {
		key := fmt.Sprintf("%s/%d", a.ID, a.Variant)
		if a.Diagnostics != nil || citymap.MoscowPhotoDevAddress(a.ID) == "" || a.Variant != 1 || a.At.IsZero() || pairs[key] || (a.State != "reserved" && a.State != "complete_unverified" && a.State != "unknown") || (a.State != "complete_unverified" && (len(a.Candidates) > 0 || i != len(s.Attempts)-1)) || len(a.Candidates) > 20 {
			return s, ErrMskPhotoExperimentUnavailable
		}
		for _, c := range a.Candidates {
			if c.CommonsTitle != "" && !safeMskDirectTitle(c.CommonsTitle) || c.SourcePage != "" && mskPhotoSourcePage(c.SourcePage) != c.SourcePage {
				return s, ErrMskPhotoExperimentUnavailable
			}
		}
		pairs[key] = true
		ids[a.ID] = true
	}
	if len(ids) > 5 {
		return s, ErrMskPhotoExperimentUnavailable
	}
	return s, nil
}
func mskPhotoExperimentSave(dir string, s MskPhotoExperimentStatus) error {
	return mskPhotoExperimentSaveFile(dir, "msk-photo-experiment-v1.ledger", s)
}

func mskPhotoExperimentSaveFile(dir, filename string, s MskPhotoExperimentStatus) error {
	// Exclude runtime configuration; durable records are lifetime reservations.
	s.Enabled = false
	s.AllowedIDs = nil
	s.MaxVariant = 0
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".msk-photo-experiment-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if e = os.Rename(f.Name(), filepath.Join(dir, filename)); e != nil {
		return e
	}
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}

func mskPhotoExperimentRun(ctx context.Context, dir, id, address string, variant int, c mskPhotoExperimentConfig, ready func() bool, discover func(context.Context, string) ([]WebPhoto, error)) (MskPhotoExperimentStatus, error) {
	if !c.IDs[id] || address == "" || address != citymap.MoscowPhotoDevAddress(id) || variant != 1 || variant > c.MaxVariant {
		return MskPhotoExperimentStatus{}, ErrMskPhotoExperimentDenied
	}
	lock, e := lockAIExpenses(filepath.Join(dir, "msk-photo-experiment-v1.lock"))
	if e != nil {
		return MskPhotoExperimentStatus{}, ErrMskPhotoExperimentUnavailable
	}
	defer lock.Close()
	s, e := mskPhotoExperimentLoad(dir)
	if e != nil {
		return s, e
	}
	ids := map[string]bool{}
	for _, a := range s.Attempts {
		ids[a.ID] = true
		// Unknown result blocks the entire trial pending reconciliation. No retries.
		if a.State != "complete_unverified" || a.ID == id && a.Variant == variant {
			return s, ErrMskPhotoExperimentLimit
		}
	}
	if len(s.Attempts) >= mskPhotoExperimentMax || len(ids) >= 5 && !ids[id] {
		return s, ErrMskPhotoExperimentLimit
	}
	if !ready() {
		return s, ErrMskPhotoExperimentUnavailable
	}
	s.Attempts = append(s.Attempts, MskPhotoAttempt{ID: id, Variant: variant, At: time.Now().UTC(), State: "reserved"})
	s.ReservedMilliRub += mskPhotoExperimentReserve
	if e = mskPhotoExperimentSave(dir, s); e != nil {
		return s, ErrMskPhotoExperimentUnavailable
	}
	q := mskPhotoQuery(address, variant)
	callCtx, cancel := context.WithTimeout(withAIExpenseWorkflow(ctx, "msk_photo_experiment"), 10*time.Second)
	defer cancel()
	found, err := discover(callCtx, q)
	a := &s.Attempts[len(s.Attempts)-1]
	if err != nil {
		a.State = "unknown"
	} else {
		a.State = "complete_unverified"
		a.Candidates = mskPhotoCandidates(found)
	}
	if e = mskPhotoExperimentSave(dir, s); e != nil {
		return s, ErrMskPhotoExperimentUnavailable
	}
	return s, nil
}
func (s *Service) MskPhotoExperimentStatus() (MskPhotoExperimentStatus, error) {
	state, e := mskPhotoExperimentLoad(s.dir)
	if e != nil {
		return state, e
	}
	c, ok := mskPhotoConfig()
	state.Enabled = ok && s.AIExpenseReady()
	if ok {
		for _, id := range strings.Split(os.Getenv("MAP_MSK_PHOTO_EXPERIMENT_IDS"), ",") {
			state.AllowedIDs = append(state.AllowedIDs, id)
		}
		state.MaxVariant = c.MaxVariant
	}
	return state, nil
}
func (s *Service) MskPhotoExperiment(ctx context.Context, id, address string, variant int) (MskPhotoExperimentStatus, error) {
	c, ok := mskPhotoConfig()
	y, isYandex := s.studio.(*Yandex)
	if !ok || !isYandex || y == nil {
		return MskPhotoExperimentStatus{}, ErrMskPhotoExperimentDisabled
	}
	return mskPhotoExperimentRun(ctx, s.dir, id, address, variant, c, s.AIExpenseReady, y.FindPhotos)
}

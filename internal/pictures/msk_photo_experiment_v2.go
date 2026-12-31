package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

const mskPhotoV2Max = 4
const mskPhotoV2File = "msk-photo-experiment-v2.ledger"

type MskPhotoDiagnostics struct {
	ReturnedHits         int `json:"returned_hits"`
	InspectedHits        int `json:"inspected_hits"`
	RetainedCandidates   int `json:"retained_candidates"`
	DuplicateCandidates  int `json:"duplicate_candidates"`
	FilteredUnsafe       int `json:"filtered_unsafe"`
	FilteredHost         int `json:"filtered_host"`
	FilteredIdentityHint int `json:"filtered_identity_hint"`
	TruncatedHits        int `json:"truncated_hits"`
}

type mskPhotoV2Target struct {
	ID, query string
	aliases   []string
}

var mskPhotoV2Targets = []mskPhotoV2Target{
	{"msk-osm-way-39690142", `Москва "Казанский переулок 8" фасад здания`, []string{"казанский переулок", "казанский пер", "kazansky lane"}},
	{"msk-osm-way-503287431", `Москва "улица Малая Молчановка 7 строение 4" фасад здания`, []string{"малая молчановка", "malaya molchanovka"}},
	{"msk-osm-relation-15540951", `Москва "Глинищевский переулок 3" фасад здания`, []string{"глинищевский переулок", "глинищевский пер", "glinishchevsky lane"}},
	{"msk-osm-way-31793990", `Москва "Печатников переулок 18 строение 2" фасад здания`, []string{"печатников переулок", "печатников пер", "pechatnikov lane"}},
}

func mskPhotoV2TargetFor(id string) (mskPhotoV2Target, bool) {
	for _, t := range mskPhotoV2Targets {
		if t.ID == id {
			return t, true
		}
	}
	return mskPhotoV2Target{}, false
}

func mskPhotoV2Enabled() bool { return os.Getenv("MAP_MSK_PHOTO_EXPERIMENT_V2_ENABLED") == "true" }

// Reject only an explicit conflicting house number/typed part after one of
// the reviewed literal street phrases. Missing suffix, opaque titles and
// dates are inconclusive, not identity evidence. No accepted candidate is
// automatically a verified building photo.
func mskPhotoV2TitleConflict(t mskPhotoV2Target, title string) bool {
	expected, ok := parseMoscowAddress(citymap.MoscowPhotoDevAddress(t.ID))
	if !ok || title == "" {
		return false
	}
	words := strings.Fields(photoAddressText(mskPhotoTitle(title)))
	for _, alias := range t.aliases {
		a := strings.Fields(alias)
		for i := 0; i+len(a) < len(words); i++ {
			match := true
			for j, w := range a {
				if words[i+j] != w {
					match = false
					break
				}
			}
			if !match {
				continue
			}
			rest := words[i+len(a):]
			if len(rest) > 0 && (rest[0] == "улица" || rest[0] == "ул" || rest[0] == "street" || rest[0] == "st") {
				rest = rest[1:]
			}
			if len(rest) > 0 && (rest[0] == "дом" || rest[0] == "д") {
				rest = rest[1:]
			}
			if len(rest) == 0 || mskYear.MatchString(rest[0]) {
				continue
			}
			house, kind, part, n := mskHouseAt(rest)
			if n == 0 {
				continue
			}
			// Do not mistake filename dates for house numbers.
			if len(rest) > n {
				switch rest[n] {
				case "january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december", "января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря":
					continue
				}
			}
			if house != expected.house || kind != "" && expected.partType != "" && (kind != expected.partType || part != expected.part) {
				return true
			}
		}
	}
	return false
}

// Exclusive reason: clearly foreign HTTPS host versus malformed/missing or
// recognized host with invalid path. No discarded URL or thumbnail stored.
func mskPhotoV2ForeignHost(r WebPhoto) bool {
	foreign := false
	for _, raw := range []string{r.Page, r.Image} {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" || u.Opaque != "" {
			continue
		}
		switch u.Hostname() {
		case "commons.wikimedia.org", "upload.wikimedia.org", "thumb.wikimedia.org", "mos.ru", "www.mos.ru", "pastvu.com", "photobuildings.com":
			return false
		default:
			foreign = true
		}
	}
	return foreign
}
func mskPhotoV2Candidates(t mskPhotoV2Target, results []WebPhoto) ([]MskPhotoCandidate, *MskPhotoDiagnostics) {
	d := &MskPhotoDiagnostics{ReturnedHits: len(results), InspectedHits: min(20, len(results))}
	d.TruncatedHits = d.ReturnedHits - d.InspectedHits
	out := []MskPhotoCandidate{}
	seen := map[MskPhotoCandidate]bool{}
	for _, r := range results[:d.InspectedHits] {
		title := yandexCommonsFileTitle(r.Page)
		if title == "" {
			title = yandexCommonsImageTitle(r.Image)
		}
		c := MskPhotoCandidate{CommonsTitle: title, SourcePage: mskPhotoSourcePage(r.Page)}
		switch {
		case c.CommonsTitle == "" && c.SourcePage == "":
			if mskPhotoV2ForeignHost(r) {
				d.FilteredHost++
			} else {
				d.FilteredUnsafe++
			}
		case mskPhotoV2TitleConflict(t, c.CommonsTitle):
			d.FilteredIdentityHint++
		case seen[c]:
			d.DuplicateCandidates++
		default:
			seen[c] = true
			out = append(out, c)
			d.RetainedCandidates++
		}
	}
	return out, d
}
func (d *MskPhotoDiagnostics) valid(count int) bool {
	if d == nil || d.ReturnedHits < 0 || d.ReturnedHits > 100000 || d.InspectedHits != min(20, d.ReturnedHits) || d.TruncatedHits != d.ReturnedHits-d.InspectedHits || d.RetainedCandidates != count {
		return false
	}
	for _, x := range []int{d.DuplicateCandidates, d.FilteredUnsafe, d.FilteredHost, d.FilteredIdentityHint} {
		if x < 0 || x > 20 {
			return false
		}
	}
	return d.InspectedHits == count+d.DuplicateCandidates+d.FilteredUnsafe+d.FilteredHost+d.FilteredIdentityHint
}
func mskPhotoV1EntirelyTerminal(dir string) bool {
	v, e := mskPhotoExperimentLoad(dir)
	if e != nil || v.ReservedMilliRub != 5000 || len(v.Attempts) != 5 {
		return false
	}
	for _, a := range v.Attempts {
		if a.State != "complete_unverified" || a.Variant != 1 {
			return false
		}
	}
	return true
}
func mskPhotoV2Load(dir string) (MskPhotoExperimentStatus, error) {
	s := MskPhotoExperimentStatus{Version: 2, MaxMilliRub: mskPhotoV2Max * mskPhotoExperimentReserve, Attempts: []MskPhotoAttempt{}}
	b, e := os.ReadFile(filepath.Join(dir, mskPhotoV2File))
	if errors.Is(e, os.ErrNotExist) {
		return s, nil
	}
	if e != nil || len(b) > 256000 || json.Unmarshal(b, &s) != nil || s.Version != 2 || len(s.Attempts) > mskPhotoV2Max || s.ReservedMilliRub != len(s.Attempts)*mskPhotoExperimentReserve || s.MaxMilliRub != 4000 {
		return s, ErrMskPhotoExperimentUnavailable
	}
	seen := map[string]bool{}
	for i, a := range s.Attempts {
		t, ok := mskPhotoV2TargetFor(a.ID)
		if !ok || a.Variant != 2 || a.At.IsZero() || seen[a.ID] || len(a.Candidates) > 20 {
			return s, ErrMskPhotoExperimentUnavailable
		}
		switch a.State {
		case "complete_unverified":
			if !a.Diagnostics.valid(len(a.Candidates)) {
				return s, ErrMskPhotoExperimentUnavailable
			}
		case "reserved", "unknown":
			if i != len(s.Attempts)-1 || len(a.Candidates) > 0 || a.Diagnostics != nil {
				return s, ErrMskPhotoExperimentUnavailable
			}
		default:
			return s, ErrMskPhotoExperimentUnavailable
		}
		candidateSeen := map[MskPhotoCandidate]bool{}
		for _, c := range a.Candidates {
			if candidateSeen[c] || c.CommonsTitle == "" && c.SourcePage == "" || c.CommonsTitle != "" && (!safeMskDirectTitle(c.CommonsTitle) || mskPhotoV2TitleConflict(t, c.CommonsTitle)) || c.SourcePage != "" && mskPhotoSourcePage(c.SourcePage) != c.SourcePage {
				return s, ErrMskPhotoExperimentUnavailable
			}
			candidateSeen[c] = true
		}
		seen[a.ID] = true
	}
	return s, nil
}
func mskPhotoV2Run(ctx context.Context, dir, id, address string, variant int, ready func() bool, discover func(context.Context, string) ([]WebPhoto, error)) (MskPhotoExperimentStatus, error) {
	t, ok := mskPhotoV2TargetFor(id)
	if !ok || variant != 2 || address == "" || address != citymap.MoscowPhotoDevAddress(id) {
		return MskPhotoExperimentStatus{}, ErrMskPhotoExperimentDenied
	}
	lock, e := lockAIExpenses(filepath.Join(dir, "msk-photo-experiment-v2.lock"))
	if e != nil {
		return MskPhotoExperimentStatus{}, ErrMskPhotoExperimentUnavailable
	}
	defer lock.Close()
	s, e := mskPhotoV2Load(dir)
	if e != nil {
		return s, e
	}
	if !mskPhotoV1EntirelyTerminal(dir) {
		return s, ErrMskPhotoExperimentLimit
	}
	for _, a := range s.Attempts {
		if a.State != "complete_unverified" || a.ID == id {
			return s, ErrMskPhotoExperimentLimit
		}
	}
	if len(s.Attempts) >= mskPhotoV2Max {
		return s, ErrMskPhotoExperimentLimit
	}
	if !ready() {
		return s, ErrMskPhotoExperimentUnavailable
	}
	s.Attempts = append(s.Attempts, MskPhotoAttempt{ID: id, Variant: 2, At: time.Now().UTC(), State: "reserved"})
	s.ReservedMilliRub += mskPhotoExperimentReserve
	if e = mskPhotoExperimentSaveFile(dir, mskPhotoV2File, s); e != nil {
		return s, ErrMskPhotoExperimentUnavailable
	}
	callCtx, cancel := context.WithTimeout(withAIExpenseWorkflow(ctx, "msk_photo_experiment_v2"), 10*time.Second)
	defer cancel()
	found, err := discover(callCtx, t.query)
	a := &s.Attempts[len(s.Attempts)-1]
	if err != nil {
		a.State = "unknown"
	} else {
		a.Candidates, a.Diagnostics = mskPhotoV2Candidates(t, found)
		if !a.Diagnostics.valid(len(a.Candidates)) {
			a.State = "unknown"
			a.Candidates = nil
			a.Diagnostics = nil
		} else {
			a.State = "complete_unverified"
		}
	}
	if e = mskPhotoExperimentSaveFile(dir, mskPhotoV2File, s); e != nil {
		return s, ErrMskPhotoExperimentUnavailable
	}
	return s, nil
}
func (s *Service) MskPhotoExperimentV2Status() (MskPhotoExperimentStatus, error) {
	state, e := mskPhotoV2Load(s.dir)
	if e != nil {
		return state, e
	}
	if mskPhotoV2Enabled() {
		state.Enabled = mskPhotoV1EntirelyTerminal(s.dir) && s.AIExpenseReady()
		for _, t := range mskPhotoV2Targets {
			state.AllowedIDs = append(state.AllowedIDs, t.ID)
		}
		state.MaxVariant = 2
	}
	return state, nil
}
func (s *Service) MskPhotoExperimentV2(ctx context.Context, id, address string, variant int) (MskPhotoExperimentStatus, error) {
	y, ok := s.studio.(*Yandex)
	if !mskPhotoV2Enabled() || !ok || y == nil {
		return MskPhotoExperimentStatus{}, ErrMskPhotoExperimentDisabled
	}
	return mskPhotoV2Run(ctx, s.dir, id, address, variant, s.AIExpenseReady, y.FindPhotos)
}

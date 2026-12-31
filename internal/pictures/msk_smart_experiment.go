package pictures

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

const mskSmartReserve = 2000
const mskSmartMax = 8000
const mskSmartFile = "msk-smart-experiment-v1.ledger"
const mskSmartWorkflow = "msk_smart_experiment"
const mskSmartOperation = "smart_web_search"

var ErrMskSmartDisabled = errors.New("Moscow smart discovery experiment disabled")
var ErrMskSmartDenied = errors.New("Moscow smart discovery target not authorized")
var ErrMskSmartLimit = errors.New("Moscow smart discovery duplicate, unknown or exhausted")
var ErrMskSmartUnavailable = errors.New("Moscow smart discovery journal unavailable")

// Oracle URLs were independently obtained before this experiment. They are
// never supplied to the provider or fetched by this experiment. They do not
// establish architecture facts (in particular rank 19 has unresolved scope).
var mskSmartIDs = []string{
	"msk-osm-way-48287945", "msk-osm-way-51259124",
	"msk-osm-way-34319966", "msk-osm-way-40445939",
}
var mskSmartOracle = map[string][]string{
	mskSmartIDs[0]: {"https://www.mos.ru/upload/documents/files/8564/ZNPrilojenie.pdf", "https://www.mos.ru/upload/content/files/Prilojenie1pochva2022(05-09-227_21).pdf"},
	mskSmartIDs[1]: {"https://www.mos.ru/upload/documents/files/7865/AktGIKE.pdf"},
	mskSmartIDs[2]: {"https://www.mos.ru/upload/documents/files/6540/18092024_07-14-383_24_Lachinov_MM_Keskinov_AL.pdf", "https://www.mos.ru/upload/documents/files/5105/6_KP_2027-2029RazdelI.pdf"},
	mskSmartIDs[3]: {"https://www.mos.ru/upload/documents/files/6089/Voroncovopoled3str23(08112020).pdf"},
}

type MskSmartDiagnostics struct {
	ReturnedHits        int `json:"returned_hits"`
	ExactAddressClues   int `json:"exact_address_clues"`
	SnippetHits         int `json:"snippet_hits"`
	KnownSourceRank     int `json:"known_source_rank"`
	PDFHits             int `json:"pdf_hits"`
	OfficialPDFHits     int `json:"official_pdf_hits,omitempty"`
	ReviewedRouteHits   int `json:"reviewed_route_hits"`
	UnreviewedRouteHits int `json:"unreviewed_route_hits"`
	UnsafeHits          int `json:"unsafe_hits"`
}

func (d *MskSmartDiagnostics) valid() bool {
	if d == nil || d.ReturnedHits < 0 || d.ReturnedHits > 5 {
		return false
	}
	for _, n := range []int{d.ExactAddressClues, d.SnippetHits, d.KnownSourceRank, d.PDFHits, d.OfficialPDFHits, d.ReviewedRouteHits, d.UnreviewedRouteHits, d.UnsafeHits} {
		if n < 0 || n > d.ReturnedHits {
			return false
		}
	}
	return d.ExactAddressClues <= d.SnippetHits && d.OfficialPDFHits <= d.PDFHits && d.ReviewedRouteHits+d.UnreviewedRouteHits+d.UnsafeHits == d.ReturnedHits
}

type MskSmartAttempt struct {
	ID           string               `json:"id"`
	At           time.Time            `json:"at"`
	State        string               `json:"state"`
	ExperimentID string               `json:"experiment_id"`
	Diagnostics  *MskSmartDiagnostics `json:"diagnostics,omitempty"`
}
type MskSmartStatus struct {
	Version          int               `json:"version"`
	Enabled          bool              `json:"enabled"`
	AllowedIDs       []string          `json:"allowed_ids"`
	ReservedMilliRub int               `json:"reserved_milli_rub"`
	MaxMilliRub      int               `json:"max_milli_rub"`
	Attempts         []MskSmartAttempt `json:"attempts"`
}
type mskSmartContextKey struct{}

func mskSmartID(id string) string {
	h := sha256.Sum256([]byte(mskSmartWorkflow + "/v1/" + id))
	return hex.EncodeToString(h[:16])
}
func validMskSmartID(value string) bool {
	for _, id := range mskSmartIDs {
		if mskSmartID(id) == value {
			return true
		}
	}
	return false
}
func mskSmartContextID(ctx context.Context) string {
	v, _ := ctx.Value(mskSmartContextKey{}).(string)
	return v
}
func mskSmartCanonical(raw string) string {
	if len(raw) > 600 {
		return ""
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Host != "www.mos.ru" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Opaque != "" || strings.ContainsAny(u.Path, "\\\x00\n\r") || strings.Contains(u.Path, "..") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") || strings.Contains(strings.ToLower(u.EscapedPath()), "%5c") {
		return ""
	}
	// PDF viewer page fragment is not the document identity.
	return u.Scheme + "://" + u.Host + u.Path
}
func mskSmartKnown(id, raw string) bool {
	c := mskSmartCanonical(raw)
	if c == "" {
		return false
	}
	for _, u := range mskSmartOracle[id] {
		if c == mskSmartCanonical(u) {
			return true
		}
	}
	return false
}
func mskSmartMeasure(id string, raw []byte) (*MskSmartDiagnostics, error) {
	var envelope struct {
		Docs *[]struct {
			Num     int    `json:"Num"`
			URL     string `json:"FullUrl"`
			Context string `json:"info_context"`
		} `json:"docs"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Docs == nil || len(*envelope.Docs) > 5 {
		return nil, errProviderInvalidSchema
	}
	d := &MskSmartDiagnostics{ReturnedHits: len(*envelope.Docs)}
	address := citymap.MoscowSmartDevAddress(id)
	if address == "" {
		return nil, ErrMskSmartDenied
	}
	for i, doc := range *envelope.Docs {
		// Do not sort, and reject inconsistent rank metadata rather than invent rank.
		if doc.Num != 0 && doc.Num != i+1 || len(doc.Context) > 24000 {
			return nil, errProviderInvalidSchema
		}
		if mskSmartKnown(id, doc.URL) && d.KnownSourceRank == 0 {
			d.KnownSourceRank = i + 1
		}
		if strings.TrimSpace(doc.Context) != "" {
			d.SnippetHits++
		}
		// Discovery clue only, not proof of an exact building or any fact.
		// Test an individual provider fragment, not arbitrary concatenated passages.
		for _, fragment := range strings.Split(doc.Context, "\n") {
			if researchRussianAddressMatch(address, fragment) {
				d.ExactAddressClues++
				break
			}
		}
		if u, e := url.Parse(doc.URL); e == nil && u.Scheme == "https" && u.Hostname() != "" && !suspiciousSourceHost(u.Hostname()) && u.User == nil && u.Port() == "" && strings.HasSuffix(strings.ToLower(u.Path), ".pdf") {
			d.PDFHits++
		}
		u, ok := safeRetrievalURL(doc.URL)
		if !ok || restrictedDiscoveryHost(u.Hostname()) {
			d.UnsafeHits++
			continue
		}
		// Counts static route policy, not robots/page authorization. No origin fetch.
		if (u.Hostname() == "www.mos.ru" || u.Hostname() == "um.mos.ru" || u.Hostname() == "ru.wikipedia.org") && unifiedSourcePathAllowed(u) {
			d.ReviewedRouteHits++
		} else {
			d.UnreviewedRouteHits++
		}
	}
	if !d.valid() {
		return nil, errProviderInvalidSchema
	}
	return d, nil
}

func (y *Yandex) smartDiscovery(ctx context.Context, id string) (_ *MskSmartDiagnostics, err error) {
	address := citymap.MoscowSmartDevAddress(id)
	first, _, ok := researchRussianQueryAddress(address)
	if !ok || mskSmartContextID(ctx) != mskSmartID(id) || aiExpenseWorkflow(ctx) != mskSmartWorkflow || citymap.UnifiedProviderContext(ctx) {
		return nil, ErrMskSmartDenied
	}
	// Same first query and rank limit as the old ordinary building discovery;
	// only metadata opts in. No oracle URL, extra query, model or fallback.
	body := map[string]any{"query": map[string]any{"searchType": "SEARCH_TYPE_RU", "queryText": first + " Москва", "familyMode": "FAMILY_MODE_STRICT", "fixTypoMode": "FIX_TYPO_MODE_OFF"}, "groupSpec": map[string]any{"groupMode": "GROUP_MODE_DEEP", "groupsOnPage": "5", "docsInGroup": "1"}, "maxPassages": "3", "l10n": "LOCALIZATION_RU", "folderId": y.Folder, "responseFormat": "FORMAT_XML", "metadata": map[string]any{"fields": map[string]string{"x-genesis-info-context": "on"}}}
	b, e := json.Marshal(body)
	if e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, y.searchURL+"/web/search", bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Authorization", "Api-Key "+y.Key)
	req.Header.Set("Content-Type", "application/json")
	// Non-idempotent; don't permit HTTP transport to replay a body or redirect.
	req.GetBody = nil
	client := *y.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	release, e := y.acquireWebSearch(ctx)
	if e != nil {
		return nil, e
	}
	defer func() { release(err) }()
	ledger := y.expenseLedger()
	if ledger == nil {
		return nil, ErrAIExpenseUnavailable
	}
	finish, e := ledger.begin(ctx, aiExpenseSpec{operation: mskSmartOperation, reserved: expenseInt(mskSmartReserve)})
	if e != nil {
		return nil, e
	}
	res, e := client.Do(req)
	if e != nil {
		if me := finish(0, nil, true); me != nil {
			return nil, me
		}
		return nil, ErrAIExpenseUnknown
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, retrievalMaxSearchAnswer+1))
	incomplete := e != nil || len(raw) > retrievalMaxSearchAnswer
	if me := finish(res.StatusCode, raw, incomplete); me != nil {
		return nil, me
	}
	if incomplete {
		return nil, ErrAIExpenseUnknown
	}
	if res.StatusCode != http.StatusOK {
		return nil, &statusError{operation: "research", code: res.StatusCode, retryAfter: webRetryAfter(res.Header.Get("Retry-After"), time.Now())}
	}
	var reply struct{ RawData []byte }
	if json.Unmarshal(raw, &reply) != nil || len(reply.RawData) == 0 {
		return nil, errProviderInvalidSchema
	}
	return mskSmartMeasure(id, reply.RawData)
}

func mskSmartLoad(dir string) (MskSmartStatus, error) {
	return mskDiscoveryLoad(dir, mskSmartFile, 1, mskSmartMax, mskSmartReserve, mskSmartID)
}
func mskDiscoveryLoad(dir, file string, version, maxRub, reserve int, trialID func(string) string) (MskSmartStatus, error) {
	s := MskSmartStatus{Version: version, MaxMilliRub: maxRub, AllowedIDs: []string{}, Attempts: []MskSmartAttempt{}}
	b, e := os.ReadFile(filepath.Join(dir, file))
	if errors.Is(e, os.ErrNotExist) {
		return s, nil
	}
	if e != nil || len(b) > 16000 || json.Unmarshal(b, &s) != nil || s.Version != version || s.MaxMilliRub != maxRub || len(s.Attempts) > 4 || s.ReservedMilliRub != len(s.Attempts)*reserve || s.Enabled || len(s.AllowedIDs) != 0 || s.Attempts == nil {
		return s, ErrMskSmartUnavailable
	}
	seen := map[string]bool{}
	for i, a := range s.Attempts {
		if citymap.MoscowSmartDevAddress(a.ID) == "" || seen[a.ID] || a.At.IsZero() || a.ExperimentID != trialID(a.ID) {
			return s, ErrMskSmartUnavailable
		}
		seen[a.ID] = true
		switch a.State {
		case "complete_unverified":
			if !a.Diagnostics.valid() {
				return s, ErrMskSmartUnavailable
			}
		case "reserved", "unknown":
			if i != len(s.Attempts)-1 || a.Diagnostics != nil {
				return s, ErrMskSmartUnavailable
			}
		default:
			return s, ErrMskSmartUnavailable
		}
	}
	return s, nil
}
func mskSmartSave(dir string, s MskSmartStatus) error {
	return mskDiscoverySave(dir, mskSmartFile, s)
}
func mskDiscoverySave(dir, file string, s MskSmartStatus) error {
	s.Enabled = false
	s.AllowedIDs = []string{}
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".msk-smart-")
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
	if e = os.Rename(f.Name(), filepath.Join(dir, file)); e != nil {
		return e
	}
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func mskSmartCanStart(s MskSmartStatus) bool {
	if len(s.Attempts) >= 4 {
		return false
	}
	for _, a := range s.Attempts {
		if a.State != "complete_unverified" {
			return false
		}
	}
	return true
}
func mskSmartRun(ctx context.Context, dir, id, address string, ready func() bool, discover func(context.Context, string) (*MskSmartDiagnostics, error)) (MskSmartStatus, error) {
	if address == "" || address != citymap.MoscowSmartDevAddress(id) {
		return MskSmartStatus{}, ErrMskSmartDenied
	}
	lock, e := lockAIExpenses(filepath.Join(dir, "msk-smart-experiment-v1.lock"))
	if e != nil {
		return MskSmartStatus{}, ErrMskSmartUnavailable
	}
	defer lock.Close()
	s, e := mskSmartLoad(dir)
	if e != nil {
		return s, e
	}
	if !mskSmartCanStart(s) {
		return s, ErrMskSmartLimit
	}
	for _, a := range s.Attempts {
		if a.ID == id {
			return s, ErrMskSmartLimit
		}
	}
	if !ready() || ctx.Err() != nil {
		return s, ErrMskSmartUnavailable
	}
	s.Attempts = append(s.Attempts, MskSmartAttempt{ID: id, At: time.Now().UTC(), State: "reserved", ExperimentID: mskSmartID(id)})
	s.ReservedMilliRub += mskSmartReserve
	if e = mskSmartSave(dir, s); e != nil {
		return s, ErrMskSmartUnavailable
	}
	cctx, cancel := context.WithTimeout(context.WithValue(withAIExpenseWorkflow(ctx, mskSmartWorkflow), mskSmartContextKey{}, mskSmartID(id)), 20*time.Second)
	defer cancel()
	d, e := discover(cctx, id)
	a := &s.Attempts[len(s.Attempts)-1]
	if e != nil || !d.valid() {
		a.State = "unknown"
	} else {
		a.State = "complete_unverified"
		a.Diagnostics = d
	}
	if e = mskSmartSave(dir, s); e != nil {
		return s, ErrMskSmartUnavailable
	}
	return s, nil
}

func mskSmartEnabled() bool { return os.Getenv("MAP_MSK_SMART_EXPERIMENT_ENABLED") == "true" }
func (s *Service) MskSmartExperimentStatus() (MskSmartStatus, error) {
	state, e := mskSmartLoad(s.dir)
	if e != nil {
		return state, e
	}
	state.AllowedIDs = append([]string{}, mskSmartIDs...)
	state.Enabled = mskSmartEnabled() && mskSmartCanStart(state) && s.AIExpenseReady()
	return state, nil
}
func (s *Service) MskSmartExperiment(ctx context.Context, id, address string) (MskSmartStatus, error) {
	y, ok := s.studio.(*Yandex)
	if !mskSmartEnabled() || !ok || y == nil {
		return MskSmartStatus{}, ErrMskSmartDisabled
	}
	return mskSmartRun(ctx, s.dir, id, address, s.AIExpenseReady, y.smartDiscovery)
}

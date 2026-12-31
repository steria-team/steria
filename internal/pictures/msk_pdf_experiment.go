package pictures

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

const mskPDFWorkflow = "msk_pdf_experiment_v2"
const mskPDFReserve = 1000
const mskPDFMax = 4000
const mskPDFFile = "msk-pdf-experiment-v2.ledger"

func mskPDFID(id string) string {
	h := sha256.Sum256([]byte(mskPDFWorkflow + "/v2/" + id))
	return hex.EncodeToString(h[:16])
}
func validMskPDFID(value string) bool {
	for _, id := range mskSmartIDs {
		if value == mskPDFID(id) {
			return true
		}
	}
	return false
}
func mskPDFLoad(dir string) (MskSmartStatus, error) {
	return mskDiscoveryLoad(dir, mskPDFFile, 2, mskPDFMax, mskPDFReserve, mskPDFID)
}
func mskPDFSave(dir string, s MskSmartStatus) error { return mskDiscoverySave(dir, mskPDFFile, s) }
func mskSmartV1Terminal(dir string) bool {
	s, e := mskSmartLoad(dir)
	if e != nil || len(s.Attempts) != 4 || s.ReservedMilliRub != mskSmartMax {
		return false
	}
	for _, a := range s.Attempts {
		if a.State != "complete_unverified" {
			return false
		}
	}
	return true
}

// Require all four corresponding common WAL observations as well as the
// complete immutable first phase. A missing or incomplete journal cannot
// authorize a second phase, even if the local phase has been altered.
func (l *AIExpenseLedger) mskPDFReady() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.broken || l.closed || len(l.order) >= aiExpenseMaxCalls || l.size > aiExpenseMaxBytes-8192 {
		return false
	}
	found := map[string]bool{}
	for _, c := range l.calls {
		if c.Workflow == mskSmartWorkflow {
			if c.Outcome != "observed" || c.PriceStatus != "estimated" || c.EstimatedMilliRub == nil || *c.EstimatedMilliRub != 1500 || c.Operation != mskSmartOperation || !validMskSmartID(c.ExperimentID) || found[c.ExperimentID] {
				return false
			}
			found[c.ExperimentID] = true
		}
		if c.Workflow == mskPDFWorkflow && c.Outcome != "observed" {
			return false
		}
	}
	return len(found) == 4
}

type mskPDFDoc struct {
	URL      string             `xml:"url"`
	Passages []retrievalXMLText `xml:"passages>passage"`
}

// Plain XML results, original document order. Search restrictions do not
// authorize reading the publisher or imply that the document contains
// exact facts. Compare only the previously fixed public oracle URL,
// aggregate candidates and ordinary snippets in memory, never save them.
func mskPDFMeasure(id string, raw []byte) (*MskSmartDiagnostics, error) {
	var result struct {
		XMLName  xml.Name `xml:"yandexsearch"`
		Response *struct {
			Error struct {
				Code int    `xml:"code,attr"`
				Text string `xml:",chardata"`
			} `xml:"error"`
			Results *struct {
				Grouping *struct {
					Docs []mskPDFDoc `xml:"group>doc"`
				} `xml:"grouping"`
			} `xml:"results"`
		} `xml:"response"`
	}
	if xml.Unmarshal(raw, &result) != nil || result.Response == nil {
		return nil, errProviderInvalidSchema
	}
	response := result.Response
	if response.Error.Code == 15 && (response.Results == nil || response.Results.Grouping == nil || len(response.Results.Grouping.Docs) == 0) {
		return &MskSmartDiagnostics{}, nil
	}
	if response.Error.Code != 0 {
		return nil, &searchXMLFailure{code: response.Error.Code}
	}
	if strings.TrimSpace(response.Error.Text) != "" || response.Results == nil || response.Results.Grouping == nil || len(response.Results.Grouping.Docs) > 5 {
		return nil, errProviderInvalidSchema
	}
	address := citymap.MoscowSmartDevAddress(id)
	if address == "" {
		return nil, ErrMskSmartDenied
	}
	docs := response.Results.Grouping.Docs
	d := &MskSmartDiagnostics{ReturnedHits: len(docs)}
	for i, doc := range docs {
		if len(doc.Passages) > 3 {
			return nil, errProviderInvalidSchema
		}
		if mskSmartKnown(id, doc.URL) && d.KnownSourceRank == 0 {
			d.KnownSourceRank = i + 1
		}
		hasPassage, clue := false, false
		for _, p := range doc.Passages {
			passage := string(p)
			if len(passage) > 24000 {
				return nil, errProviderInvalidSchema
			}
			if strings.TrimSpace(passage) != "" {
				hasPassage = true
			}
			if researchRussianAddressMatch(address, passage) {
				clue = true
			}
		}
		if hasPassage {
			d.SnippetHits++
		}
		if clue {
			d.ExactAddressClues++
		}
		if u, e := url.Parse(doc.URL); e == nil && u.Scheme == "https" && u.Hostname() != "" && !suspiciousSourceHost(u.Hostname()) && u.User == nil && u.Port() == "" && strings.HasSuffix(strings.ToLower(u.Path), ".pdf") {
			d.PDFHits++
			if (u.Hostname() == "mos.ru" || u.Hostname() == "www.mos.ru") && u.RawQuery == "" && !u.ForceQuery && u.Opaque == "" {
				d.OfficialPDFHits++
			}
		}
		u, ok := safeRetrievalURL(doc.URL)
		if !ok || restrictedDiscoveryHost(u.Hostname()) {
			d.UnsafeHits++
			continue
		}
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
func (y *Yandex) pdfDiscovery(ctx context.Context, id string) (_ *MskSmartDiagnostics, err error) {
	address := citymap.MoscowSmartDevAddress(id)
	first, _, ok := researchRussianQueryAddress(address)
	if !ok || mskSmartContextID(ctx) != mskPDFID(id) || aiExpenseWorkflow(ctx) != mskPDFWorkflow || citymap.UnifiedProviderContext(ctx) {
		return nil, ErrMskSmartDenied
	}
	// Exactly one explicit *plain* RU Search API request. Same typed
	// address and top-five settings; site+MIME operators are the new
	// retrieval hypothesis. Never include the known oracle URL.
	body := map[string]any{"query": map[string]any{"searchType": "SEARCH_TYPE_RU", "queryText": first + " Москва site:mos.ru mime:pdf", "familyMode": "FAMILY_MODE_STRICT", "fixTypoMode": "FIX_TYPO_MODE_OFF"}, "groupSpec": map[string]any{"groupMode": "GROUP_MODE_DEEP", "groupsOnPage": "5", "docsInGroup": "1"}, "maxPassages": "3", "l10n": "LOCALIZATION_RU", "folderId": y.Folder, "responseFormat": "FORMAT_XML"}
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
	req.GetBody = nil
	client := *y.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	release, e := y.acquireWebSearch(ctx)
	if e != nil {
		return nil, e
	}
	defer func() { release(err) }()
	ledger := y.expenseLedger()
	if !ledger.mskPDFReady() {
		return nil, ErrAIExpenseUnavailable
	}
	finish, e := ledger.begin(ctx, aiExpenseSpec{operation: "web_search", reserved: expenseInt(mskPDFReserve)})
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
	return mskPDFMeasure(id, reply.RawData)
}
func mskPDFRun(ctx context.Context, dir, id, address string, ready func() bool, discover func(context.Context, string) (*MskSmartDiagnostics, error)) (MskSmartStatus, error) {
	if address == "" || address != citymap.MoscowSmartDevAddress(id) {
		return MskSmartStatus{}, ErrMskSmartDenied
	}
	lock, e := lockAIExpenses(filepath.Join(dir, "msk-pdf-experiment-v2.lock"))
	if e != nil {
		return MskSmartStatus{}, ErrMskSmartUnavailable
	}
	defer lock.Close()
	s, e := mskPDFLoad(dir)
	if e != nil {
		return s, e
	}
	if !mskSmartV1Terminal(dir) || !mskSmartCanStart(s) {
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
	s.Attempts = append(s.Attempts, MskSmartAttempt{ID: id, At: time.Now().UTC(), State: "reserved", ExperimentID: mskPDFID(id)})
	s.ReservedMilliRub += mskPDFReserve
	if e = mskPDFSave(dir, s); e != nil {
		return s, ErrMskSmartUnavailable
	}
	cctx, cancel := context.WithTimeout(context.WithValue(withAIExpenseWorkflow(ctx, mskPDFWorkflow), mskSmartContextKey{}, mskPDFID(id)), 20*time.Second)
	defer cancel()
	d, e := discover(cctx, id)
	a := &s.Attempts[len(s.Attempts)-1]
	if e != nil || !d.valid() {
		a.State = "unknown"
	} else {
		a.State = "complete_unverified"
		a.Diagnostics = d
	}
	if e = mskPDFSave(dir, s); e != nil {
		return s, ErrMskSmartUnavailable
	}
	return s, nil
}
func mskPDFEnabled() bool { return os.Getenv("MAP_MSK_PDF_EXPERIMENT_V2_ENABLED") == "true" }
func (s *Service) MskSmartExperimentV2Status() (MskSmartStatus, error) {
	state, e := mskPDFLoad(s.dir)
	if e != nil {
		return state, e
	}
	state.AllowedIDs = append([]string{}, mskSmartIDs...)
	y, ok := s.studio.(*Yandex)
	state.Enabled = mskPDFEnabled() && mskSmartV1Terminal(s.dir) && mskSmartCanStart(state) && ok && y != nil && y.expenseLedger().mskPDFReady()
	return state, nil
}
func (s *Service) MskSmartExperimentV2(ctx context.Context, id, address string) (MskSmartStatus, error) {
	y, ok := s.studio.(*Yandex)
	if !mskPDFEnabled() || !ok || y == nil {
		return MskSmartStatus{}, ErrMskSmartDisabled
	}
	return mskPDFRun(ctx, s.dir, id, address, func() bool { return y.expenseLedger().mskPDFReady() }, y.pdfDiscovery)
}

package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

// Immutable, single owner-approved, night geometry comparison. No ordinary
// illustration path can address this revision or overwrite a prior drawing.
const GeometryCanaryCity = "bangkok"
const GeometryCanaryFeature = "bangkok-osm-way-231293478"
const GeometryCanaryHouse = "bangkok-5f96b0b469ce9d70"
const GeometryCanaryEdition = "20261230-r3"
const GeometryCanaryReserve = 110000
const GeometryCanaryMinRemaining = 16 * time.Minute
const geometryCanarySuffix = ".geometry-canary-r3"
const geometryCanaryFile = "Bangkok_General_Post_Office_07.23.jpg"
const geometryCanaryPage = "https://commons.wikimedia.org/wiki/File:" + geometryCanaryFile
const geometryCanarySHA = "f3b64ac19e5d6ee25498d59de8bc52943c9d7c17"

var errCanaryCallLimit = errors.New("geometry canary call limit")

// Numeric usage reported by the provider for the isolated canary only.
// Not a bill: missing reports and unknown outcomes remain unknown.
type GeometryCanaryUsage struct {
	VisionCalls        int `json:"vision_calls"`
	VisionUsageReports int `json:"vision_usage_reports"`
	InputTokens        int `json:"input_tokens"`
	OutputTokens       int `json:"output_tokens"`
	ARTCalls           int `json:"art_calls"`
}
type canaryUsageKey struct{}

func reportCanaryVisionUsage(ctx context.Context, raw json.RawMessage) error {
	u, ok := ctx.Value(canaryUsageKey{}).(*GeometryCanaryUsage)
	if !ok || u == nil || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var reported struct {
		Input  *int `json:"prompt_tokens"`
		Output *int `json:"completion_tokens"`
	}
	if json.Unmarshal(raw, &reported) != nil {
		return errCanaryCallLimit
	}
	if reported.Input == nil || reported.Output == nil {
		return nil
	}
	input, output := *reported.Input, *reported.Output
	if input < 0 || input > 262144 || output < 0 || output > visionCompletionTokens || u.VisionUsageReports >= 2 {
		return errCanaryCallLimit
	}
	u.VisionUsageReports++
	u.InputTokens += input
	u.OutputTokens += output
	return nil
}

type GeometryCanaryStatus struct {
	Available        bool      `json:"available"`
	Status           string    `json:"status"`
	Stage            Stage     `json:"stage,omitempty"`
	Reason           string    `json:"reason,omitempty"`
	ReservedMilliRub int       `json:"reserve_milli_rub"`
	Deadline         time.Time `json:"deadline"`
}

func (s *Service) SetGeometryCanaryEnabled(enabled bool) { s.geometryCanaryEnabled = enabled }

// Called only on terminal canary metadata persistence failure after a
// reservation. The legacy boolean finish callback remains the safe fallback.
func (s *Service) SetGeometryCanaryStorageFailure(f func(city, id, kind string)) {
	s.geometryCanaryStorageFailure = f
}

func exactGeometryCanary(h houses.House) bool {
	return h.CityID == GeometryCanaryCity && h.FeatureID == GeometryCanaryFeature && h.ID() == GeometryCanaryHouse
}

func geometryCanaryPhoto(h houses.House, now time.Time) bool {
	if !exactGeometryCanary(h) || h.Photo == nil || h.Photo.DisplayOnly() || !h.CanGenerateIllustration() || h.Lat == nil || h.Lon == nil {
		return false
	}
	if h.Name != "ไปรษณีย์กลาง" || h.Address != "1160, ถนนเจริญกรุง, 10500" || *h.Lat < 13.7266378 || *h.Lat > 13.7275675 || *h.Lon < 100.5149512 || *h.Lon > 100.5157115 {
		return false
	}
	p := h.Photo
	if p.Page != geometryCanaryPage || p.Author != "Supanut Arunoprayote" || p.License != "CC BY 4.0" || strings.TrimSuffix(p.LicenseURL, "/") != "https://creativecommons.org/licenses/by/4.0" ||
		p.IdentityBasis != "reviewed_exact_subject" || p.CoordinateKind != "building_subject" || p.SubjectID != GeometryCanaryFeature || p.SourceSHA1 != geometryCanarySHA {
		return false
	}
	checked, e := time.Parse(time.RFC3339, p.CheckedAt)
	if e != nil || checked.After(now.Add(time.Minute)) || now.Sub(checked) > 30*24*time.Hour {
		return false
	}
	u, e := url.Parse(p.Source)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" ||
		(u.Hostname() != "upload.wikimedia.org" && u.Hostname() != "thumb.wikimedia.org") || !strings.HasPrefix(u.Path, "/wikipedia/commons/thumb/") ||
		!strings.HasSuffix(u.Path, "/"+geometryCanaryFile+"/960px-"+geometryCanaryFile) {
		return false
	}
	return true
}

func canaryRecordPath(s *Service) string {
	return s.path(GeometryCanaryHouse+geometryCanarySuffix, ".json")
}
func (s *Service) saveCanary(r *record) error {
	raw, e := json.Marshal(r)
	if e != nil {
		return e
	}
	return writeDurable(canaryRecordPath(s), raw)
}

// Never expose the attempted state as absent again. The marker is durable,
// independent of cooldowns, negative cache expiry and the external ledger.
func (s *Service) lookCanaryLocked() (Picture, *record, error) {
	id := GeometryCanaryHouse + geometryCanarySuffix
	if stage, ok := s.drawing[id]; ok {
		return Picture{Status: Drawing, Stage: stage}, nil, nil
	}
	r, e := s.recall(id)
	if e != nil {
		return Picture{Status: Failed}, nil, e
	}
	raw, e := os.ReadFile(s.path(id, ".jpg"))
	if e == nil {
		if r == nil || !r.GeometryCanary {
			return Picture{Status: Failed}, r, errors.New("missing geometry canary record")
		}
		return Picture{Status: Ready, File: raw}, r, nil
	}
	if !errors.Is(e, os.ErrNotExist) {
		return Picture{Status: Failed}, r, e
	}
	if r != nil {
		if r.CanaryOutcome == "unknown" {
			return Picture{Status: Unknown}, r, nil
		}
		return Picture{Status: Failed}, r, nil
	}
	return Picture{Status: Absent}, nil, nil
}

func (s *Service) canaryStartReason(h houses.House) string {
	if !s.geometryCanaryEnabled || s.approximateReserve == nil || s.approximateFinish == nil || s.approximateDeadline.IsZero() {
		return "night_disabled"
	}
	if !s.now().Add(GeometryCanaryMinRemaining).Before(s.approximateDeadline) {
		return "night_deadline"
	}
	if !geometryCanaryPhoto(h, s.now().UTC()) {
		return "photo_ineligible"
	}
	return ""
}
func (s *Service) GeometryCanaryStatus(h houses.House) GeometryCanaryStatus {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	p, r, e := s.lookCanaryLocked()
	result := GeometryCanaryStatus{ReservedMilliRub: GeometryCanaryReserve, Deadline: s.approximateDeadline}
	if result.Deadline.IsZero() {
		result.Deadline = time.Date(2026, 12, 30, 21, 10, 0, 0, time.UTC)
	}
	switch p.Status {
	case Ready:
		result.Status = "ready"
	case Drawing:
		result.Status = "drawing"
		result.Stage = p.Stage
	case Unknown:
		result.Status = "unknown"
	case Failed:
		result.Status = "failed"
	default:
		result.Status = "absent"
	}
	if e != nil {
		result.Status = "failed"
		result.Reason = "storage_failed"
		return result
	}
	if r != nil && r.CanaryReason != "" {
		result.Reason = r.CanaryReason
	}
	if p.Status == Ready && r != nil && r.CanaryOutcome != "ready" {
		// The image is readable but final outcome/usage did not persist.
		result.Reason = "storage_failed"
	}

	if p.Status == Absent {
		result.Reason = s.canaryStartReason(h)
		result.Available = result.Reason == ""
	}
	return result
}
func (s *Service) LookGeometryCanary(h houses.House) (Picture, error) {
	if !exactGeometryCanary(h) {
		return Picture{Status: Unknown}, nil
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	p, _, e := s.lookCanaryLocked()
	if e == nil && p.Status == Absent && s.canaryStartReason(h) != "" {
		return Picture{Status: Unknown}, nil
	}
	return p, e
}

// The HTTP caller must authenticate an owner. The additional owner parameter,
// exact reviewed identity and reservation callback are independent guards.
func (s *Service) StartGeometryCanary(h houses.House, user string, owner bool) (Picture, error) {
	if user == "" || !owner || !exactGeometryCanary(h) {
		return Picture{Status: Unknown}, nil
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	p, _, e := s.lookCanaryLocked()
	if e != nil || p.Status != Absent {
		return p, e
	}
	if reason := s.canaryStartReason(h); reason != "" {
		if reason == "photo_ineligible" {
			return Picture{Status: Unknown}, nil
		}
		return Picture{Status: Limited}, nil
	}
	id := GeometryCanaryHouse + geometryCanarySuffix
	if e = s.approximateReserve(GeometryCanaryCity, GeometryCanaryFeature, "geometry"); e != nil {
		return Picture{Status: Limited}, nil
	}
	// Metadata only; Source is excluded by the Photo JSON contract. The
	// reviewed, current source itself is passed exclusively to the worker.
	known := &record{Address: h.Address, GeometryCanary: true, CanaryOutcome: "pending", CanaryPhoto: h.Photo, NightReserved: true, NightDeadline: s.approximateDeadline.UTC(), CheckedAt: s.now().UTC()}
	fail := func(e error) (Picture, error) {
		known.CanaryOutcome = "failed"
		known.CanaryReason = "storage_failed"
		_ = s.saveCanary(known)
		s.approximateFinish(GeometryCanaryCity, GeometryCanaryFeature, "geometry", false)
		return Picture{Status: Failed}, e
	}
	if e = s.saveCanary(known); e != nil {
		return fail(e)
	}
	s.drawing[id] = Queued
	s.queue.Tries[id] = 1
	if e = s.saveQueue(); e != nil {
		delete(s.drawing, id)
		delete(s.queue.Tries, id)
		return fail(e)
	}
	go s.run(id, h, known)
	return Picture{Status: Drawing, Stage: Queued}, nil
}

func (s *Service) StoryGeometryCanary(h houses.House) (*Story, error) {
	if !exactGeometryCanary(h) {
		return nil, nil
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	p, r, e := s.lookCanaryLocked()
	if e != nil || r == nil || !r.GeometryCanary {
		return nil, e
	}
	outcome, reason, usage := r.CanaryOutcome, r.CanaryReason, r.CanaryUsage
	if p.Status == Ready {
		if outcome == "ready" {
			outcome = "ready"
		} else {
			outcome, reason, usage = "unknown", "storage_failed", nil
		}
	} else if outcome == "pending" {
		outcome = "failed"
	}
	return &Story{GeometryCanary: true, Outcome: outcome, Reason: reason, Prompt: r.Prompt, Unique: r.Facts.Unique, Photos: r.Facts.Photos, Photo: r.CanaryPhoto, Sources: r.Facts.Sources, CanaryUsage: usage}, nil
}

func (s *Service) drawGeometryCanary(ctx context.Context, j *job, id string, h houses.House, known *record, stage func(Stage)) (bool, error) {
	if known == nil || !known.GeometryCanary || !known.NightReserved || !geometryCanaryPhoto(h, s.now().UTC()) {
		return false, errInvalidPrompt
	}
	// No photo search, no retries even on explicit 429, no paid calls after
	// hard deadline, and call-count guards against future pipeline expansion.
	j.geometryCanary = true
	usage := &GeometryCanaryUsage{}
	known.CanaryUsage = usage
	ctx = context.WithValue(ctx, canaryUsageKey{}, usage)
	defer func() { usage.VisionCalls = j.canaryStudies; usage.ARTCalls = j.canaryPaints }()
	j.retryQuota = false
	j.licensedOnly = true
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if d, ok := ctx.Deadline(); !ok || time.Until(d) < 15*time.Minute {
		return false, context.DeadlineExceeded
	}
	facts, e := lookBeta(ctx, j, s.load, Cities[GeometryCanaryCity], h, stage)
	if e != nil {
		return false, e
	}
	known.Facts = facts
	if facts.Confidence == None {
		return false, nil
	}
	if facts.Photos != 1 || len(facts.Sources) != 1 || facts.Sources[0] != geometryCanaryPage {
		j.insufficientReason = "beta_review_no_full_object"
		return false, nil
	}
	usage.VisionCalls = j.canaryStudies
	known.Prompt = betaPrompt(Cities[GeometryCanaryCity], kindOf(h), facts.Scene)
	if !validImagePrompt(known.Prompt) {
		return false, errInvalidPrompt
	}
	// Persist the accepted evidence before the final irreversible call.
	if e = s.saveCanary(known); e != nil {
		j.terminalStage = "storage"
		return false, e
	}
	stage(Painting)
	raw, e := j.Paint(ctx, known.Prompt)
	if e != nil {
		return false, e
	}
	j.terminalStage = "image_decode"
	jpeg, e := toJPEG(raw)
	if e != nil {
		return false, e
	}
	j.terminalStage = "storage"
	e = writeDurable(s.path(id, ".jpg"), jpeg)
	return e == nil, e
}

// No canary attempt, including one queued but not started before restart,
// is ever replayed. The night ledger independently reconciles reserved work.
func (s *Service) abandonCanary(id string) {
	if _, e := os.Stat(s.path(id, ".jpg")); e != nil {
		s.failed[id] = s.now()
		if r, e := s.recall(id); e == nil && r != nil && r.GeometryCanary {
			r.CanaryOutcome = "failed"
			r.CanaryReason = "interrupted_unknown"
			_ = s.saveCanary(r)
		}
		_ = s.recordProblems(id, []diagnostic{{stage: "queued", category: "interrupted_unknown"}}, "failed")
	}
	delete(s.queue.Tries, id)
	delete(s.queue.InFlight, id)
}

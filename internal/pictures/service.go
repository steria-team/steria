package pictures

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

// Status says what became of a picture.
type Status int

const (
	Ready Status = iota
	// Absent: nobody has asked to draw the house yet.
	Absent
	// Drawing: ask again in a few seconds.
	Drawing
	// Unknown: too little is known about the house to draw it.
	Unknown
	// Limited: no more pictures are drawn today.
	Limited
	// Failed: the last attempt failed, the next is possible after retryAfter.
	Failed
)

const (
	// How many pictures to draw at a time.
	parallel = 2
	// An attempt can cost money even when it fails.
	retryAfter = 10 * time.Minute
	// A negative beta result can become stale as photos or a model change.
	betaUnknownRetryAfter = 24 * time.Hour
	drawTimeout           = 18 * time.Minute
)

// Service draws each house once and keeps the picture in a folder.
type Service struct {
	dir                          string
	city                         City
	studio                       Studio
	load                         photoLoader
	perDay                       int
	betaDisabled                 bool
	approximateEnabled           bool
	autoAIGuard                  AutoAIGuard
	geometryCanaryEnabled        bool
	geometryCanaryStorageFailure func(city, id, kind string)
	approximateReserve           func(city, id, kind string) error
	approximateFinish            func(city, id, kind string, success bool)
	approximateDeadline          time.Time
	managed                      *managedRetrieval
	unifiedRetrieval             *managedRetrieval
	moscow                       *managedRetrieval
	purposeReader                *managedRetrieval
	slots                        chan struct{}
	now                          func() time.Time

	mutex          sync.Mutex
	drawing        map[string]Stage
	pausedOrdinary map[string]bool // previously accepted queue, held only during experiment; guarded by mutex
	failed         map[string]time.Time
	day            string
	started        int
	ledger         ledger
	problems       []Problem
	queue          queue
}

// record is kept next to the picture and tells what it is based on.
type record struct {
	Address                   string                         `json:"address"`
	Facts                     Facts                          `json:"facts"`
	Prompt                    string                         `json:"prompt,omitempty"`
	CheckedAt                 time.Time                      `json:"checked_at,omitzero"`
	BetaEvidenceRevision      int                            `json:"beta_evidence_revision,omitempty"`
	Approximate               bool                           `json:"approximate,omitempty"`
	ApproximateGeometry       string                         `json:"approximate_geometry,omitempty"`
	ApproximateFingerprint    string                         `json:"approximate_fingerprint,omitempty"`
	ApproximateGeometrySource *houses.ResearchSource         `json:"approximate_geometry_source,omitempty"`
	GeometryOnly              bool                           `json:"geometry_only,omitempty"`
	AutoReserved              bool                           `json:"auto_reserved,omitempty"`
	ApproximateCity           string                         `json:"approximate_city,omitempty"`
	ApproximateFeature        string                         `json:"approximate_feature,omitempty"`
	SourceFacts               map[string]houses.ResearchFact `json:"source_facts,omitempty"`
	NightReserved             bool                           `json:"night_reserved,omitempty"`
	NightDeadline             time.Time                      `json:"night_deadline,omitzero"`
	GeometryCanary            bool                           `json:"geometry_canary,omitempty"`
	CanaryOutcome             string                         `json:"canary_outcome,omitempty"`
	CanaryReason              string                         `json:"canary_reason,omitempty"`
	CanaryPhoto               *houses.Photo                  `json:"canary_photo,omitempty"`
	CanaryUsage               *GeometryCanaryUsage           `json:"canary_usage,omitempty"`
}

// Picture is a drawing, or what is known about it so far.
type Picture struct {
	Status Status
	// File is a JPEG file, set when the picture is ready.
	File []byte
	// Stage is set while it is being drawn.
	Stage Stage
}

// Story tells how a drawing was made.
type Story struct {
	Prompt string `json:"prompt"`
	Unique string `json:"unique"`
	// Photos is how many photos of the building were studied.
	Photos                    int                            `json:"photos"`
	Photo                     *houses.Photo                  `json:"photo,omitempty"`
	Sources                   []string                       `json:"sources,omitempty"`
	Approximate               bool                           `json:"approximate,omitempty"`
	GeometryOnly              bool                           `json:"geometry_only,omitempty"`
	ApproximateGeometry       string                         `json:"approximate_geometry,omitempty"`
	ApproximateGeometrySource *houses.ResearchSource         `json:"approximate_geometry_source,omitempty"`
	SourceFacts               map[string]houses.ResearchFact `json:"source_facts,omitempty"`
	GeometryCanary            bool                           `json:"geometry_canary,omitempty"`
	Outcome                   string                         `json:"outcome,omitempty"`
	Reason                    string                         `json:"reason,omitempty"`
	CanaryUsage               *GeometryCanaryUsage           `json:"canary_usage,omitempty"`
}

// Edition changes when the drawings are made in a new way, so that each house
// is drawn again. The files of the old edition stay in the folder.
const Edition = "2"

// BetaEdition versions the experimental pipeline independently.
const BetaEdition = "1"
const betaSuffix = ".beta"

// NewService starts at most perDay drawings a day (UTC). The folder must
// exist.
func NewService(dir string, city City, studio Studio, perDay int) (*Service, error) {
	// Better to find out now than after paying for a picture.
	probe, err := os.CreateTemp(dir, "probe-*")
	if err != nil {
		return nil, err
	}
	probe.Close()
	os.Remove(probe.Name())

	service := &Service{
		dir: dir, city: city, studio: studio, load: newPhotoLoader(), perDay: perDay,
		slots: make(chan struct{}, parallel), now: time.Now,
		drawing: map[string]Stage{}, failed: map[string]time.Time{},
	}
	// Neither a restart nor a reset may lift the limit of the day.
	saved, err := os.ReadFile(service.counter())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if _, err := fmt.Sscan(string(saved), &service.day, &service.started); err != nil {
			return nil, fmt.Errorf("%s: %w", service.counter(), err)
		}
	}
	service.ledger, service.queue = service.loadLedger(), service.loadQueue()
	service.problems, err = service.loadProblems()
	if err != nil {
		return nil, fmt.Errorf("generation problems journal: %w", err)
	}
	if len(service.problems) > 0 {
		if err := service.recordProblems("", nil, ""); err != nil {
			return nil, fmt.Errorf("generation problems journal: %w", err)
		}
	}
	return service, nil
}

// counter is the file with the day and the number of drawings started then.
func (service *Service) counter() string {
	return filepath.Join(service.dir, "day.txt")
}

func (service *Service) today() string {
	return service.now().UTC().Format(time.DateOnly)
}

func (service *Service) path(id, extension string) string {
	if strings.HasSuffix(id, betaSuffix) {
		return filepath.Join(service.dir, id+".v"+BetaEdition+extension)
	}
	if strings.HasSuffix(id, approximateSuffix) {
		return filepath.Join(service.dir, id+".v"+ApproximateEdition+extension)
	}
	if strings.HasSuffix(id, geometryCanarySuffix) {
		return filepath.Join(service.dir, id+".v"+GeometryCanaryEdition+extension)
	}
	return filepath.Join(service.dir, id+".v"+Edition+extension)
}

// Look returns the picture of a house. It never starts to draw one.
func (service *Service) Look(house houses.House) (Picture, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	picture, _, err := service.look(house.ID())
	return picture, err
}

// look also returns what an earlier attempt found out about the house.
func (service *Service) look(id string) (Picture, *record, error) {
	if stage, ok := service.drawing[id]; ok {
		return Picture{Status: Drawing, Stage: stage}, nil, nil
	}
	file, err := os.ReadFile(service.path(id, ".jpg"))
	if err == nil {
		return Picture{Status: Ready, File: file}, nil, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return Picture{Status: Failed}, nil, err
	}
	if service.pausedOrdinary[id] {
		return Picture{Status: Drawing, Stage: Queued}, nil, nil
	}
	known, err := service.recall(id)
	if err != nil {
		return Picture{Status: Failed}, nil, err
	}
	if known != nil && known.Facts.Confidence == None {
		if !service.betaUnknownExpired(id, known) {
			return Picture{Status: Unknown}, nil, nil
		}

		// GET remains free. The next authenticated POST may refresh the
		// negative cache, without redrawing an existing classic variant.
		known = nil
	}
	if at, ok := service.failed[id]; ok && service.now().Sub(at) < retryAfter {
		return Picture{Status: Failed}, nil, nil
	}
	return Picture{Status: Absent}, known, nil
}

// betaUnknownExpired preserves classic cache semantics. Old beta negatives
// predate the distinction between download failure and missing evidence;
// allow one explicit retry immediately, without invalidating good images.
func (service *Service) betaUnknownExpired(id string, known *record) bool {
	if known == nil || known.Facts.Confidence != None || !strings.HasSuffix(id, betaSuffix) && !houses.MapHouseID(id) {
		return false
	}
	if strings.HasSuffix(id, betaSuffix) && known.BetaEvidenceRevision < betaEvidenceRevision {
		return true
	}
	if known.CheckedAt.IsZero() {
		return true
	}
	return service.now().Sub(known.CheckedAt) >= betaUnknownRetryAfter
}

// Start draws a house that has no picture yet. This is the only place that
// spends money. When there is nothing to start, it does the same as Look.
// An unlimited drawing starts in any case and does not count. The user, who may
// be unknown, finds the drawing in Orders.
func (service *Service) Start(house houses.House, user string, unlimited bool) (Picture, error) {
	return service.start(house, user, unlimited, false, false)
}

// StartPair reserves one house request and queues independent classic and beta variants.
func (service *Service) BetaEnabled() bool { return !service.betaDisabled }

// SetBetaEnabled is configured once, before serving requests and resuming jobs.
func (service *Service) SetBetaEnabled(enabled bool) { service.betaDisabled = !enabled }

func (service *Service) StartPair(house houses.House, user string, unlimited bool) (Picture, error) {
	return service.start(house, user, unlimited, false, true)
}

// StartBeta starts beta and, if the classic variant is absent, starts the pair.
func (service *Service) StartBeta(house houses.House, user string, unlimited bool) (Picture, error) {
	return service.start(house, user, unlimited, true, true)
}

func (service *Service) LookBeta(house houses.House) (Picture, error) {
	if !service.BetaEnabled() {
		return Picture{Status: Unknown}, nil
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	picture, _, err := service.look(house.ID() + betaSuffix)
	return picture, err
}

func (service *Service) start(house houses.House, user string, unlimited, beta, pair bool) (Picture, error) {
	if !house.CanGenerateIllustration() {
		return Picture{Status: Unknown}, nil
	}
	if beta && !service.BetaEnabled() {
		return Picture{Status: Unknown}, nil
	}
	if !service.BetaEnabled() {
		pair = false
	}
	id := house.ID()
	if beta {
		id += betaSuffix
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	picture, known, err := service.look(id)
	if err != nil || picture.Status != Absent {
		return picture, err
	}
	if citymap.OrdinaryPaidPaused(service.now()) {
		return Picture{Status: Limited}, nil
	}
	// A previous failed paint may have cached beta evidence without geometry.
	// Only an explicit beta start can refresh that incomplete record. Ready
	// images returned above and interrupted jobs resumed by the queue stay intact.
	if beta && kindOf(house) == building && known != nil && known.BetaEvidenceRevision < betaGeometryRevision {
		known = nil
	}
	if !unlimited {
		if today := service.today(); service.day != today {
			service.day, service.started = today, 0
		}
		if service.started >= service.perDay {
			return Picture{Status: Limited}, nil
		}
		if err := writeDurable(service.counter(), fmt.Appendf(nil, "%s %d\n", service.day, service.started+1)); err != nil {
			return Picture{Status: Failed}, err
		}
		service.started++
	}
	// Resolve both variants before starting work. A failed or already queued beta
	// is independent of the classic result and is not automatically charged again.
	var otherKnown *record
	otherID := house.ID() + betaSuffix
	if beta {
		otherID = house.ID()
	}
	queueOther := false
	if pair {
		found, saved, otherErr := service.look(otherID)
		queueOther, otherKnown = otherErr == nil && found.Status == Absent, saved
		// An expired negative can be explicitly retried, but is not a new
		// counterpart. Never trigger a migrated/cached beta negative merely
		// because the visitor requested the other algorithm.
		if queueOther {
			if prior, err := service.recall(otherID); err != nil || prior != nil && (prior.Facts.Confidence == None || !beta && kindOf(house) == building && prior.BetaEvidenceRevision < betaGeometryRevision) {
				queueOther = false
			}
		}
	}
	service.drawing[id] = Queued
	service.put(user, house.ID())
	service.queue.Tries[id] = 1
	if queueOther {
		service.drawing[otherID] = Queued
		service.queue.Tries[otherID] = 1
	}
	if err := service.saveQueue(); err != nil {
		// It is drawn all the same, but would not survive a restart.
		log.Printf("queue of the drawings: %v", err)
	}
	// Goes on without the visitor: the picture is for everyone.
	go service.run(id, house, known)
	if queueOther {
		go service.run(otherID, house, otherKnown)
	}
	return Picture{Status: Drawing, Stage: Queued}, nil
}

// Story returns nil when the house has no finished drawing.
func (service *Service) Story(house houses.House) (*Story, error) {
	story, err := service.story(house.ID())
	if story != nil && house.RequiresLicensedPhoto() && !house.Photo.DisplayOnly() {
		story.Photo = house.Photo
		if house.Photo != nil {
			story.Sources = []string{house.Photo.Page}
		}
	}
	return story, err
}

func (service *Service) StoryBeta(house houses.House) (*Story, error) {
	if !service.BetaEnabled() {
		return nil, nil
	}
	story, err := service.story(house.ID() + betaSuffix)
	if story != nil && house.RequiresLicensedPhoto() && !house.Photo.DisplayOnly() {
		story.Photo = house.Photo
		if house.Photo != nil {
			story.Sources = []string{house.Photo.Page}
		}
	}
	return story, err
}

func (service *Service) story(id string) (*Story, error) {
	if _, err := os.Stat(service.path(id, ".jpg")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	known, err := service.recall(id)
	if known == nil {
		return nil, err
	}
	return &Story{Prompt: known.Prompt, Unique: known.Facts.Unique, Photos: known.Facts.Photos, Approximate: known.Approximate, GeometryOnly: known.GeometryOnly, ApproximateGeometry: known.ApproximateGeometry, ApproximateGeometrySource: known.ApproximateGeometrySource, SourceFacts: known.SourceFacts, Sources: func() []string {
		if known.Approximate {
			return known.Facts.Sources
		}
		return nil
	}()}, nil
}

func (service *Service) run(id string, house houses.House, known *record) {
	service.slots <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), drawTimeout)
	if known != nil && known.NightReserved && !known.NightDeadline.IsZero() {
		cancel()
		deadline := known.NightDeadline
		if normal := time.Now().Add(drawTimeout); normal.Before(deadline) {
			deadline = normal
		}
		ctx, cancel = context.WithDeadline(context.Background(), deadline)
	}
	workflow := "drawing_classic"
	switch {
	case strings.HasSuffix(id, geometryCanarySuffix):
		workflow = "drawing_night_geometry"
	case known != nil && known.AutoReserved && known.Approximate:
		// Shared physical expense workflow remains in the existing allowlist.
		workflow = "drawing_approximate"
	case known != nil && known.NightReserved && known.Approximate:
		workflow = "drawing_night_approximate"
	case strings.HasSuffix(id, approximateSuffix):
		workflow = "drawing_approximate"
	case strings.HasSuffix(id, betaSuffix):
		workflow = "drawing_beta"
	}
	ctx = withAIExpenseWorkflow(ctx, workflow)
	job := &job{Studio: service.studio, safeNotes: true, licensedOnly: house.RequiresLicensedPhoto(), retryQuota: true, currentStage: Queued}
	// Persist the marker before any operation that may incur cost. If it
	// cannot be made durable, do not start external work.
	service.mutex.Lock()
	service.queue.InFlight[id] = Queued
	checkpointErr := service.saveQueue()
	service.mutex.Unlock()
	var drawn bool
	var canaryTerminalStorageFailed bool
	if known != nil && known.AutoReserved && service.autoAIGuard != nil {
		defer func() {
			status := "unknown"
			if drawn {
				status = "completed"
			}
			// A failed or unknown reservation is retained and stops further
			// automatic work; no provider replay on restart.
			if e := service.autoAIGuard.Finish(known.ApproximateCity, known.ApproximateFeature, "image", status); e != nil {
				log.Print("automatic image settlement unavailable")
			}
		}()
	}

	if known != nil && known.NightReserved && service.approximateFinish != nil {
		defer func() {
			if known.GeometryCanary {
				if canaryTerminalStorageFailed && service.geometryCanaryStorageFailure != nil {
					service.geometryCanaryStorageFailure(GeometryCanaryCity, GeometryCanaryFeature, "geometry")
				} else {
					service.approximateFinish(GeometryCanaryCity, GeometryCanaryFeature, "geometry", drawn && !canaryTerminalStorageFailed)
				}
			} else {
				service.approximateFinish(known.ApproximateCity, known.ApproximateFeature, "approximate", drawn)
			}
		}()
	}
	err := checkpointErr
	if err == nil {
		drawn, err = service.draw(ctx, job, id, house, known)
	} else {
		job.terminalStage = "storage"
	}
	cancel()
	<-service.slots
	if err != nil {
		log.Printf("picture %s: %s", id, category(err))
	}

	service.mutex.Lock()
	defer service.mutex.Unlock()
	lastStage := service.drawing[id]
	delete(service.drawing, id)
	delete(service.failed, id)
	if err != nil {
		service.failed[id] = service.now()
	}
	status := "recovered"
	if err != nil {
		status = "failed"
		terminal := diagnose(string(lastStage), err)
		if lastStage == Painting && job.promptRunes > 0 {
			terminal.promptRunes, terminal.promptUTF8Bytes, terminal.promptUTF16Units = job.promptRunes, job.promptUTF8Bytes, job.promptUTF16Units
		}
		if job.terminalStage != "" {
			terminal.stage = job.terminalStage
			if terminal.category == "other" && (terminal.stage == "image_decode" || terminal.stage == "storage") {
				terminal.category = terminal.stage
			}
			if terminal.category == "other" && terminal.stage == "photo_loading" {
				terminal.category = "photos_unavailable"
			}
		}
		if !slices.Contains(job.diagnostics, terminal) {
			job.diagnostics = append(job.diagnostics, terminal)
		}
	} else if !drawn {
		status = "unknown"
		reason := job.insufficientReason
		if reason == "" {
			reason = "insufficient_evidence"
		}
		job.diagnostics = append(job.diagnostics, diagnostic{stage: string(lastStage), category: reason})
	}
	if strings.HasSuffix(id, geometryCanarySuffix) && known != nil && known.GeometryCanary {
		switch {
		case drawn:
			known.CanaryOutcome = "ready"
			known.CanaryReason = ""
		case err != nil:
			known.CanaryOutcome = "failed"
			known.CanaryReason = category(err)
		default:
			known.CanaryOutcome = "unknown"
			known.CanaryReason = job.insufficientReason
		}
		if e := service.saveCanary(known); e != nil {
			// A JPEG may already be durable. Retain it, but do not report
			// the night attempt as safely completed without its metadata.
			canaryTerminalStorageFailed = true
			status = "failed"
			job.diagnostics = append(job.diagnostics, diagnostic{stage: "storage", category: "storage"})
			log.Print("geometry canary outcome storage failed")
		}
	}
	if len(job.diagnostics) > 0 {
		if problemErr := service.recordProblems(id, job.diagnostics, status); problemErr != nil {
			log.Print("generation problems journal: could not write")
		}
	}
	// Preserve the legacy statistics surface but store no raw provider or prompt text.
	job.safeNotes = true
	job.problems = nil
	for _, item := range job.diagnostics {
		job.problems = append(job.problems, item.stage+": "+item.category)
	}
	service.settle(house.Address, job, drawn, err)
	service.done(id)
}

// draw returns false without an error when too little is known about the house.
func (service *Service) draw(ctx context.Context, job *job, id string, house houses.House, known *record) (bool, error) {
	if strings.HasSuffix(id, geometryCanarySuffix) {
		return service.drawGeometryCanary(ctx, job, id, house, known, func(stage Stage) {
			service.mutex.Lock()
			defer service.mutex.Unlock()
			service.drawing[id] = stage
			job.currentStage = stage
			service.queue.InFlight[id] = stage
			if e := service.saveQueue(); e != nil {
				job.canaryStageErr = e
			}
		})
	}
	if strings.HasSuffix(id, approximateSuffix) {
		return service.drawApproximate(ctx, job, id, known, func(stage Stage) {
			service.mutex.Lock()
			defer service.mutex.Unlock()
			service.drawing[id] = stage
			job.currentStage = stage
			service.queue.InFlight[id] = stage
			if e := service.saveQueue(); e != nil {
				if known != nil && known.AutoReserved {
					job.canaryStageErr = e
				}
				log.Print("queue stage could not be saved")
			}
		})
	}
	if !house.CanGenerateIllustration() {
		return false, nil
	}
	city := service.city
	if house.RequiresLicensedPhoto() {
		city = Cities[house.CityID]
		if house.Photo == nil {
			return false, nil
		}
		job.licensedOnly = true
	}
	stage := func(stage Stage) {
		service.mutex.Lock()
		defer service.mutex.Unlock()
		service.drawing[id] = stage
		job.currentStage = stage
		if _, ok := service.queue.InFlight[id]; ok {
			service.queue.InFlight[id] = stage
			if err := service.saveQueue(); err != nil {
				log.Print("queue stage could not be saved")
			}
		}
	}
	if known == nil {
		var facts Facts
		var err error
		beta := strings.HasSuffix(id, betaSuffix)
		if beta {
			facts, err = lookBeta(ctx, job, service.load, city, house, stage)
		} else {
			facts, err = look(ctx, job, service.load, city, house, stage)
		}
		if err != nil {
			return false, err
		}
		known = &record{Address: house.Address, Facts: facts}
		if beta {
			known.BetaEvidenceRevision = betaEvidenceRevision
		}
		if beta || house.RequiresLicensedPhoto() {
			known.CheckedAt = service.now().UTC()
		}
		if facts.Confidence != None {
			if beta {
				known.Prompt = betaPrompt(city, kindOf(house), facts.Scene)
			} else {
				known.Prompt = paintPrompt(city, kindOf(house), facts.Scene)
			}
		}
		// Kept even if the painting fails, so that the search is paid for once.
		if err := service.remember(id, known); err != nil {
			job.terminalStage = "storage"
			return false, err
		}
	}
	if known.Facts.Confidence == None {
		return false, nil
	}
	stage(Painting)
	var painted []byte
	var err error
	if strings.HasSuffix(id, betaSuffix) {
		// Prepare a neutral architectural prompt before the first request of
		// this attempt. A cached verified scene may predate the new composer;
		// already finished beta images never enter draw and are preserved.
		if known.Facts.Scene != "" {
			known.Prompt = betaPrompt(city, kindOf(house), known.Facts.Scene)
		}
		if !validImagePrompt(known.Prompt) {
			return false, errInvalidPrompt
		}
		// One attempt only. Never rewrite or retry a model refusal.
		painted, err = job.Paint(ctx, known.Prompt)
	} else {
		if known.Facts.Scene != "" {
			known.Prompt = paintPrompt(city, kindOf(house), known.Facts.Scene)
		}
		if !validImagePrompt(known.Prompt) {
			return false, errInvalidPrompt
		}
		if job.licensedOnly {
			painted, err = job.Paint(ctx, known.Prompt)
		} else {
			painted, err = service.paint(ctx, job, known, kindOf(house), stage)
		}
	}
	if err != nil {
		return false, err
	}
	job.terminalStage = "image_decode"
	picture, err := toJPEG(painted)
	if err != nil {
		return false, err
	}
	job.terminalStage = "storage"
	// A reset may have removed it in the meantime.
	if err := service.remember(id, known); err != nil {
		return false, err
	}
	err = write(service.path(id, ".jpg"), picture)
	return err == nil, err
}

// paint tries simpler descriptions when the painter refuses, and leaves the
// one that worked in known.
func (service *Service) paint(ctx context.Context, job *job, known *record, kind kind, stage func(Stage)) ([]byte, error) {
	painted, err := job.Paint(ctx, known.Prompt)
	if !errors.Is(err, ErrRefused) {
		return painted, err
	}
	job.note("художник отказался, описание переписано", fmt.Errorf("%w; промпт: %s", err, known.Prompt))
	stage(Reviewing)
	scene, softenErr := soften(ctx, job, known.Facts.Scene)
	stage(Painting)
	if softenErr != nil {
		job.note("нейтральное описание", softenErr)
	} else {
		known.Facts.Scene, known.Prompt = scene, paintPrompt(service.city, kind, scene)
		painted, err = job.Paint(ctx, known.Prompt)
		if !errors.Is(err, ErrRefused) {
			return painted, err
		}
		job.note("художник отказался снова, нарисован типичный вид", fmt.Errorf("%w; промпт: %s", err, known.Prompt))
	}
	// Such a picture shows nothing special about the house.
	known.Facts.Scene, known.Facts.Unique, known.Facts.Photos = kind.plain, "", 0
	known.Prompt = paintPrompt(service.city, kind, known.Facts.Scene)
	return job.Paint(ctx, known.Prompt)
}

func (service *Service) remember(id string, known *record) error {
	data, err := json.MarshalIndent(known, "", "  ")
	if err != nil {
		return err
	}
	return write(service.path(id, ".json"), data)
}

func (service *Service) recall(id string) (*record, error) {
	saved, err := os.ReadFile(service.path(id, ".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var known record
	if err := json.Unmarshal(saved, &known); err != nil {
		return nil, fmt.Errorf("%s.json: %w", id, err)
	}
	return &known, nil
}

// Reset removes all drawings, those of earlier editions too, and returns how
// many there were. Houses are drawn again when somebody opens them, within the
// limit of the day.
func (service *Service) Reset() (int, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	removed := 0
	for _, extension := range []string{".jpg", ".json"} {
		files, err := filepath.Glob(filepath.Join(service.dir, "*"+extension))
		if err != nil {
			return removed, err
		}
		for _, file := range files {
			if err := os.Remove(file); err != nil {
				return removed, err
			}
			if extension == ".jpg" {
				removed++
			}
		}
	}
	clear(service.failed)
	return removed, service.forget()
}

// write never leaves a half-written file under the final name.
func write(file string, data []byte) error {
	if err := os.WriteFile(file+".part", data, 0o644); err != nil {
		return err
	}
	return os.Rename(file+".part", file)
}

// toJPEG checks that the data is a picture. A PNG of a painting is several
// times larger than a JPEG that looks the same.
func toJPEG(data []byte) ([]byte, error) {
	picture, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", http.DetectContentType(data), err)
	}
	if format == "jpeg" {
		return data, nil
	}
	return encode(picture)
}

func encode(picture image.Image) ([]byte, error) {
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, picture, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

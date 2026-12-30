package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// What the steps of a drawing cost, in US dollars. The searches and the
// painting have fixed prices, the rest is a guess from the usual length of the
// texts.
const (
	findCost     = 0.0075
	studyCost    = 0.005
	researchCost = 0.01
	reviewCost   = 0.002
	paintCost    = 0.0183
)

// maxNotes is how many of the last troubled drawings are remembered.
const maxNotes = 10

// Stats counts the drawings of the server. A reset does not change it.
type Stats struct {
	Drawn      int `json:"drawn"`
	Failed     int `json:"failed"`
	DrawnToday int `json:"drawn_today"`
	// LeftToday and PerDay leave out the drawings without limits.
	LeftToday int `json:"left_today"`
	PerDay    int `json:"per_day"`
	// Costs is only for the owner.
	Costs *Costs `json:"owner,omitempty"`
}

// Costs is what the owner of the server needs to know.
type Costs struct {
	// Spent is an estimate in US dollars since the day Since.
	Spent float64 `json:"spent_usd"`
	Since string  `json:"since"`
	// Notes are about the last drawings that did not go as planned, the newest
	// first.
	Notes []Note `json:"notes"`
}

// Note tells what went wrong while a house was drawn.
type Note struct {
	At       time.Time `json:"at"`
	Address  string    `json:"address"`
	Problems []string  `json:"problems"`
}

// ledger is what is kept in the file.
type ledger struct {
	Drawn      int     `json:"drawn"`
	Failed     int     `json:"failed"`
	Day        string  `json:"day"`
	DrawnToday int     `json:"drawn_today"`
	Spent      float64 `json:"spent_usd"`
	Since      string  `json:"since"`
	Notes      []Note  `json:"notes"`
}

// ledgerFile has another extension than the drawings, which a reset removes.
func (service *Service) ledgerFile() string {
	return filepath.Join(service.dir, "stats.txt")
}

// loadLedger never fails: drawing is possible without the statistics.
func (service *Service) loadLedger() ledger {
	var known ledger
	saved, err := os.ReadFile(service.ledgerFile())
	if err == nil {
		err = json.Unmarshal(saved, &known)
	}
	if err == nil {
		return known
	}
	if !errors.Is(err, fs.ErrNotExist) {
		log.Printf("statistics of the drawings start again: %v", err)
	}
	// Those drawn before there were statistics.
	files, _ := filepath.Glob(filepath.Join(service.dir, "*.jpg"))
	return ledger{Drawn: len(files), Since: service.today()}
}

// Stats returns the numbers, with the costs if asked.
func (service *Service) Stats(costs bool) Stats {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	known, today := service.ledger, service.today()
	stats := Stats{Drawn: known.Drawn, Failed: known.Failed, PerDay: service.perDay, LeftToday: service.perDay}
	if known.Day == today {
		stats.DrawnToday = known.DrawnToday
	}
	if service.day == today {
		stats.LeftToday = max(0, service.perDay-service.started)
	}
	if costs {
		stats.Costs = &Costs{Spent: known.Spent, Since: known.Since, Notes: append([]Note{}, known.Notes...)}
	}
	return stats
}

// settle records a finished job. The caller holds the mutex.
func (service *Service) settle(address string, job *job, drawn bool, failure error) {
	known := &service.ledger
	if today := service.today(); known.Day != today {
		known.Day, known.DrawnToday = today, 0
	}
	if drawn {
		known.Drawn++
		known.DrawnToday++
	}
	if failure != nil {
		known.Failed++
		if !job.safeNotes {
			job.note("рисунок не получился", failure)
		}
	}
	known.Spent += job.spent
	if len(job.problems) > 0 {
		known.Notes = slices.Insert(known.Notes, 0, Note{At: service.now().UTC(), Address: address, Problems: job.problems})
		known.Notes = known.Notes[:min(len(known.Notes), maxNotes)]
	}
	data, err := json.MarshalIndent(known, "", "  ")
	if err == nil {
		err = write(service.ledgerFile(), data)
	}
	if err != nil {
		log.Printf("statistics of the drawings: %v", err)
	}
}

// job is a Studio that counts what one drawing costs and collects what went
// wrong. Failed requests are not billed.
type job struct {
	Studio
	spent                                          float64
	problems                                       []string
	diagnostics                                    []diagnostic
	terminalStage                                  string
	insufficientReason                             string
	promptRunes, promptUTF8Bytes, promptUTF16Units int
	safeNotes                                      bool
	licensedOnly                                   bool
	retryQuota                                     bool
	retried                                        bool
	currentStage                                   Stage
	geometryCanary                                 bool
	canaryStageErr                                 error
	canaryStudies, canaryPaints                    int
}

func (job *job) note(what string, err error) {
	if err == nil {
		return
	}
	job.diagnostics = append(job.diagnostics, noteDiagnostic(what, err))
	if job.safeNotes {
		return
	}
	text := []rune(oneLine(what + ": " + err.Error()))
	job.problems = append(job.problems, string(text[:min(len(text), 900)]))
}

func (job *job) pay(cost float64, err error) {
	if err == nil {
		job.spent += cost
	}
}

// A returned 429 with an explicit quota code and a short Retry-After
// is a rejected request, not an unknown completion. Retry at most once per
// drawing job, never on timeouts, moderation, 400, 5xx or connection errors.
func retryRejected[T any](ctx context.Context, job *job, call func() (T, error)) (T, error) {
	result, err := call()
	var status *statusError
	if !job.retryQuota || job.retried || !errors.As(err, &status) || status.code != 429 ||
		(status.providerCode != "resource_exhausted" && status.providerCode != "rate_limit_exceeded") ||
		status.retryAfter <= 0 || status.retryAfter > 15*time.Second {
		return result, err
	}
	job.retried = true
	// Do not schedule a retry that cannot begin before the job expires.
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= status.retryAfter {
		return result, err
	}
	if ctx.Err() != nil {
		return result, err
	}
	job.diagnostics = append(job.diagnostics, diagnose(string(job.currentStage), err))
	timer := time.NewTimer(status.retryAfter)
	defer timer.Stop()
	select {
	case <-timer.C:
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return call()
	case <-ctx.Done():
		return result, ctx.Err()
	}
}

func (job *job) FindPhotos(ctx context.Context, query string) ([]WebPhoto, error) {
	if job.licensedOnly || job.geometryCanary {
		return nil, nil
	}
	found, err := retryRejected(ctx, job, func() ([]WebPhoto, error) { return job.Studio.FindPhotos(ctx, query) })
	job.pay(findCost, err)
	return found, err
}
func (job *job) Study(ctx context.Context, prompt string, photos [][]byte) (string, error) {
	if job.geometryCanary {
		if job.canaryStageErr != nil {
			return "", job.canaryStageErr
		}
		if e := ctx.Err(); e != nil {
			return "", e
		}
		if job.canaryStudies >= 2 || len(photos) != 1 {
			return "", errCanaryCallLimit
		}
		job.canaryStudies++
		job.retryQuota = false
	}
	answer, err := retryRejected(ctx, job, func() (string, error) { return job.Studio.Study(ctx, prompt, photos) })
	job.pay(studyCost, err)
	return answer, err
}
func (job *job) Research(ctx context.Context, prompt string) (string, []string, error) {
	if job.geometryCanary {
		return "", nil, errCanaryCallLimit
	}
	type result struct {
		answer  string
		sources []string
	}
	reply, err := retryRejected(ctx, job, func() (result, error) {
		answer, sources, err := job.Studio.Research(ctx, prompt)
		return result{answer, sources}, err
	})
	job.pay(researchCost, err)
	return reply.answer, reply.sources, err
}
func (job *job) Review(ctx context.Context, prompt string) (string, error) {
	if job.geometryCanary {
		return "", errCanaryCallLimit
	}
	answer, err := retryRejected(ctx, job, func() (string, error) { return job.Studio.Review(ctx, prompt) })
	job.pay(reviewCost, err)
	return answer, err
}
func (job *job) Paint(ctx context.Context, prompt string) ([]byte, error) {
	if job.geometryCanary {
		if job.canaryStageErr != nil {
			return nil, job.canaryStageErr
		}
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if job.canaryPaints >= 1 || job.canaryStudies != 2 {
			return nil, errCanaryCallLimit
		}
		job.canaryPaints++
		job.retryQuota = false
	}

	job.promptRunes = utf8.RuneCountInString(prompt)
	job.promptUTF8Bytes = len(prompt)
	job.promptUTF16Units = len(utf16.Encode([]rune(prompt)))
	picture, err := retryRejected(ctx, job, func() ([]byte, error) { return job.Studio.Paint(ctx, prompt) })
	job.pay(paintCost, err)
	return picture, err
}

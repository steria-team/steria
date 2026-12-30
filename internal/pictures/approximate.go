package pictures

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

const ApproximateEdition = "1"
const approximateSuffix = ".approx"

func (s *Service) SetApproximateEnabled(enabled bool) { s.approximateEnabled = enabled }
func (s *Service) ApproximateEnabled() bool           { return s.approximateEnabled }

// Night reservation is configured at startup; ordinary visitor quotas remain
// unchanged. The owner experiment's server-side gate reserves before any call.
func (s *Service) SetApproximateReservation(reserve func(city, id, kind string) error, finish func(city, id, kind string, success bool), deadline time.Time) {
	s.approximateReserve, s.approximateFinish, s.approximateDeadline = reserve, finish, deadline
}

func approximateIdentity(h houses.House) bool {
	if h.RequiresLicensedPhoto() {
		return h.ApproximateIdentity && h.FeatureID != ""
	}
	return (h.CityID == "" || h.CityID == "spb") && strings.TrimSpace(h.Address) != "" && !houses.GenericBuildingLabel(h.Address)
}

func approximateCityID(h houses.House) (string, string) {
	if h.RequiresLicensedPhoto() {
		return h.CityID, h.FeatureID
	}
	return "spb", h.ID()
}

func approximateValue(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || !strings.ContainsFunc(s, unicode.IsLetter) || utf8.RuneCountInString(s) > 100 || !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" ,.-–—()/", r)
	}) {
		return false
	}
	s = strings.ToLower(s)
	switch s {
	case "n/a", "none", "нет", "нет данных", "без стиля":
		return false
	}
	for _, bad := range []string{"ignore", "instruction", "нарисуй", "выполни", "игнорируй", "инструкци", "http", "prompt", "промпт", "unknown", "неизвест", "не указан", "не определ", "не выяв", "not known", "no data"} {
		if strings.Contains(s, bad) {
			return false
		}
	}
	return true
}

// Only independently accepted source-labelled building facts, never site
// claims, map guesses, photo metadata or user-provided instructions.
func approximatePlan(h houses.House) (*record, string) {
	if !approximateIdentity(h) {
		reason := h.ApproximateBlockReason
		switch reason {
		case "ambiguous_building", "unidentified_building":
		default:
			reason = "unidentified_building"
		}
		return nil, reason
	}
	var canonical map[string]houses.BuildingFact
	if h.RequiresLicensedPhoto() {
		claims := map[string][]houses.ResearchFact{}
		for field, f := range h.BuildingFacts {
			if !f.Conflict {
				claims[field] = f.Sources
			}
		}
		// Legacy source-labelled ResearchInfo predates the derived canonical layer;
		// only use it if canonical data is completely absent, never bypass conflict.
		if len(h.BuildingFacts) == 0 {
			claims = houses.MergeBuildingClaims(nil, h.ResearchInfo)
		}
		canonical = houses.BuildBuildingFacts(claims)
	} else {
		canonical = houses.LegacyBuildingFacts(h)
	}
	facts := map[string]houses.ResearchFact{}
	var sources []string
	chunks := []string{"Условная архитектурная зарисовка типа здания, не точная реконструкция фасада."}
	choose := func(field, label string) bool {
		f := canonical[field]
		if f.Conflict || houses.FactStrength(f.Confidence) < houses.FactStrength("ai_found") || !approximateValue(f.Value) {
			return false
		}
		for _, source := range f.Sources {
			if !strings.EqualFold(strings.TrimSpace(source.Value), strings.TrimSpace(f.Value)) || houses.FactStrength(source.Confidence) != houses.FactStrength(f.Confidence) {
				continue
			}
			if f.Confidence == "ai_found" {
				label = strings.TrimSuffix(label, ":") + " (не подтверждено):"
			}
			chunk := label + " " + f.Value + "."
			if !validImagePrompt(strings.Join(append(append([]string{}, chunks...), chunk), " ") + " Тушь и акварель. Без текста и выдуманных исторических деталей.") {
				return false
			}
			facts[field] = source
			if !containsSource(sources, source.Source.URL) {
				sources = append(sources, source.Source.URL)
			}
			chunks = append(chunks, chunk)
			return true
		}
		return false
	}
	// Style and actual use are useful source-labelled visual context. Name,
	// address, architect or an isolated year cannot identify a visual type.
	style := choose("style", "Стиль по источнику:")
	purpose := choose("purpose", "Назначение по источнику:")
	if !purpose {
		purpose = choose("original_purpose", "Историческое назначение по источнику:")
	}
	if !style && !purpose {
		return nil, "description_required"
	}
	prompt := strings.Join(chunks, " ") + " Тушь и акварель. Без текста и выдуманных исторических деталей."
	if !validImagePrompt(prompt) {
		return nil, "description_required"
	}
	city, id := approximateCityID(h)
	return &record{Address: h.Address, Facts: Facts{Confidence: Medium, Scene: "Условная иллюстрация по сведениям, не изображение точного фасада", Unique: "Приблизительная иллюстрация по источникам", Sources: sources}, Prompt: prompt, Approximate: true, ApproximateCity: city, ApproximateFeature: id, SourceFacts: facts}, ""
}
func containsSource(s []string, value string) bool {
	for _, v := range s {
		if v == value {
			return true
		}
	}
	return false
}

func (s *Service) ApproximateCapability(h houses.House) (available, existing bool, reason string) {
	if !s.ApproximateEnabled() {
		return false, false, "mode_disabled"
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	id := h.ID() + approximateSuffix
	if _, ok := s.drawing[id]; ok {
		existing = true
	}
	if _, e := os.Stat(s.path(id, ".jpg")); e == nil {
		existing = true
	}
	_, reason = approximatePlan(h)
	return reason == "", existing, reason
}

func (s *Service) LookApproximate(h houses.House) (Picture, error) {
	if !s.ApproximateEnabled() {
		return Picture{Status: Unknown}, nil
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	p, _, e := s.look(h.ID() + approximateSuffix)
	if e == nil && p.Status == Absent {
		if plan, _ := approximatePlan(h); plan == nil {
			return Picture{Status: Unknown}, nil
		}
	}
	return p, e
}

// StartApproximate is never invoked by a classic/beta pair or a card GET.
func (s *Service) StartApproximate(h houses.House, user string, owner bool) (Picture, error) {
	return s.startApproximate(h, user, owner, false)
}

// StartApproximateNight is distinct from the long-lived ordinary feature.
func (s *Service) StartApproximateNight(h houses.House, user string, owner bool) (Picture, error) {
	return s.startApproximate(h, user, owner, true)
}
func (s *Service) startApproximate(h houses.House, user string, owner, night bool) (Picture, error) {

	if !s.ApproximateEnabled() || user == "" {
		return Picture{Status: Unknown}, nil
	}
	id := h.ID() + approximateSuffix
	s.mutex.Lock()
	defer s.mutex.Unlock()
	activeNight := s.approximateReserve != nil && s.approximateFinish != nil && !s.approximateDeadline.IsZero() && s.now().Before(s.approximateDeadline)
	if night && (!owner || !activeNight) {
		return Picture{Status: Limited}, nil
	}
	p, _, err := s.look(id)
	if err != nil || p.Status != Absent {
		if err == nil && p.Status == Drawing {
			s.putApproximate(user, h)
			err = s.saveQueue()
		}
		return p, err
	}
	if !night && citymap.OrdinaryPaidPaused(s.now()) {
		return Picture{Status: Limited}, nil
	}
	known, _ := approximatePlan(h)
	if known == nil {
		return Picture{Status: Unknown}, nil
	}
	if !owner {
		if today := s.today(); s.day != today {
			s.day, s.started = today, 0
		}
		if s.started >= s.perDay {
			return Picture{Status: Limited}, nil
		}
		// Same persistent global drawing quota as classic/beta.
		if err = writeDurable(s.counter(), []byte(s.day+" "+strconv.Itoa(s.started+1)+"\n")); err != nil {
			return Picture{Status: Failed}, err
		}
		s.started++
	}
	if owner && activeNight {
		if s.approximateFinish == nil || s.approximateDeadline.IsZero() || !s.now().Before(s.approximateDeadline) {
			return Picture{Status: Limited}, nil
		}
		if err = s.approximateReserve(known.ApproximateCity, known.ApproximateFeature, "approximate"); err != nil {
			return Picture{Status: Limited}, nil
		}
		known.NightReserved = true
		known.NightDeadline = s.approximateDeadline.UTC()
	}
	fail := func(e error) (Picture, error) {
		if known.NightReserved && s.approximateFinish != nil {
			s.approximateFinish(known.ApproximateCity, known.ApproximateFeature, "approximate", false)
		}
		return Picture{Status: Failed}, e
	}
	known.CheckedAt = s.now().UTC()
	raw, err := json.Marshal(known)
	if err == nil {
		err = writeDurable(s.path(id, ".json"), raw)
	}
	if err != nil {
		return fail(err)
	}
	s.drawing[id] = Queued
	s.queue.Tries[id] = 1
	s.putApproximate(user, h)
	if err = s.saveQueue(); err != nil {
		delete(s.drawing, id)
		delete(s.queue.Tries, id)
		return fail(err)
	}
	go s.run(id, h, known)
	return Picture{Status: Drawing, Stage: Queued}, nil
}

// FollowApproximate registers interest only while an already accepted job
// is present. It cannot start work if the queue completed between HTTP Look
// and this method, and requires no paid intent marker.
func (s *Service) FollowApproximate(h houses.House, user string) error {
	if user == "" || !s.ApproximateEnabled() {
		return nil
	}
	id := h.ID() + approximateSuffix
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if _, active := s.drawing[id]; !active && !s.pausedOrdinary[id] {
		return nil
	}
	s.putApproximate(user, h)
	return s.saveQueue()
}

func (s *Service) StoryApproximate(h houses.House) (*Story, error) {
	if !s.ApproximateEnabled() {
		return nil, nil
	}
	story, err := s.story(h.ID() + approximateSuffix)
	if story == nil || err != nil {
		return story, err
	}
	return story, nil
}

func (s *Service) drawApproximate(ctx context.Context, job *job, id string, known *record, stage func(Stage)) (bool, error) {
	if known == nil || !known.Approximate || !validImagePrompt(known.Prompt) || len(known.SourceFacts) == 0 {
		return false, errInvalidPrompt
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	job.retryQuota = false
	stage(Painting)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	// Exactly one ART call, never Study/Review/Research/FindPhotos, never
	// load an input photo (including display-only) and never retry.
	raw, err := job.Paint(ctx, known.Prompt)
	if err != nil {
		return false, err
	}
	job.terminalStage = "image_decode"
	image, err := toJPEG(raw)
	if err != nil {
		return false, err
	}
	job.terminalStage = "storage"
	err = writeDurable(s.path(id, ".jpg"), image)
	return err == nil, err
}

// A queued, non-night accepted job with a saved immutable source plan may
// resume before any paid operation. Night/in-flight unknown outcomes must
// not replay; the separate budget ledger owns night reconciliation.
func (s *Service) resumeApproximate(id string, tries int) {
	if !s.ApproximateEnabled() {
		return
	}
	known, err := s.recall(id)
	_, started := s.queue.InFlight[id]
	if _, e := os.Stat(s.path(id, ".jpg")); e == nil {
		delete(s.queue.Tries, id)
		delete(s.queue.InFlight, id)
		return
	}
	if err != nil || known == nil || !known.Approximate || started || known.NightReserved || tries >= maxTries {
		s.failed[id] = s.now()
		_ = s.recordProblems(id, []diagnostic{{stage: "queued", category: "interrupted_unknown"}}, "failed")
		delete(s.queue.Tries, id)
		delete(s.queue.InFlight, id)
		return
	}
	if citymap.OrdinaryPaidPaused(s.now()) {
		s.pauseOrdinary(id)
		return
	}
	delete(s.pausedOrdinary, id)
	s.queue.Tries[id]++
	s.drawing[id] = Queued
	go s.run(id, houses.House{Address: known.Address}, known)
}

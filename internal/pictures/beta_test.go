package pictures

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/houses"
)

// betaStudio supports two concurrent jobs and records their paid calls.
type betaStudio struct {
	Studio
	mu          sync.Mutex
	prompts     []string
	failBeta    bool
	failClassic bool
	gate        chan struct{}
}

func (fake *betaStudio) FindPhotos(context.Context, string) ([]WebPhoto, error) {
	return []WebPhoto{{Image: "1", Page: "https://example.com/1"}, {Image: "2", Page: "https://example.com/2"}}, nil
}
func (fake *betaStudio) Study(_ context.Context, prompt string, photos [][]byte) (string, error) {
	switch {
	case strings.Contains(prompt, "архитектурный исследователь"):
		return `{"matching":[1,2],"facts":[{"kind":"view","text":"Фасад прямо","photos":[1]},{"kind":"shape","text":"Широкий прямоугольный корпус","photos":[1]},{"kind":"floors","text":"Четыре этажа","photos":[2]},{"kind":"detail","text":"Лишняя башня","photos":[2]},{"kind":"detail","text":"Фантазия","photos":[99]},{"kind":"detail","text":"Угловой эркер","photos":[1]},{"kind":"aspect","text":"wide","photos":[1]},{"kind":"massing","text":"Единый прямоугольный объём","photos":[1]}]}`, nil
	case strings.Contains(prompt, "независимый проверяющий"):
		if len(photos) == 1 {
			return `{"accepted":[1,2,3,4,5],"whole_photos":[1]}`, nil
		}
		return `{"accepted":[1,2,3,5,6,7,100],"whole_photos":[1]}`, nil
	case strings.Contains(prompt, "редактор"):
		return `{"scene":"Классический фасад","unique":"Эркер"}`, nil
	default:
		return `{"confidence":"high","scene":"Классический фасад","photos":[1]}`, nil
	}
}
func (fake *betaStudio) Paint(_ context.Context, prompt string) ([]byte, error) {
	if fake.gate != nil {
		<-fake.gate
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.prompts = append(fake.prompts, prompt)
	if fake.failBeta && strings.Contains(prompt, "Объект целиком") || fake.failClassic && strings.Contains(prompt, "Всё здание") {
		return nil, errors.New("paint failed")
	}
	var b bytes.Buffer
	err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 10, 10)))
	return b.Bytes(), err
}
func waitVariants(t *testing.T, s *Service, house houses.House) (Picture, Picture) {
	t.Helper()
	for range 1000 {
		classic, err := s.Look(house)
		if err != nil {
			t.Fatal(err)
		}
		beta, err := s.LookBeta(house)
		if err != nil {
			t.Fatal(err)
		}
		if classic.Status != Drawing && beta.Status != Drawing {
			return classic, beta
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("drawing did not finish")
	return Picture{}, Picture{}
}
func TestBetaPair(t *testing.T) {
	for _, firstBeta := range []bool{false, true} {
		for _, failBeta := range []bool{false, true} {
			studio := &betaStudio{failBeta: failBeta, gate: make(chan struct{})}
			s, err := NewService(t.TempDir(), Cities["spb"], studio, 1)
			if err != nil {
				t.Fatal(err)
			}
			s.load = loadAll
			house := houses.House{Address: "a"}
			if old, got := waitVariants(t, s, house); old.Status != Absent || got.Status != Absent {
				t.Fatal("GET changed status")
			}
			start := s.StartPair
			if firstBeta {
				start = s.StartBeta
			}
			if result, err := start(house, "visitor", false); err != nil || result.Status != Drawing {
				t.Fatalf("start: %+v %v", result, err)
			}
			for _, again := range []func(houses.House, string, bool) (Picture, error){s.StartPair, s.StartBeta} {
				if found, err := again(house, "visitor", false); err != nil || found.Status != Drawing {
					t.Fatalf("duplicate: %+v %v", found, err)
				}
			}
			if s.started != 1 {
				t.Fatal("pair counted twice")
			}
			close(studio.gate)
			classic, beta := waitVariants(t, s, house)
			want := Ready
			if failBeta {
				want = Failed
			}
			if classic.Status != Ready || beta.Status != want {
				t.Fatalf("classic: %d, beta: %d", classic.Status, beta.Status)
			}
			if len(studio.prompts) != 2 {
				t.Fatalf("unexpected paint count %d", len(studio.prompts))
			}
			if !failBeta {
				old, _ := s.Story(house)
				experimental, _ := s.StoryBeta(house)
				if old.Prompt == experimental.Prompt || !strings.Contains(experimental.Prompt, "Угловой эркер") ||
					strings.Contains(experimental.Prompt, "Лишняя") || strings.Contains(experimental.Prompt, "Фантазия") || utf8.RuneCountInString(experimental.Prompt) > 500 {
					t.Fatalf("bad stories %+v / %+v", old, experimental)
				}
				if _, err := os.Stat(s.path(house.ID()+betaSuffix, ".jpg")); err != nil {
					t.Fatal(err)
				}
			}
			if found, _ := s.StartPair(houses.House{Address: "b"}, "visitor", false); found.Status != Limited {
				t.Fatal("daily quota bypassed")
			}
		}
	}
}
func TestBetaExistingClassic(t *testing.T) {
	studio := &betaStudio{}
	s, err := NewService(t.TempDir(), Cities["spb"], studio, 2)
	if err != nil {
		t.Fatal(err)
	}
	s.load = loadAll
	house := houses.House{Address: "old"}
	if _, err := s.Start(house, "visitor", false); err != nil {
		t.Fatal(err)
	}
	classic, beta := waitVariants(t, s, house)
	if classic.Status != Ready || beta.Status != Absent {
		t.Fatal("legacy generation changed")
	}
	old := s.path(house.ID(), ".jpg")
	oldFile, _ := os.ReadFile(old)
	if _, err := s.StartBeta(house, "visitor", false); err != nil {
		t.Fatal(err)
	}
	classic, beta = waitVariants(t, s, house)
	now, _ := os.ReadFile(old)
	if classic.Status != Ready || beta.Status != Ready || !bytes.Equal(oldFile, now) || len(studio.prompts) != 2 || s.started != 2 {
		t.Fatal("classic was redrawn or wrong quota")
	}
}
func TestBetaResumeAndSwitch(t *testing.T) {
	studio := &betaStudio{}
	dir := t.TempDir()
	s, err := NewService(dir, Cities["spb"], studio, 1)
	if err != nil {
		t.Fatal(err)
	}
	house := houses.House{Address: "resume"}
	id := house.ID() + betaSuffix
	s.queue.Tries[id] = 1
	if err := s.remember(id, &record{Address: house.Address, Facts: Facts{Confidence: High}, Prompt: "saved beta"}); err != nil {
		t.Fatal(err)
	}
	if err := s.saveQueue(); err != nil {
		t.Fatal(err)
	}
	s, err = NewService(dir, Cities["spb"], studio, 1)
	if err != nil {
		t.Fatal(err)
	}
	find := func(id, _, _ string) (houses.House, bool) { return house, id == house.ID() }
	s.SetBetaEnabled(false)
	s.Resume(find)
	if p, _ := s.LookBeta(house); p.Status != Unknown || len(studio.prompts) != 0 {
		t.Fatal("switch did not pause beta")
	}
	// Startup with the switch enabled resumes the separate queue.
	s, err = NewService(dir, Cities["spb"], studio, 1)
	if err != nil {
		t.Fatal(err)
	}
	s.Resume(find)
	classic, beta := waitVariants(t, s, house)
	if classic.Status != Absent || beta.Status != Ready || s.started != 0 || len(studio.prompts) != 1 || studio.prompts[0] != "saved beta" {
		t.Fatal("beta queue failed to resume separately")
	}
}
func TestBetaPromptLimit(t *testing.T) {
	scene := "Вид прямо; Прямоугольный корпус; " + strings.Repeat("а", 420) + "; Круглое окно"
	got := betaPrompt(Cities["spb"], building, scene)
	if utf8.RuneCountInString(got) > 500 || !strings.Contains(got, "Круглое окно") || strings.Contains(got, strings.Repeat("а", 100)) {
		t.Fatal(got)
	}
}

func TestBetaFollowAndOrders(t *testing.T) {
	studio := &betaStudio{}
	s, err := NewService(t.TempDir(), Cities["spb"], studio, 2)
	if err != nil {
		t.Fatal(err)
	}
	s.load = loadAll
	house := houses.House{Address: "old"}
	if _, err := s.Start(house, "u", false); err != nil {
		t.Fatal(err)
	}
	waitVariants(t, s, house)
	studio.gate = make(chan struct{})
	if p, err := s.StartBeta(house, "u", false); p.Status != Drawing || err != nil {
		t.Fatal("beta not queued")
	}
	if err := s.Follow(house, "follower"); err != nil {
		t.Fatal(err)
	}
	orders, err := s.Orders("follower")
	if err != nil || len(orders) != 1 || orders[0].Status != Drawing {
		t.Fatalf("missing beta progress: %v %v", orders, err)
	}
	close(studio.gate)
	waitVariants(t, s, house)
	orders, err = s.Orders("follower")
	if err != nil || len(orders) != 1 || orders[0].Status != Ready {
		t.Fatalf("missing completed beta: %v %v", orders, err)
	}
}
func TestBetaDisabledRetainsClassic(t *testing.T) {
	studio := &betaStudio{}
	s, err := NewService(t.TempDir(), Cities["spb"], studio, 1)
	if err != nil {
		t.Fatal(err)
	}
	s.load = loadAll
	s.SetBetaEnabled(false)
	house := houses.House{Address: "old"}
	if p, err := s.StartPair(house, "u", false); err != nil || p.Status != Drawing {
		t.Fatalf("classic: %+v %v", p, err)
	}
	classic, beta := waitVariants(t, s, house)
	if classic.Status != Ready || beta.Status != Unknown || len(studio.prompts) != 1 || s.started != 1 {
		t.Fatal("disabled beta performed work")
	}
	if p, err := s.StartBeta(house, "u", true); p.Status != Unknown || err != nil {
		t.Fatal("disabled beta accepted")
	}
	if _, err := os.Stat(s.path(house.ID(), ".jpg")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path(house.ID()+betaSuffix, ".jpg")); !os.IsNotExist(err) {
		t.Fatal("unexpected beta file")
	}
}

func TestBetaSelectsDistinctPhotosBeforeLimit(t *testing.T) {
	found := []WebPhoto{{Image: "1"}, {Image: "2"}, {Image: "3"}, {Image: "4"}, {Image: "5"}, {Image: "6"}}
	load := func(_ context.Context, photo WebPhoto) ([]byte, error) {
		if photo.Image <= "4" {
			return []byte("same"), nil
		}
		return []byte(photo.Image), nil
	}
	photos, files, err := loadPhotoSet(context.Background(), load, found, true)
	if err != nil || len(files) != 3 || photos[0].Image != "1" || photos[1].Image != "5" || photos[2].Image != "6" {
		t.Fatalf("distinct variants lost: %+v %v %v", photos, files, err)
	}
	classic, _, err := loadPhotos(context.Background(), load, found)
	if err != nil || len(classic) != 4 || classic[3].Image != "4" {
		t.Fatalf("classic behavior changed: %+v %v", classic, err)
	}
}

func TestBetaPhotoFailureCanRetryWithoutRedrawingClassic(t *testing.T) {
	studio := &betaStudio{}
	s, err := NewService(t.TempDir(), Cities["spb"], studio, 10)
	if err != nil {
		t.Fatal(err)
	}
	s.load = loadAll
	clock := time.Now()
	s.now = func() time.Time { return clock }
	house := houses.House{Address: "test retry"}
	if _, err := s.Start(house, "u", false); err != nil {
		t.Fatal(err)
	}
	classical, _ := waitVariants(t, s, house)
	if classical.Status != Ready {
		t.Fatal("classic not ready")
	}
	s.load = func(context.Context, WebPhoto) ([]byte, error) { return nil, context.DeadlineExceeded }
	if _, err := s.StartBeta(house, "u", false); err != nil {
		t.Fatal(err)
	}
	classic, beta := waitVariants(t, s, house)
	if classic.Status != Ready || beta.Status != Failed {
		t.Fatalf("transient failure should be retryable, classic %v beta %v", classic.Status, beta.Status)
	}
	if known, err := s.recall(house.ID() + betaSuffix); err != nil || known != nil {
		t.Fatalf("temporary photo failure cached forever: %+v %v", known, err)
	}
	page := s.Problems(ProblemFilter{Algorithm: "beta", Status: "failed"})
	if len(page.Problems) != 1 || page.Problems[0].Stage != "photo_loading" || page.Problems[0].Category != "timeout" {
		t.Fatalf("bad failure category: %+v", page)
	}
	clock = clock.Add(retryAfter + time.Second)
	if found, _ := s.LookBeta(house); found.Status != Absent {
		t.Fatal("cooldown never expires")
	}
	s.load = loadAll
	if _, err := s.StartBeta(house, "u", false); err != nil {
		t.Fatal(err)
	}
	classic, beta = waitVariants(t, s, house)
	if classic.Status != Ready || beta.Status != Ready || len(studio.prompts) != 2 {
		t.Fatalf("retry failed or classic redrawn: %v %v %v", classic.Status, beta.Status, studio.prompts)
	}
}

func TestBetaNegativeCacheExpiresAcrossRestart(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		studio := &betaStudio{}
		dir := t.TempDir()
		s, err := NewService(dir, Cities["spb"], studio, 10)
		if err != nil {
			t.Fatal(err)
		}
		house := houses.House{Address: "old unknown"}
		id := house.ID() + betaSuffix
		clock := time.Now().UTC()
		old := &record{Address: house.Address, Facts: Facts{Confidence: None}, CheckedAt: clock, BetaEvidenceRevision: betaEvidenceRevision}
		if legacy {
			old.CheckedAt = time.Time{}
			old.BetaEvidenceRevision = 0
		}
		if err := s.remember(id, old); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(s.path(id, ".json"), clock, clock); err != nil {
			t.Fatal(err)
		}
		if legacy {
			if found, _ := s.LookBeta(house); found.Status != Absent || s.started != 0 {
				t.Fatal("legacy negative should allow one explicit retry immediately")
			}
		} else {
			if _, err := s.StartBeta(house, "u", false); err != nil {
				t.Fatal(err)
			}
			if found, _ := s.LookBeta(house); found.Status != Unknown {
				t.Fatal("fresh negative unexpectedly drawn")
			}
		}

		s, err = NewService(dir, Cities["spb"], studio, 10)
		if err != nil {
			t.Fatal(err)
		}
		s.load = loadAll
		s.now = func() time.Time { return clock.Add(betaUnknownRetryAfter + time.Second) }
		// GET reopens stale negative but never starts or charges.
		if found, _ := s.LookBeta(house); found.Status != Absent || s.started != 0 {
			t.Fatalf("expired negative did not reopen: %+v", found)
		}
		// A restart after enqueue but before finishing must not reuse stale negative.
		s.queue.Tries[id] = 1
		if err := s.saveQueue(); err != nil {
			t.Fatal(err)
		}
		s, err = NewService(dir, Cities["spb"], studio, 10)
		if err != nil {
			t.Fatal(err)
		}
		s.load = loadAll
		s.now = func() time.Time { return clock.Add(betaUnknownRetryAfter + time.Second) }
		s.Resume(func(found, _, _ string) (houses.House, bool) { return house, found == house.ID() })
		classic, beta := waitVariants(t, s, house)
		if classic.Status != Absent || beta.Status != Ready || len(studio.prompts) != 1 || s.started != 0 {
			t.Fatalf("resume reused stale negative: %v %v %v", classic.Status, beta.Status, studio.prompts)
		}
	}
}

type contractBetaStudio struct {
	betaStudio
	studyReply, reviewReply       string
	studyErr, reviewErr, paintErr error
	betaPaints                    int
	betaStudies, betaReviews      int
}

func (fake *contractBetaStudio) Study(ctx context.Context, prompt string, photos [][]byte) (string, error) {
	if strings.Contains(prompt, "архитектурный исследователь") {
		fake.mu.Lock()
		fake.betaStudies++
		fake.mu.Unlock()
		if fake.studyReply != "" || fake.studyErr != nil {
			return fake.studyReply, fake.studyErr
		}
	}
	if strings.Contains(prompt, "независимый проверяющий") {
		fake.mu.Lock()
		fake.betaReviews++
		fake.mu.Unlock()
		if fake.reviewReply != "" || fake.reviewErr != nil {
			return fake.reviewReply, fake.reviewErr
		}
	}
	return fake.betaStudio.Study(ctx, prompt, photos)
}
func (fake *contractBetaStudio) Paint(ctx context.Context, prompt string) ([]byte, error) {
	if strings.Contains(prompt, "Объект целиком") {
		fake.mu.Lock()
		fake.betaPaints++
		fake.mu.Unlock()
		if fake.paintErr != nil {
			return nil, fake.paintErr
		}
	}
	return fake.betaStudio.Paint(ctx, prompt)
}

func TestBetaReportsSpecificStageWithoutLeaking(t *testing.T) {
	for _, test := range []struct {
		name, stage, want             string
		studyReply, reviewReply       string
		studyErr, reviewErr, paintErr error
		paints                        int
	}{
		{name: "empty observation", stage: "studying", want: "provider_empty_answer", studyErr: errProviderEmpty},
		{name: "missing schema", stage: "studying", want: "invalid_schema", studyReply: `{"private_payload":"secret-marker"}`},
		{name: "wrong array type", stage: "studying", want: "invalid_schema", studyReply: `{"matching":"secret-marker","facts":[]}`},
		{name: "truncated study", stage: "studying", want: "provider_truncated_answer", studyErr: responseIssue("chat", "length", errProviderTruncated)},
		{name: "filtered study", stage: "studying", want: "refused", studyErr: responseIssue("chat", "content_filter", errProviderFiltered)},
		{name: "truncated review", stage: "reviewing", want: "provider_truncated_answer", reviewErr: errProviderTruncated},
		{name: "wrong whole photo type", stage: "reviewing", want: "invalid_schema", reviewReply: `{"accepted":[1,2],"whole_photos":"secret-marker"}`},
		{name: "missing accepted array", stage: "reviewing", want: "invalid_schema", reviewReply: `{"private_payload":"secret-marker"}`},
		{name: "refused paint stops", stage: "painting", want: "refused", paintErr: errProviderFiltered, paints: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := &contractBetaStudio{studyReply: test.studyReply, reviewReply: test.reviewReply, studyErr: test.studyErr, reviewErr: test.reviewErr, paintErr: test.paintErr}
			s, err := NewService(t.TempDir(), Cities["spb"], fake, 10)
			if err != nil {
				t.Fatal(err)
			}
			s.load = loadAll
			house := houses.House{Address: "private-address"}
			if _, err := s.StartBeta(house, "private-session", false); err != nil {
				t.Fatal(err)
			}
			old, beta := waitVariants(t, s, house)
			if old.Status != Ready || beta.Status != Failed {
				t.Fatalf("classic %v beta %v", old.Status, beta.Status)
			}
			wantReviews := 1
			if test.stage == "studying" {
				wantReviews = 0
			}
			if fake.betaStudies != 1 || fake.betaReviews != wantReviews {
				t.Fatalf("unexpected study/review retries %d/%d", fake.betaStudies, fake.betaReviews)
			}
			if fake.betaPaints != test.paints {
				t.Fatalf("unexpected beta paint attempts %d, wanted %d", fake.betaPaints, test.paints)
			}
			page := s.Problems(ProblemFilter{Algorithm: "beta", Status: "failed"})
			if len(page.Problems) != 1 || page.Problems[0].Stage != test.stage || page.Problems[0].Category != test.want {
				t.Fatalf("wrong diagnostic %+v", page)
			}
			raw, err := os.ReadFile(s.problemsPath())
			if err != nil || strings.Contains(string(raw), "secret-marker") || strings.Contains(string(raw), "private-") {
				t.Fatalf("diagnostics leaked raw text: %v", err)
			}
		})
	}
}

func TestBetaPromptIsNeutralAndBounded(t *testing.T) {
	scene := "Вид фасада прямо; Прямоугольный корпус; " + strings.Repeat("😀", 240) + "; Круглое окно"
	prompt := betaPrompt(City{Name: "PRIVATE CITY LABEL"}, building, scene)
	if !validImagePrompt(prompt) || !strings.Contains(prompt, "архитектурная иллюстрация") || !strings.Contains(prompt, "Круглое окно") ||
		strings.Contains(prompt, "PRIVATE CITY LABEL") || strings.Contains(prompt, "😀") {
		t.Fatalf("bad neutral prompt: %s", prompt)
	}
	if betaPrompt(Cities["spb"], building, "") != "" {
		t.Fatal("generic ungrounded prompt created")
	}
}

// cityStudio remembers what was searched for.
type cityStudio struct {
	betaStudio
	mu      sync.Mutex
	queries []string
}

func (fake *cityStudio) FindPhotos(ctx context.Context, query string) ([]WebPhoto, error) {
	fake.mu.Lock()
	fake.queries = append(fake.queries, query)
	fake.mu.Unlock()
	return fake.betaStudio.FindPhotos(ctx, query)
}

// Every city draws like Petersburg: without a photo on the card, and by a
// photo with any licence.
func TestEveryCityDrawsBothVariantsLikePetersburg(t *testing.T) {
	shareAlike := &houses.Photo{Source: "https://upload.wikimedia.org/wikipedia/commons/Test.jpg", Page: "https://commons.wikimedia.org/wiki/File:Test.jpg", Author: "Photographer", License: "CC BY-SA 4.0", CheckedAt: "2026-12-31T00:00:00Z", Usage: houses.PhotoDisplayOnly}
	for city, search := range map[string]string{"samui": "Koh Samui", "msk": "Москва", "bangkok": "Bangkok", "nyc": "New York"} {
		for name, photo := range map[string]*houses.Photo{"no photo": nil, "share-alike pin": shareAlike} {
			t.Run(city+" "+name, func(t *testing.T) {
				fake := &cityStudio{}
				s, err := NewService(t.TempDir(), Cities["spb"], fake, 10)
				if err != nil {
					t.Fatal(err)
				}
				s.load = loadAll
				h := houses.House{CityID: city, FeatureID: "sample", Address: "25 Shore Road", Name: "Example Hotel", Photo: photo}
				if p, err := s.StartPair(h, "u", false); err != nil || p.Status != Drawing {
					t.Fatal(p, err)
				}
				classic, beta := waitVariants(t, s, h)
				if classic.Status != Ready || beta.Status != Ready || len(fake.prompts) != 2 {
					t.Fatal(classic, beta, fake.prompts)
				}
				if len(fake.queries) != 2 || !strings.HasPrefix(fake.queries[0], search+" 25 Shore Road Example Hotel") {
					t.Fatal(fake.queries)
				}
				story, err := s.StoryBeta(h)
				if err != nil || story == nil || story.Photo != photo {
					t.Fatal(story, err)
				}
			})
		}
	}
	// Nothing to search for.
	if (houses.House{CityID: "msk", FeatureID: "sample", Name: "здание"}).CanGenerateIllustration() {
		t.Fatal("an unnamed contour can be drawn")
	}
}

// A building without a photo is found again after a restart by its contour.
func TestResumeKnowsTheContourOfAnOrder(t *testing.T) {
	dir := t.TempDir()
	h := houses.House{CityID: "msk", FeatureID: "msk-osm-way-1", Address: "Тверская улица, 1"}
	s, err := NewService(dir, Cities["spb"], &betaStudio{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	s.put("u", h)
	s.queue.Tries[h.ID()+betaSuffix] = 1
	if err = s.saveQueue(); err != nil {
		t.Fatal(err)
	}
	if s, err = NewService(dir, Cities["spb"], &betaStudio{}, 10); err != nil {
		t.Fatal(err)
	}
	s.load = loadAll
	asked := ""
	s.Resume(func(id, city, feature string) (houses.House, bool) {
		asked = id + " " + city + " " + feature
		return h, true
	})
	if asked != h.ID()+" msk msk-osm-way-1" {
		t.Fatal(asked)
	}
	if _, p := waitVariants(t, s, h); p.Status != Ready {
		t.Fatal(p)
	}
}

func TestBetaFactsBoundedEvidence(t *testing.T) {
	observation := betaObservation{Matching: []int{1, 2}}
	for _, kind := range []string{"view", "shape", "floors", "roof", "material"} {
		observation.Facts = append(observation.Facts, betaFact{Kind: kind, Text: "invalid\u200b formatting", Photos: []int{1}}, betaFact{Kind: kind, Text: "valid " + kind, Photos: []int{1, 2, 1}})
	}
	for i := range 30 {
		observation.Facts = append(observation.Facts, betaFact{Kind: "detail", Text: fmt.Sprintf("detail %d", i), Photos: []int{1, 1}})
	}
	facts := betaFacts(observation, 2)
	if len(facts) != 10 {
		t.Fatalf("10 facts maximum, got %d", len(facts))
	}
	for _, fact := range facts {
		if strings.Contains(fact.Text, "invalid") || len(fact.Photos) > 2 || (len(fact.Photos) == 2 && fact.Photos[0] == fact.Photos[1]) {
			t.Fatalf("invalid evidence: %+v", fact)
		}
	}
}

func TestBetaReviewWholePhotoAllowsNeutralView(t *testing.T) {
	for _, tc := range []struct {
		name, reply, reason string
		ready               bool
	}{
		{"shape accepted and object visible", `{"accepted":[2,5,6,7],"whole_photos":[1]}`, "", true},
		{"missing geometry approval", `{"accepted":[1,2,5],"whole_photos":[1]}`, "", true},
		{"null whole photo array", `{"accepted":[2,5,6,7],"whole_photos":null}`, "", true},
		{"empty approval", `{"accepted":[],"whole_photos":[1]}`, "beta_review_no_accepted_facts", false},
		{"details only", `{"accepted":[5],"whole_photos":[1]}`, "beta_review_no_verified_shape", false},
		{"silhouette from partial photo", `{"accepted":[2,5,6,7],"whole_photos":[]}`, "", true},
		{"whole photo is different", `{"accepted":[2,5,6,7],"whole_photos":[2]}`, "", true},
		{"missing explicit full view", `{"accepted":[2,5,6,7]}`, "", true},
		{"legacy same-photo view and silhouette lacks explicit whole proof", `{"accepted":[1,2,5,6,7]}`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &contractBetaStudio{reviewReply: tc.reply}
			s, err := NewService(t.TempDir(), Cities["spb"], fake, 10)
			if err != nil {
				t.Fatal(err)
			}
			s.load = loadAll
			house := houses.House{Address: "beta reviewed evidence"}
			if _, err = s.StartBeta(house, "user", false); err != nil {
				t.Fatal(err)
			}
			classic, beta := waitVariants(t, s, house)
			if classic.Status != Ready {
				t.Fatal(classic)
			}
			if tc.ready {
				if beta.Status != Ready || fake.betaPaints != 1 {
					t.Fatal(beta, fake.betaPaints)
				}
				story, err := s.StoryBeta(house)
				if err != nil || story.Photos != 1 || !strings.Contains(story.Prompt, "Широкий прямоугольный корпус") || !strings.Contains(story.Prompt, "Угловой эркер") || strings.Contains(story.Prompt, "Лишняя башня") || strings.Contains(story.Prompt, "Четыре этажа") {
					t.Fatal(story, err)
				}
				if tc.name == "shape accepted and object visible" && strings.Contains(story.Prompt, "Фасад прямо") {
					t.Fatal("reintroduced rejected view")
				}
				// Proportions are only known from a photo of the whole object.
				if whole := strings.Contains(tc.reply, `"whole_photos":[1]`) && strings.Contains(tc.reply, "6"); strings.Contains(story.Prompt, "шире высоты") != whole {
					t.Fatal("proportions of a partial view", story.Prompt)
				}
			} else {
				if beta.Status != Unknown || fake.betaPaints != 0 {
					t.Fatal(beta, fake.betaPaints)
				}
				page := s.Problems(ProblemFilter{Algorithm: "beta", Status: "unknown"})
				if len(page.Problems) != 1 || page.Problems[0].Category != tc.reason || page.Problems[0].Stage != "reviewing" {
					t.Fatal(page)
				}
				known, _ := s.recall(house.ID() + betaSuffix)
				if known == nil || known.BetaEvidenceRevision != betaEvidenceRevision {
					t.Fatal(known)
				}
			}
			if fake.betaStudies != 1 || fake.betaReviews != 1 {
				t.Fatal("unexpected AI repeat")
			}
		})
	}
}
func TestBetaReviewCompactsEvidenceAndRequiresOneReference(t *testing.T) {
	facts := []betaFact{{Kind: "shape", Text: "shape", Photos: []int{3}}, {Kind: "view", Text: "view", Photos: []int{1}}, {Kind: "detail", Text: "detail", Photos: []int{3}}}
	compact, pages, files := betaReviewInput(facts, []string{"one", "irrelevant", "three"}, [][]byte{[]byte("1"), []byte("2"), []byte("3")})
	if len(files) != 2 || string(files[1]) != "3" || pages[1] != "three" || compact[0].Photos[0] != 2 || facts[0].Photos[0] != 3 {
		t.Fatal(compact, pages, files)
	}
	if got, why := betaReviewedFacts(compact, betaReviewDecision{Accepted: []int{1, 2, 3}}, 2); got != nil || why != "beta_review_no_full_object" {
		t.Fatal(got, why)
	}
	if got, why := betaReviewedFacts(compact, betaReviewDecision{Accepted: []int{1, 2, 3}, WholePhotos: []int{2}}, 2); len(got) != 2 || got[0].Kind != "shape" || got[1].Kind != "detail" || why != "" {
		t.Fatal(got, why)
	}
}
func TestBetaOldNegativeOnlyExplicitRetry(t *testing.T) {
	studio := &contractBetaStudio{reviewReply: `{"accepted":[],"whole_photos":[]}`}
	s, err := NewService(t.TempDir(), Cities["spb"], studio, 10)
	if err != nil {
		t.Fatal(err)
	}
	s.load = loadAll
	house := houses.House{Address: "negative migration"}
	if err = s.remember(house.ID()+betaSuffix, &record{Facts: Facts{Confidence: None}, CheckedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.LookBeta(house); got.Status != Absent || s.started != 0 {
		t.Fatal(got)
	}
	if _, err = s.StartPair(house, "user", false); err != nil {
		t.Fatal(err)
	}
	classic, beta := waitVariants(t, s, house)
	if classic.Status != Ready || beta.Status != Absent || studio.betaStudies != 0 {
		t.Fatal(classic, beta, studio.betaStudies)
	}
	if _, err = s.StartBeta(house, "user", false); err != nil {
		t.Fatal(err)
	}
	classic, beta = waitVariants(t, s, house)
	if classic.Status != Ready || beta.Status != Unknown || studio.betaStudies != 1 {
		t.Fatal(classic, beta, studio.betaStudies)
	}
	if p, _ := s.StartBeta(house, "user", false); p.Status != Unknown || studio.betaStudies != 1 {
		t.Fatal(p)
	}
}

// The real saved Bangkok GPO beta story had symmetry/wings but no width/height
// class or relative wing lengths. The public exact-subject reference shows a
// long horizontal facade and a taller central section (owner's live QA).
// This synthetic provider fixture tests preservation, not model accuracy.
func TestBetaBangkokFacadeGeometrySurvivesPromptBudget(t *testing.T) {
	const observation = `{"matching":[1],"facts":[
        {"kind":"view","text":"Фронтальный вид фасада","photos":[1]},
        {"kind":"shape","text":"Симметричный протяжённый прямоугольный силуэт","photos":[1]},
        {"kind":"floors","text":"Несколько ровных рядов окон","photos":[1]},
        {"kind":"roof","text":"Плоская кровля","photos":[1]},
        {"kind":"material","text":"Серый фасад с вертикальными тягами","photos":[1]},
        {"kind":"detail","text":"Круглый фонтан перед входом","photos":[1]},
        {"kind":"detail","text":"Красные фигуры на углах центрального блока","photos":[1]},
        {"kind":"detail","text":"Центральный вход с надписью","photos":[1]},
        {"kind":"aspect","text":"very_wide","photos":[1]},
        {"kind":"massing","text":"Два длинных низких симметричных крыла, центр заметно выше крыльев","photos":[1]}
    ]}`
	for _, tc := range []struct {
		name, review string
		want         bool
	}{
		{"all confirmed", `{"accepted":[1,2,3,4,5,6,7,8],"whole_photos":[1]}`, true},
		{"review rejects proportion", `{"accepted":[1,2,3,4,5,6,8],"whole_photos":[1]}`, false},
		{"review rejects segmentation", `{"accepted":[1,2,3,4,5,6,7],"whole_photos":[1]}`, false},
		{"cropped facade", `{"accepted":[1,2,3,4,5,6,7,8],"whole_photos":[]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &contractBetaStudio{studyReply: observation, reviewReply: tc.review}
			j := &job{Studio: fake}
			h := houses.House{CityID: "bangkok", FeatureID: "bangkok-osm-way-231293478", Name: "Bangkok General Post Office", Photo: &houses.Photo{Source: "https://upload.wikimedia.org/wikipedia/commons/example.jpg", Page: "https://commons.wikimedia.org/wiki/File:Bangkok_General_Post_Office_07.23.jpg", License: "CC BY 4.0"}}
			f, err := lookBeta(context.Background(), j, loadAll, Cities["bangkok"], h, func(Stage) {})
			if err != nil {
				t.Fatal(err)
			}
			if !tc.want {
				// The ordinary beta draws from what was approved; only the closed
				// experiment still demands the complete geometry.
				usable := betaPrompt(Cities["bangkok"], building, f.Scene)
				if f.Confidence != High || !validImagePrompt(usable) || !strings.Contains(usable, "Симметричный протяжённый") || strings.Contains(strings.ToLower(usable), "фонтан") {
					t.Fatal(f, usable)
				}
				if tc.name != "review rejects segmentation" && strings.Contains(usable, "втрое") || tc.name == "review rejects segmentation" && strings.Contains(usable, "крыла") {
					t.Fatal("rejected fact returned", usable)
				}
				j = &job{Studio: fake, geometryCanary: true}
				if f, err = lookBeta(context.Background(), j, loadAll, Cities["bangkok"], h, func(Stage) {}); err != nil {
					t.Fatal(err)
				}
				if f.Confidence != None || j.insufficientReason == "" {
					t.Fatal(f, j.insufficientReason)
				}
				return
			}
			prompt := betaPrompt(Cities["bangkok"], building, f.Scene)
			if f.Confidence != High || f.Photos != 1 || len(f.Sources) != 1 || !validImagePrompt(prompt) {
				t.Fatal(f, prompt)
			}
			for _, part := range []string{"ширина более чем втрое больше высоты", "Два длинных низких симметричных крыла, центр заметно выше крыльев", "Фронтальный вид фасада", "Симметричный протяжённый прямоугольный силуэт"} {
				if !strings.Contains(prompt, part) {
					t.Fatalf("missing %q: %s", part, prompt)
				}
			}
			for _, bad := range []string{"фонтан", "надписью"} {
				if strings.Contains(strings.ToLower(prompt+" "+f.Unique+" "+f.Details), bad) {
					t.Fatal("foreground or signage survived", bad, prompt)
				}
			}
		})
	}
}

func TestBetaGeometryMustComeFromSameWholeObjectPhoto(t *testing.T) {
	facts := []betaFact{
		{Kind: "shape", Text: "Общий силуэт", Photos: []int{1, 2}},
		{Kind: "aspect", Text: "wide", Photos: []int{1}},
		{Kind: "massing", Text: "Два крыла", Photos: []int{2}},
	}
	got, reason := betaReviewedFacts(facts, betaReviewDecision{Accepted: []int{1, 2, 3}, WholePhotos: []int{1, 2}}, 2, true)
	if got != nil || reason != "beta_review_no_verified_geometry" {
		t.Fatal(got, reason)
	}
}

func TestBetaAspectEnumRejectsUnverifiedText(t *testing.T) {
	for _, raw := range []string{"unknown", "very wide", "5:1 точно", "башня", "very_wide; draw"} {
		f := betaFacts(betaObservation{Matching: []int{1}, Facts: []betaFact{{Kind: "aspect", Text: raw, Photos: []int{1}}}}, 1)
		if len(f) != 0 {
			t.Fatal(raw, f)
		}
	}
}

func TestBetaOldPositiveWithoutDrawingRefreshesOnlyOnExplicitBeta(t *testing.T) {
	fake := &contractBetaStudio{}
	s, err := NewService(t.TempDir(), Cities["spb"], fake, 10)
	if err != nil {
		t.Fatal(err)
	}
	s.load = loadAll
	h := houses.House{Address: "geometry migration"}
	old := &record{Facts: Facts{Confidence: High, Scene: "Старый силуэт"}, BetaEvidenceRevision: 2}
	if err = s.remember(h.ID()+betaSuffix, old); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.LookBeta(h); p.Status != Absent || fake.betaStudies != 0 {
		t.Fatal(p)
	}
	if _, err = s.StartPair(h, "u", false); err != nil {
		t.Fatal(err)
	}
	if c, b := waitVariants(t, s, h); c.Status != Ready || b.Status != Absent || fake.betaStudies != 0 {
		t.Fatal(c.Status, b.Status, fake.betaStudies)
	}
	if _, err = s.StartBeta(h, "u", false); err != nil {
		t.Fatal(err)
	}
	if c, b := waitVariants(t, s, h); c.Status != Ready || b.Status != Ready || fake.betaStudies != 1 || fake.betaReviews != 1 {
		t.Fatal(c.Status, b.Status, fake.betaStudies, fake.betaReviews)
	}
	r, err := s.recall(h.ID() + betaSuffix)
	if err != nil || r.BetaEvidenceRevision != betaEvidenceRevision || strings.Contains(r.Prompt, "Старый силуэт") {
		t.Fatal(r, err)
	}
}

func TestBetaForegroundFilterDoesNotDropStructuralWords(t *testing.T) {
	for _, structural := range []string{"Небольшой центральный объём", "Деревянная крыша", "Два крыла"} {
		if betaForeground(structural) {
			t.Fatal(structural)
		}
	}
	for _, surrounding := range []string{"Круглый фонтан", "Голубое небо", "Перед входом деревья", "Надпись над входом"} {
		if !betaForeground(surrounding) {
			t.Fatal(surrounding)
		}
	}
}

func TestStrictBetaNeverSilentlyDropsMandatoryPromptFact(t *testing.T) {
	// UTF-16 makes non-BMP input especially expensive even below the rune limit.
	// Mock provider output is deliberately too long to transmit all required facts.
	makeFact := func(kind, text string) betaFact { return betaFact{Kind: kind, Text: text, Photos: []int{1}} }
	ob := betaObservation{Matching: []int{1}, Facts: []betaFact{
		makeFact("view", "Ракурс "+strings.Repeat("😀", 90)),
		makeFact("shape", "Силуэт "+strings.Repeat("😀", 90)),
		makeFact("aspect", "very_wide"),
		makeFact("massing", "Объёмы "+strings.Repeat("😀", 90)),
	}}
	raw, err := json.Marshal(ob)
	if err != nil {
		t.Fatal(err)
	}
	fake := &contractBetaStudio{studyReply: string(raw), reviewReply: `{"accepted":[1,2,3,4],"whole_photos":[1]}`}
	h := houses.House{Address: "geometry limit", Photo: &houses.Photo{Source: "1", Page: "https://example.com/1"}}
	f, err := lookBeta(context.Background(), &job{Studio: fake}, loadAll, Cities["spb"], h, func(Stage) {})
	if prompt := betaPrompt(Cities["spb"], building, f.Scene); err != nil || f.Confidence != High || !validImagePrompt(prompt) || !strings.Contains(prompt, "втрое") {
		t.Fatal("the ordinary beta should draw from what fits", f, err)
	}
	j := &job{Studio: fake, geometryCanary: true}
	f, err = lookBeta(context.Background(), j, loadAll, Cities["spb"], h, func(Stage) {})
	if err != nil || f.Confidence != None || j.insufficientReason != "beta_geometry_prompt_limit" {
		t.Fatal(f, j.insufficientReason, err)
	}
}

func TestBetaUsesPartialEvidenceOfOnePhoto(t *testing.T) {
	facts := []betaFact{
		{Kind: "floors", Text: "Пять этажей", Photos: []int{1, 2}},
		{Kind: "massing", Text: "Угловой объём", Photos: []int{2}},
		{Kind: "material", Text: "Жёлтая штукатурка", Photos: []int{2}},
		{Kind: "detail", Text: "Лепной карниз", Photos: []int{1}},
	}
	got, reason := betaUsableFacts(facts, betaReviewDecision{Accepted: []int{1, 2, 3, 4}}, 2, true)
	if reason != "" || len(got) != 3 || got[0].Kind != "floors" || got[1].Kind != "massing" || got[2].Kind != "material" {
		t.Fatal(got, reason)
	}
	for _, f := range got {
		if len(f.Photos) != 1 || f.Photos[0] != 2 {
			t.Fatal("mixed photos", got)
		}
	}
	// A photo of the whole building wins over a richer fragment.
	if got, _ = betaUsableFacts(facts, betaReviewDecision{Accepted: []int{1, 2, 3, 4}, WholePhotos: []int{1}}, 2, true); len(got) != 2 || got[1].Kind != "detail" {
		t.Fatal(got)
	}
	// Colour and ornament alone do not describe a building.
	if got, reason = betaUsableFacts(facts, betaReviewDecision{Accepted: []int{3, 4}, WholePhotos: []int{1, 2}}, 2, true); got != nil || reason != "beta_review_no_verified_shape" {
		t.Fatal(got, reason)
	}
}

func TestBetaFactKeepsItsValidPhotos(t *testing.T) {
	long := strings.Repeat("а", 120)
	got := betaFacts(betaObservation{Matching: []int{1}, Facts: []betaFact{
		{Kind: "shape", Text: long, Photos: []int{2, 1, 99}},
		{Kind: "detail", Text: "Чужая башня", Photos: []int{2}},
	}}, 2)
	if len(got) != 1 || got[0].Text != long || len(got[0].Photos) != 1 || got[0].Photos[0] != 1 {
		t.Fatal(got)
	}
}

func TestBetaRefusedByPreviousRuleCanBeOrderedAgain(t *testing.T) {
	studio := &contractBetaStudio{}
	s, err := NewService(t.TempDir(), Cities["spb"], studio, 10)
	if err != nil {
		t.Fatal(err)
	}
	s.load = loadAll
	refused, painted := houses.House{Address: "refused"}, houses.House{Address: "paint failed"}
	if err := s.remember(refused.ID()+betaSuffix, &record{Facts: Facts{Confidence: None}, CheckedAt: time.Now(), BetaEvidenceRevision: 3}); err != nil {
		t.Fatal(err)
	}
	if err := s.remember(painted.ID()+betaSuffix, &record{Facts: Facts{Confidence: High, Scene: "Прямоугольный объём"}, CheckedAt: time.Now(), BetaEvidenceRevision: 3}); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.LookBeta(refused); p.Status != Absent || studio.betaStudies != 0 {
		t.Fatal("reading must reopen the order without starting it", p.Status)
	}
	for _, house := range []houses.House{refused, painted} {
		if _, err := s.StartBeta(house, "u", true); err != nil {
			t.Fatal(err)
		}
		if _, beta := waitVariants(t, s, house); beta.Status != Ready {
			t.Fatal(house.Address, beta.Status)
		}
	}
	// Approved evidence of revision 3 is not paid for again.
	if studio.betaStudies != 1 || studio.betaReviews != 1 {
		t.Fatal(studio.betaStudies, studio.betaReviews)
	}
}

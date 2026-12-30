package pictures

import (
	"bytes"
	"context"
	"errors"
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
func (fake *betaStudio) Study(_ context.Context, prompt string, _ [][]byte) (string, error) {
	switch {
	case strings.Contains(prompt, "архитектурный исследователь"):
		return `{"matching":[1,2],"facts":[{"kind":"view","text":"Фасад прямо","photos":[1]},{"kind":"shape","text":"Широкий прямоугольный корпус","photos":[1]},{"kind":"floors","text":"Четыре этажа","photos":[2]},{"kind":"detail","text":"Лишняя башня","photos":[2]},{"kind":"detail","text":"Фантазия","photos":[99]},{"kind":"detail","text":"Угловой эркер","photos":[1]}]}`, nil
	case strings.Contains(prompt, "независимый проверяющий"):
		return `{"accepted":[1,2,3,5,100]}`, nil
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
	find := func(id string) (houses.House, bool) { return house, id == house.ID() }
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

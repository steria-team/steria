package pictures

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"math"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/houses"
)

// fakeStudio gives fixed answers and counts the calls.
type fakeStudio struct {
	found                       []WebPhoto
	studied, researched, better string
	sources                     []string
	paintErr, researchErr       error
	// refuse lists the words that the painter does not accept.
	refuse  []string
	softer  string
	painted []string

	query, prompt, reviewPrompt string
	calls                       map[string]int
	files, reviewFiles          int
}

func (fake *fakeStudio) count(step string) {
	if fake.calls == nil {
		fake.calls = map[string]int{}
	}
	fake.calls[step]++
}

func (fake *fakeStudio) FindPhotos(_ context.Context, query string) ([]WebPhoto, error) {
	fake.count("find")
	fake.query = query
	if fake.found == nil {
		return nil, errors.New("no search")
	}
	return fake.found, nil
}

func (fake *fakeStudio) Study(_ context.Context, prompt string, files [][]byte) (string, error) {
	fake.count("study")
	if strings.Contains(prompt, "редактор") {
		fake.reviewPrompt, fake.reviewFiles = prompt, len(files)
		return fake.better, nil
	}
	fake.prompt, fake.files = prompt, len(files)
	return fake.studied, nil
}

func (fake *fakeStudio) Research(_ context.Context, prompt string) (string, []string, error) {
	fake.count("research")
	fake.prompt = prompt
	return fake.researched, fake.sources, fake.researchErr
}

func (fake *fakeStudio) Review(_ context.Context, prompt string) (string, error) {
	fake.count("review")
	if strings.Contains(prompt, "отказалась") {
		return fake.softer, nil
	}
	fake.reviewPrompt = prompt
	return fake.better, nil
}

func (fake *fakeStudio) Paint(_ context.Context, prompt string) ([]byte, error) {
	fake.count("paint")
	fake.painted = append(fake.painted, prompt)
	for _, word := range fake.refuse {
		if strings.Contains(prompt, word) {
			return nil, ErrRefused
		}
	}
	if fake.paintErr != nil {
		return nil, fake.paintErr
	}
	var buffer bytes.Buffer
	err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 8, 8)))
	return buffer.Bytes(), err
}

// loadAll loads every photo except the ones called "gone".
func loadAll(_ context.Context, photo WebPhoto) ([]byte, error) {
	if photo.Image == "gone" {
		return nil, errors.New("gone")
	}
	return []byte(photo.Image), nil
}

func singer() houses.House {
	style, lat, lon := "Модерн", 59.935859, 30.32587
	return houses.House{
		Address: "191186, г.Санкт-Петербург, Невский проспект, дом 28, литера А",
		Name:    "Дом Зингера", Style: &style, Lat: &lat, Lon: &lon,
	}
}

func lookAt(test *testing.T, fake *fakeStudio, house houses.House) (Facts, []Stage) {
	test.Helper()
	var stages []Stage
	facts, err := look(context.Background(), &job{Studio: fake}, loadAll, Cities["spb"], house, func(stage Stage) { stages = append(stages, stage) })
	if err != nil {
		test.Fatal(err)
	}
	return facts, stages
}

func TestLookStudiesPhotos(test *testing.T) {
	fake := &fakeStudio{
		found: []WebPhoto{{Image: "gone", Page: "p0"}, {Image: "1", Page: "p1"}, {Image: "2", Page: "p2"}, {Image: "3", Page: "p3"}, {Image: "4", Page: "p4"}},
		studied: "<think>{hm}</think>```json\n" +
			`{"confidence":"high","photos":[1,3],"unique":"глобус","details":"орлы, глобус","scene":"С угла,\n башня"}` + "\n```",
		better: `{"unique":"Глобус на башне","scene":"Снизу с угла: башня со стеклянным глобусом"}`,
	}
	house := singer()
	house.Photo = &houses.Photo{Source: "commons", Page: "p"}
	facts, stages := lookAt(test, fake, house)

	if fake.query != "Санкт-Петербург, Невский проспект 28 Дом Зингера фасад здания" {
		test.Errorf("unexpected query %q", fake.query)
	}
	// The photo of the house itself comes first, then what can be loaded.
	if fake.files != maxPhotos || !strings.Contains(fake.prompt, "Фото 1: p\nФото 2: p1\nФото 3: p2\nФото 4: p3\n") {
		test.Errorf("%d photos, question %s", fake.files, fake.prompt)
	}
	if facts.Photos != 2 || !slices.Equal(facts.Sources, []string{"p", "p2"}) {
		test.Errorf("unexpected sources %+v", facts)
	}
	for _, part := range []string{"С угла, башня", "орлы, глобус", "уникальность"} {
		if !strings.Contains(fake.reviewPrompt, part) {
			test.Errorf("the review lacks %q", part)
		}
	}
	if facts.Scene != "Снизу с угла: башня со стеклянным глобусом" || facts.Unique != "Глобус на башне" {
		test.Errorf("the review was ignored: %+v", facts)
	}
	if !slices.Equal(stages, []Stage{Searching, Studying, Reviewing}) || fake.calls["research"] != 0 {
		test.Errorf("stages %v, calls %v", stages, fake.calls)
	}
}

func TestLookWithoutPhotos(test *testing.T) {
	const found = `{"confidence":"high","scene":"Пять этажей","unique":"эркер"}`
	photo := []WebPhoto{{Image: "1", Page: "p1"}}
	for _, item := range []struct {
		name string
		fake fakeStudio
		want Confidence
	}{
		{"no search", fakeStudio{researched: found, sources: []string{"s"}}, High},
		{"none loads", fakeStudio{found: []WebPhoto{{Image: "gone"}}, researched: found, sources: []string{"s"}}, High},
		{"other houses", fakeStudio{found: photo, studied: `{"confidence":"high","photos":[],"scene":"дом"}`, researched: found}, Medium},
		{"nonsense", fakeStudio{found: photo, studied: "не знаю", researched: found}, Medium},
		{"nothing known", fakeStudio{researched: `{"confidence":"none"}`}, None},
		{"sure but empty", fakeStudio{researched: `{"confidence":"high","scene":" "}`}, None},
	} {
		test.Run(item.name, func(test *testing.T) {
			facts, _ := lookAt(test, &item.fake, singer())
			if facts.Confidence != item.want || facts.Photos != 0 {
				test.Errorf("got %+v, want %q", facts, item.want)
			}
			// A review that fails leaves the description as it was.
			if item.want != None && facts.Scene != "Пять этажей" {
				test.Errorf("unexpected scene %q", facts.Scene)
			}
			if reviewed := item.fake.calls["review"] == 1; reviewed != (item.want != None) {
				test.Errorf("calls %v", item.fake.calls)
			}
		})
	}
}

func TestLookRejectsBadAnswers(test *testing.T) {
	for _, answer := range []string{"", "ничего не нашёл", `{"confidence":"high"`, `{"confidence":"sure","scene":"дом"}`} {
		_, err := look(context.Background(), &job{Studio: &fakeStudio{researched: answer}}, loadAll, Cities["spb"], singer(), func(Stage) {})
		if err == nil {
			test.Errorf("no error for %q", answer)
		}
	}
}

func TestLookTellsWhyPhotosAreNotUsed(test *testing.T) {
	const found = `{"confidence":"high — известен вид","scene":"Пять этажей"}`
	for _, item := range []struct {
		fake fakeStudio
		want string
		cost float64
	}{
		{fakeStudio{researched: found}, "поиск фото: no search", 0},
		{fakeStudio{found: []WebPhoto{}, researched: found}, "загрузка фото, найдено 0: no photos", findCost},
		{fakeStudio{found: []WebPhoto{{Image: "gone"}}, researched: found}, "загрузка фото, найдено 1: gone: gone", findCost},
		{fakeStudio{found: []WebPhoto{{Image: "1"}}, studied: "не знаю", researched: found},
			`изучение фото, загружено 1: no JSON in the answer "не знаю"`, findCost + studyCost},
	} {
		item.fake.better = `{"scene":"Пять этажей"}`
		job := &job{Studio: &item.fake}
		facts, err := look(context.Background(), job, loadAll, Cities["spb"], singer(), func(Stage) {})
		if err != nil || facts.Scene != "Пять этажей" {
			test.Errorf("got %+v, %v", facts, err)
		}
		if !slices.Equal(job.problems, []string{item.want}) {
			test.Errorf("got %q, want %q", job.problems, item.want)
		}
		if want := item.cost + researchCost + reviewCost; math.Abs(job.spent-want) > 1e-9 {
			test.Errorf("%s: spent %f, want %f", item.want, job.spent, want)
		}
	}
}

func TestPhotoQuery(test *testing.T) {
	house := houses.House{Address: "Санкт-Петербург, город Колпино, Тверская улица, дом 11, литера А", Name: "жилой дом"}
	if query := photoQuery(Cities["spb"], house); query != "Санкт-Петербург, город Колпино, Тверская улица 11 фасад здания" {
		test.Errorf("unexpected query %q", query)
	}
}

func TestPaintPrompt(test *testing.T) {
	for name, city := range Cities {
		for _, kind := range []kind{building, bridge, monument} {
			// A description of the length that is asked for must fit whole.
			full := strings.Repeat("я", maxScene)
			prompt := paintPrompt(city, kind, full)
			if !strings.HasPrefix(prompt, kind.whole+" "+full+". "+city.Look) {
				test.Errorf("%s: unexpected prompt %s", name, prompt)
			}
			long := paintPrompt(city, kind, strings.Repeat("ряды окон, ", 200))
			if count := utf8.RuneCountInString(long); count > maxPrompt || !strings.Contains(long, "ряды окон. "+city.Look) {
				test.Errorf("%s: %d characters: %s", name, count, long)
			}
		}
	}
}

func TestReviewWithoutAnswer(test *testing.T) {
	// The first review sees the photos. When it fails, the text is reviewed.
	fake := &fakeStudio{
		found:   []WebPhoto{{Image: "1"}, {Image: "2"}},
		studied: `{"confidence":"high","photos":[2],"scene":"Пять этажей","unique":"эркер"}`, better: "не могу",
	}
	facts, _ := lookAt(test, fake, singer())
	if facts.Scene != "Пять этажей" || fake.reviewFiles != 1 || fake.calls["study"] != 2 || fake.calls["review"] != 1 {
		test.Errorf("got %+v, %d photos in the review, calls %v", facts, fake.reviewFiles, fake.calls)
	}
}

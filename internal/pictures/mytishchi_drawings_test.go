package pictures

import (
	"context"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func mytishchiDrawingHouse() houses.House {
	return houses.House{CityID: "msk", DistrictID: "mytishchi", FeatureID: "msk-osm-way-2", Address: "Мытищи, улица Мира, 10"}
}

func TestDrawingCityPreservesMytishchiAndMoscow(t *testing.T) {
	for _, tc := range []struct {
		house houses.House
		want  City
	}{
		{houses.House{}, Cities["spb"]},
		{houses.House{CityID: "msk"}, Cities["msk"]},
		{houses.House{CityID: "bangkok", DistrictID: "mytishchi"}, Cities["bangkok"]},
		{mytishchiDrawingHouse(), City{Name: "Мытищи, Московская область, Россия", Search: "Мытищи", Look: Cities["msk"].Look}},
	} {
		if got := drawingCity(Cities["spb"], tc.house); got != tc.want {
			t.Fatalf("%+v: got %+v, want %+v", tc.house, got, tc.want)
		}
	}
	if Cities["msk"].Search != "Москва" || Cities["msk"].Name != "Москва, Россия" {
		t.Fatal("Moscow configuration mutated")
	}
}

type mytishchiStudio struct {
	cityStudio
	studyPrompts []string
}

func (f *mytishchiStudio) Study(ctx context.Context, prompt string, photos [][]byte) (string, error) {
	f.mu.Lock()
	f.studyPrompts = append(f.studyPrompts, prompt)
	f.mu.Unlock()
	return f.betaStudio.Study(ctx, prompt, photos)
}

func TestMytishchiBothDrawingsUseCommonPipelineAndCache(t *testing.T) {
	for _, withPhoto := range []bool{false, true} {
		t.Run(map[bool]string{false: "no photo", true: "existing photo"}[withPhoto], func(t *testing.T) {
			studio := &mytishchiStudio{cityStudio: cityStudio{betaStudio: betaStudio{gate: make(chan struct{})}}}
			dir := t.TempDir()
			s, err := NewService(dir, Cities["spb"], studio, 1)
			if err != nil {
				t.Fatal(err)
			}
			s.load = loadAll
			h := mytishchiDrawingHouse()
			if withPhoto {
				h.Photo = &houses.Photo{Source: "https://example.org/house.jpg", Page: "https://example.org/house"}
			}
			if a, b := waitVariants(t, s, h); a.Status != Absent || b.Status != Absent || len(studio.queries) != 0 {
				t.Fatal("read started drawing", a, b)
			}
			for _, start := range []func(houses.House, string, bool) (Picture, error){s.StartPair, s.StartBeta, s.StartPair} {
				if p, err := start(h, "owner", false); err != nil || p.Status != Drawing {
					t.Fatal(p, err)
				}
			}
			if s.started != 1 {
				t.Fatal("pair counted repeatedly", s.started)
			}
			close(studio.gate)
			if a, b := waitVariants(t, s, h); a.Status != Ready || b.Status != Ready || len(studio.prompts) != 2 || len(studio.queries) != 2 {
				t.Fatal("both common pipelines must complete", a, b, studio.queries)
			}
			for _, query := range studio.queries {
				if !strings.HasPrefix(query, "Мытищи ") || !strings.Contains(query, h.Address) || strings.Contains(query, "Москва") {
					t.Fatal("wrong town in photo search", query)
				}
			}
			if len(studio.studyPrompts) < 4 {
				t.Fatal("study/review bypassed", studio.studyPrompts)
			}
			for _, prompt := range studio.studyPrompts {
				if !strings.Contains(prompt, h.Address) || strings.Contains(prompt, "Москва, Россия") {
					t.Fatal("wrong identity in study/review", prompt)
				}
			}
			for variant, story := range []func(houses.House) (*Story, error){s.Story, s.StoryBeta} {
				got, err := story(h)
				if err != nil || got == nil || got.Photos == 0 {
					t.Fatal("same Moscow style and photographic pipeline required", got, err)
				}
				suffix := ""
				if variant == 1 {
					suffix = betaSuffix
				}
				known, err := s.recall(h.ID() + suffix)
				if err != nil || known == nil {
					t.Fatal(known, err)
				}
				want := paintPrompt(Cities["msk"], kindOf(h), known.Facts.Scene)
				if variant == 1 {
					want = betaPrompt(Cities["msk"], kindOf(h), known.Facts.Scene)
				}
				if got.Prompt != want {
					t.Fatal("Moscow drawing algorithm or style changed", got.Prompt)
				}
			}
			restarted, err := NewService(dir, Cities["spb"], studio, 1)
			if err != nil {
				t.Fatal(err)
			}
			restarted.Resume(func(string, string, string) (houses.House, bool) {
				t.Fatal("finished job looked up for replay")
				return houses.House{}, false
			})
			if a, b := waitVariants(t, restarted, h); a.Status != Ready || b.Status != Ready || len(studio.queries) != 2 || len(studio.prompts) != 2 {
				t.Fatal("ready cache lost or replayed", a, b)
			}
		})
	}
}

func TestMytishchiResumeQueuedOnlyAndKeepLocality(t *testing.T) {
	for _, suffix := range []string{"", betaSuffix} {
		for _, inFlight := range []bool{false, true} {
			t.Run(suffix+map[bool]string{false: " queued", true: " unknown"}[inFlight], func(t *testing.T) {
				dir := t.TempDir()
				studio := &cityStudio{}
				h := mytishchiDrawingHouse()
				s, err := NewService(dir, Cities["spb"], studio, 1)
				if err != nil {
					t.Fatal(err)
				}
				s.put("owner", h)
				s.queue.Tries[h.ID()+suffix] = 1
				if inFlight {
					s.queue.InFlight[h.ID()+suffix] = Painting
				}
				if err = s.saveQueue(); err != nil {
					t.Fatal(err)
				}
				s, err = NewService(dir, Cities["spb"], studio, 1)
				if err != nil {
					t.Fatal(err)
				}
				s.load = loadAll
				s.Resume(func(id, city, feature string) (houses.House, bool) {
					if id != h.ID() || city != "msk" || feature != h.FeatureID {
						t.Fatal("restore identity changed", id, city, feature)
					}
					return h, true
				})
				a, b := waitVariants(t, s, h)
				got := a
				if suffix != "" {
					got = b
				}
				if inFlight {
					if got.Status != Failed || len(studio.queries) != 0 || len(studio.prompts) != 0 {
						t.Fatal("unknown outcome replayed", got)
					}
				} else if got.Status != Ready || len(studio.queries) != 1 || !strings.HasPrefix(studio.queries[0], "Мытищи ") || len(studio.prompts) != 1 || s.started != 0 {
					t.Fatal("queued work lost locality or charged twice", got, studio.queries)
				}
			})
		}
	}
}

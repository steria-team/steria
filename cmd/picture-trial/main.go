// Command picture-trial draws ten buildings twice, described with a web search
// and without it, to compare the results. It is not part of the server image.
// Files that exist are kept, so a second run pays only for what is missing.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

// Well-known, less known and ordinary buildings of different years.
var trial = []struct{ slug, address string }{
	{"01-singer", "г.Санкт-Петербург, Невский проспект, дом 28, литера А"},
	{"02-eliseev", "191011, г.Санкт-Петербург, Невский проспект, дом 56, литера А"},
	{"03-agafonov", "197022, г.Санкт-Петербург, Каменноостровский проспект, дом 59, литера А"},
	{"04-ilyin", "199178, г.Санкт-Петербург, 11-я линия В.О., дом 20, литера А"},
	{"05-zhukovskogo", "г.Санкт-Петербург, улица Жуковского, дом 57, литера А"},
	{"06-savushkina", "197183, г.Санкт-Петербург, улица Савушкина, дом 68, литера А"},
	{"07-trilistnik", "г.Санкт-Петербург, Гражданский проспект, дом 89/71, литера А"},
	{"08-leninsky-1963", "196247, г.Санкт-Петербург, Ленинский проспект, дом 152, корпус 2, литера А"},
	{"09-vavilovykh-1972", "195257, г.Санкт-Петербург, улица Вавиловых, дом 9, корпус 4, литера А"},
	{"10-severny-2007", "г.Санкт-Петербург, Северный проспект, дом 4, корпус 1, литера А"},
}

type record struct {
	House  houses.House   `json:"house"`
	Search bool           `json:"search"`
	Facts  pictures.Facts `json:"facts"`
	Prompt string         `json:"prompt"`
}

func main() {
	out := flag.String("out", "", "folder for the pictures and what they are based on")
	limit := flag.Int("limit", 2*len(trial), "stop after this many paid pictures")
	size := flag.String("size", "1024x1024", "width and height of a picture")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, *out, *size, *limit); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, out, size string, limit int) error {
	folder, key := os.Getenv("YANDEX_FOLDER_ID"), os.Getenv("YANDEX_API_KEY")
	if folder == "" || key == "" || out == "" {
		return errors.New("set YANDEX_FOLDER_ID, YANDEX_API_KEY and -out")
	}
	index, err := houses.Load()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	yandex := pictures.NewYandex(folder, key, size)
	for _, item := range trial {
		house, ok := index.Find(item.address)
		if !ok {
			return fmt.Errorf("no house at %s", item.address)
		}
		for _, search := range []bool{true, false} {
			base := filepath.Join(out, item.slug+"-plain")
			if search {
				base = filepath.Join(out, item.slug+"-search")
			}
			if drawn, _ := filepath.Glob(base + ".picture.*"); len(drawn) > 0 {
				continue
			}
			if limit <= 0 {
				log.Print("picture limit reached")
				return nil
			}
			limit--
			if err := draw(ctx, yandex, house, search, base); err != nil {
				return fmt.Errorf("%s: %w", base, err)
			}
			log.Printf("done %s", base)
		}
	}
	return nil
}

func draw(ctx context.Context, yandex *pictures.Yandex, house houses.House, search bool, base string) error {
	city := pictures.Cities["spb"]
	var known record
	saved, err := os.ReadFile(base + ".json")
	switch {
	case err == nil:
		if err := json.Unmarshal(saved, &known); err != nil {
			return err
		}
	case errors.Is(err, fs.ErrNotExist):
		facts, err := pictures.Look(ctx, yandex, city, house, search)
		if err != nil {
			return err
		}
		known = record{house, search, facts, pictures.Prompt(city, facts)}
		saved, err := json.MarshalIndent(known, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(base+".json", saved, 0o644); err != nil {
			return err
		}
	default:
		return err
	}
	picture, err := yandex.Paint(ctx, known.Prompt)
	if err != nil {
		return err
	}
	extension := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp"}[picture.MIME]
	return os.WriteFile(base+".picture"+extension, picture.Data, 0o644)
}

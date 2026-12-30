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
	"sync"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

// Status says what became of a picture.
type Status int

const (
	Ready Status = iota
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
	retryAfter  = 10 * time.Minute
	drawTimeout = 5 * time.Minute
)

// Service draws each house once and keeps the picture in a folder.
type Service struct {
	dir        string
	city       City
	researcher Researcher
	painter    Painter
	perDay     int
	slots      chan struct{}
	now        func() time.Time

	mutex   sync.Mutex
	drawing map[string]bool
	failed  map[string]time.Time
	day     string
	started int
}

// record is kept next to the picture and tells what it is based on.
type record struct {
	Address string `json:"address"`
	Facts   Facts  `json:"facts"`
	Prompt  string `json:"prompt,omitempty"`
}

// NewService starts at most perDay drawings a day (UTC). The folder must
// exist.
func NewService(dir string, city City, researcher Researcher, painter Painter, perDay int) (*Service, error) {
	// Better to find out now than after paying for a picture.
	probe, err := os.CreateTemp(dir, "probe-*")
	if err != nil {
		return nil, err
	}
	probe.Close()
	os.Remove(probe.Name())

	service := &Service{
		dir: dir, city: city, researcher: researcher, painter: painter, perDay: perDay,
		slots: make(chan struct{}, parallel), now: time.Now,
		drawing: map[string]bool{}, failed: map[string]time.Time{},
	}
	// A restart must not lift the limit of the day.
	service.day = service.today()
	records, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	for _, name := range records {
		if info, err := os.Stat(name); err == nil && info.ModTime().UTC().Format(time.DateOnly) == service.day {
			service.started++
		}
	}
	return service, nil
}

func (service *Service) today() string {
	return service.now().UTC().Format(time.DateOnly)
}

func (service *Service) path(id, extension string) string {
	return filepath.Join(service.dir, id+extension)
}

// Get returns the picture of a house as a JPEG file. When there is none yet,
// it starts to draw it.
func (service *Service) Get(house houses.House) ([]byte, Status, error) {
	id := house.ID()
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if service.drawing[id] {
		return nil, Drawing, nil
	}
	picture, err := os.ReadFile(service.path(id, ".jpg"))
	if err == nil {
		return picture, Ready, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, Failed, err
	}
	known, err := service.load(id)
	if err != nil {
		return nil, Failed, err
	}
	if known != nil && known.Facts.Confidence == None {
		return nil, Unknown, nil
	}
	if at, ok := service.failed[id]; ok && service.now().Sub(at) < retryAfter {
		return nil, Failed, nil
	}
	if today := service.today(); service.day != today {
		service.day, service.started = today, 0
	}
	if service.started >= service.perDay {
		return nil, Limited, nil
	}
	service.started++
	service.drawing[id] = true
	// Goes on without the visitor: the picture is for everyone.
	go service.run(id, house, known)
	return nil, Drawing, nil
}

func (service *Service) run(id string, house houses.House, known *record) {
	service.slots <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), drawTimeout)
	err := service.draw(ctx, id, house, known)
	cancel()
	<-service.slots
	if err != nil {
		log.Printf("picture of %s: %v", house.Address, err)
	}

	service.mutex.Lock()
	defer service.mutex.Unlock()
	delete(service.drawing, id)
	delete(service.failed, id)
	if err != nil {
		service.failed[id] = service.now()
	}
}

func (service *Service) draw(ctx context.Context, id string, house houses.House, known *record) error {
	if known == nil {
		facts, err := look(ctx, service.researcher, service.city, house)
		if err != nil {
			return err
		}
		known = &record{Address: house.Address, Facts: facts}
		if facts.Confidence != None {
			known.Prompt = paintPrompt(service.city, facts)
		}
		saved, err := json.MarshalIndent(known, "", "  ")
		if err != nil {
			return err
		}
		// Kept even if the painting fails, so that the search is paid for once.
		if err := service.save(id, ".json", saved); err != nil {
			return err
		}
	}
	if known.Facts.Confidence == None {
		return nil
	}
	painted, err := service.painter.Paint(ctx, known.Prompt)
	if err != nil {
		return err
	}
	picture, err := toJPEG(painted)
	if err != nil {
		return err
	}
	return service.save(id, ".jpg", picture)
}

func (service *Service) load(id string) (*record, error) {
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

// save never leaves a half-written file under the final name.
func (service *Service) save(id, extension string, data []byte) error {
	file := service.path(id, extension)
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
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, picture, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

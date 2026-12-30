package citymap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Source struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}
type Fact struct {
	Value     string `json:"value"`
	Source    Source `json:"source"`
	CheckedAt string `json:"checked_at"`
}
type Detail struct {
	ID      string          `json:"id"`
	City    string          `json:"city"`
	Status  string          `json:"status"`
	House   any             `json:"house,omitempty"`
	Name    string          `json:"name,omitempty"`
	Address string          `json:"address,omitempty"`
	Lat     float64         `json:"lat"`
	Lon     float64         `json:"lon"`
	Sources []Source        `json:"sources"`
	Info    map[string]Fact `json:"info,omitempty"`
	Reason  string          `json:"reason,omitempty"`
}
type Researcher func(context.Context, string, string, string) (map[string]Fact, error)
type record struct {
	Status string          `json:"status"`
	Info   map[string]Fact `json:"info,omitempty"`
	At     time.Time       `json:"at"`
	Reason string          `json:"reason,omitempty"`
}
type journal struct {
	Version int               `json:"version"`
	Day     string            `json:"day"`
	Total   int               `json:"total"`
	Users   map[string]int    `json:"users"`
	Records map[string]record `json:"records"`
}
type Research struct {
	mu             sync.Mutex
	filename       string
	db             journal
	researcher     Researcher
	limit, perUser int
	slots          chan struct{}
	now            func() time.Time
}

func key(city, id string) string { return CityID(city) + "/" + id }
func (m *Map) EnableResearch(dir string, limit, perUser int, fn Researcher) error {
	if dir == "" || fn == nil || limit <= 0 || perUser <= 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	r := &Research{filename: filepath.Join(dir, "research.json"), researcher: fn, limit: limit, perUser: perUser, slots: make(chan struct{}, 2), now: time.Now, db: journal{Version: 1, Users: map[string]int{}, Records: map[string]record{}}}
	data, err := os.ReadFile(r.filename)
	if err == nil {
		if err = json.Unmarshal(data, &r.db); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if r.db.Version != 1 || r.db.Users == nil || r.db.Records == nil {
		return errors.New("invalid research journal")
	}
	// A model call could have been charged before the crash. Do not replay it
	// automatically; keep its reserved quota and require a later deliberate retry.
	for id, rec := range r.db.Records {
		if rec.Status == "researching" {
			rec.Status = "failed"
			rec.Reason = "interrupted"
			rec.At = r.now().UTC()
			r.db.Records[id] = rec
		}
	}
	if err := r.save(); err != nil {
		return err
	}
	m.research = r
	return nil
}
func (r *Research) save() error {
	data, err := json.Marshal(r.db)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(r.filename), ".research-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), r.filename); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(r.filename))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
func (r *Research) hasFacts(city, id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.db.Records[key(city, id)].Info) > 0
}
func (r *Research) read(city, id string) record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.db.Records[key(city, id)]
}
func (m *Map) Detail(city, id string) (Detail, bool) {
	f, ok := m.Feature(city, id)
	if !ok {
		return Detail{}, false
	}
	d := Detail{ID: id, City: CityID(city), Status: "metadata_only", Name: f.Properties.Name, Address: f.Properties.Address, Lat: f.center[1], Lon: f.center[0], Sources: []Source{}}
	if f.Properties.SourceURL != "" {
		d.Sources = append(d.Sources, Source{URL: f.Properties.SourceURL, Title: f.Properties.Source})
	}
	if f.house != nil {
		d.Status = "known"
		d.House = *f.house
		d.Sources = append(d.Sources, Source{URL: "https://kontikimaps.ru/how-old/cities250/datasets/", Title: "How old is this house (ODbL)"})
		return d, true
	}
	if strings.TrimSpace(d.Name) == "" && strings.TrimSpace(d.Address) == "" {
		d.Reason = "unidentified_building"
		return d, true
	}
	if m.research != nil {
		rec := m.research.read(city, id)
		d.Info = rec.Info
		d.Reason = rec.Reason
		if rec.Status != "" {
			d.Status = rec.Status
		}
		for _, fact := range rec.Info {
			seen := false
			for _, s := range d.Sources {
				seen = seen || s.URL == fact.Source.URL
			}
			if !seen {
				d.Sources = append(d.Sources, fact.Source)
			}
		}
	}
	return d, true
}
func (m *Map) Start(_ context.Context, city, id, user string) (Detail, int, error) {
	d, ok := m.Detail(city, id)
	if !ok {
		return d, 404, nil
	}
	if user == "" {
		return d, 401, nil
	}
	if d.Status == "known" || d.Status == "partial" {
		return d, 200, nil
	}
	if strings.TrimSpace(d.Name) == "" && strings.TrimSpace(d.Address) == "" {
		d.Reason = "unidentified_building"
		return d, 200, nil
	}
	r := m.research
	if r == nil {
		d.Reason = "research_disabled"
		return d, 503, nil
	}
	idKey := key(city, id)
	r.mu.Lock()
	rec := r.db.Records[idKey]
	now := r.now().UTC()
	switch rec.Status {
	case "researching":
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		return d, 202, nil
	case "partial", "known":
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		return d, 200, nil
	case "not_found":
		if now.Sub(rec.At) < 30*24*time.Hour {
			r.mu.Unlock()
			d, _ = m.Detail(city, id)
			return d, 200, nil
		}
	case "failed":
		if now.Sub(rec.At) < 10*time.Minute {
			r.mu.Unlock()
			d, _ = m.Detail(city, id)
			return d, 200, nil
		}
	}
	if r.db.Day != now.Format(time.DateOnly) {
		r.db.Day = now.Format(time.DateOnly)
		r.db.Total = 0
		r.db.Users = map[string]int{}
	}
	if r.db.Total >= r.limit || r.db.Users[user] >= r.perUser {
		r.mu.Unlock()
		d.Reason = "daily_limit"
		return d, 429, nil
	}
	// No unbounded queue: return busy without consuming quota.
	select {
	case r.slots <- struct{}{}:
	default:
		r.mu.Unlock()
		d.Reason = "busy"
		return d, 429, nil
	}
	if len(r.db.Records) >= 50000 && rec.Status == "" {
		<-r.slots
		r.mu.Unlock()
		d.Reason = "catalog_limit"
		return d, 503, nil
	}
	r.db.Records[idKey] = record{Status: "researching", At: now}
	r.db.Total++
	r.db.Users[user]++
	if err := r.save(); err != nil {
		r.db.Total--
		r.db.Users[user]--
		if rec.Status == "" {
			delete(r.db.Records, idKey)
		} else {
			r.db.Records[idKey] = rec
		}
		<-r.slots
		r.mu.Unlock()
		return d, 500, err
	}
	r.mu.Unlock()
	go r.run(idKey, d.City, d.Name, d.Address)
	d, _ = m.Detail(city, id)
	return d, 202, nil
}
func (r *Research) run(id, city, name, address string) {
	defer func() { <-r.slots }()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	facts, err := r.researcher(ctx, city, name, address)
	rec := record{Status: "partial", Info: facts, At: r.now().UTC()}
	if err != nil {
		rec.Status = "failed"
		rec.Reason = "research_failed"
		rec.Info = nil
	} else if len(facts) == 0 {
		rec.Status = "not_found"
		rec.Reason = "no_verified_facts"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.db.Records[id] = rec
	if err := r.save(); err != nil {
		r.db.Records[id] = record{Status: "failed", At: r.now().UTC(), Reason: "storage_failed"}
		fmt.Fprintf(os.Stderr, "could not save research: %v\n", err)
	}
}

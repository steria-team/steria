package birds

import (
	"context"
	"errors"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type Settings struct {
	Available bool `json:"available"`
	Enabled   bool `json:"enabled"`
	Audio     bool `json:"audio"`
}
type Service struct {
	dir            string
	api            *ebird
	media          *MediaService
	stats          metrics
	corrections    map[string]correction
	placeNames     map[string]string
	mu             sync.RWMutex
	tallyMu        sync.Mutex
	catalogue      snapshot[taxonomy]
	enabled        bool
	flights        map[string]*flight
	assets         map[string]asset
	icons          map[string]icon
	wake           chan struct{}
	probeQueue     chan bucketProbeCandidate
	probeScheduled map[string]bool
}
type asset struct {
	Scientific     string
	Checked, Retry time.Time
	Data           MediaResult
	Removed        []Media
}

func Open(getenv func(string) string) *Service {
	s := &Service{flights: map[string]*flight{}, assets: map[string]asset{}, wake: make(chan struct{}, 1), probeQueue: make(chan bucketProbeCandidate, 3), probeScheduled: map[string]bool{}}
	key := strings.TrimSpace(getenv("EBIRD_API_KEY"))
	gate := strings.TrimSpace(getenv("MAP_BIRDS_ENABLED"))
	if gate != "" && gate != "true" {
		log.Print("birds disabled by MAP_BIRDS_ENABLED")
		return s
	}
	if key == "" {
		log.Print("birds disabled: no EBIRD_API_KEY")
		return s
	}
	root := strings.TrimSpace(getenv("MAP_RESEARCH_DIR"))
	if root == "" {
		root = strings.TrimSpace(getenv("PICTURES_DIR"))
	}
	if root == "" {
		log.Print("birds disabled: no persistent directory")
		return s
	}
	dir := filepath.Join(root, "birds")
	if os.MkdirAll(dir, 0700) != nil {
		log.Print("birds disabled: unavailable persistent directory")
		return s
	}
	enabled, err := read[bool](dir, "enabled")
	if errors.Is(err, os.ErrNotExist) {
		enabled = true
	} else if err != nil {
		log.Print("birds disabled: unreadable preference")
		return s
	}
	s.enabled = enabled
	s.dir = dir
	s.corrections, _ = read[map[string]correction](dir, "corrections")
	s.placeNames, _ = read[map[string]string](dir, "places")
	s.stats.dir = dir
	s.stats.hours, _ = read[map[int64]map[string]counter](dir, "stats")
	if s.stats.hours == nil {
		s.stats.hours = map[int64]map[string]counter{}
	}
	s.api = newEBird(key)
	s.api.report = func(kind string, status int, elapsed time.Duration, hit bool, n int) {
		s.stats.record("ebird", kind, status, elapsed, hit, n)
	}
	s.media = NewMediaService(getenv, s.stats.record)
	s.media.loadQuota(s.dir)
	s.reloadMediaState()
	return s
}

func (s *Service) reloadMediaState() {
	var icons map[string]icon
	if s.media.bucket != nil {
		icons, _ = read[map[string]icon](s.dir, "icon_manifest")
	}
	assets := map[string]asset{}
	files, _ := os.ReadDir(s.dir)
	for _, f := range files {
		code := strings.TrimSuffix(strings.TrimPrefix(f.Name(), "asset_"), ".json")
		if f.Name() != "asset_"+code+".json" || !speciesID.MatchString(code) {
			continue
		}
		if a, err := read[asset](s.dir, "asset_"+code); err == nil {
			assets[code] = a
		}
	}
	s.mu.Lock()
	s.assets, s.icons = assets, icons
	s.mu.Unlock()
}

func (s *Service) Settings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Settings{Available: s.api != nil, Enabled: s.enabled, Audio: s.enabled && s.media.AudioEnabled()}
}
func (s *Service) set(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.api == nil {
		return errMissing
	}
	if err := save(s.dir, "enabled", enabled); err != nil {
		return err
	}
	s.enabled = enabled
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

// Run starts only after the listener has successfully opened. The media
// worker is independent: collecting photos cannot delay map data or startup.
func (s *Service) Run(ctx context.Context) { s.run(ctx, time.Minute) }

func (s *Service) run(ctx context.Context, interval time.Duration) {
	if s.api == nil {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var cancel context.CancelFunc
	var lock *os.File
	waiting := false
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		if lock != nil {
			s.stats.flush()
		}
	}
	defer func() {
		stop()
		if lock != nil {
			_ = lock.Close()
		}
	}()
	for {
		if lock == nil {
			lock, _ = lockBirdSync(filepath.Join(s.dir, ".sync.lock"))
			if lock == nil {
				if !waiting {
					log.Print("birds sync waiting for exclusive persistent directory")
					waiting = true
				}
			} else {
				// A previous process may have committed media while the new
				// process was waiting during a rolling deploy. Reload only
				// after acquiring its advisory lock, before any writes.
				s.reloadMediaState()
				s.media.loadQuota(s.dir)
				log.Print("birds sync acquired exclusive persistent directory")
			}
		}
		if lock != nil && s.Settings().Enabled && cancel == nil {
			cancel = s.start(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			stop()
		case <-ticker.C:
			if lock != nil {
				s.stats.flush()
			}
		}
	}
}

func (s *Service) start(ctx context.Context) context.CancelFunc {
	run, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	queue := make(chan []taxon, 3)
	wg.Go(func() { s.syncLoop(run, queue) })
	wg.Go(func() { s.assetsLoop(run, queue) })
	wg.Go(func() { s.bucketProbeLoop(run) })
	return func() { cancel(); wg.Wait() }
}

func (s *Service) syncLoop(ctx context.Context, queue chan<- []taxon) {
	for ctx.Err() == nil {
		s.prune()
		ttl := time.Hour
		if err := s.sync(ctx, queue); err != nil {
			ttl = 15 * time.Minute
		}
		if wait(ctx, ttl) != nil {
			return
		}
	}
}

type version struct {
	AuthorityVer float64
	Latest       bool
}
type taxonomy struct {
	Version float64
	Species map[string]taxon
}

func (s *Service) taxonomy(ctx context.Context) (snapshot[taxonomy], error) {
	ver, _ := cached(ctx, s, "version", day, func() (float64, error) {
		var versions []version
		if err := s.api.get(ctx, "version", "ref/taxonomy/versions", nil, &versions); err != nil {
			return 0, err
		}
		for _, v := range versions {
			if v.Latest {
				return v.AuthorityVer, nil
			}
		}
		return 0, errSource
	})
	// The global taxonomy is much larger than a single province. Share
	// its immutable snapshot across concurrent map and detail requests.
	s.mu.RLock()
	loaded := s.catalogue
	s.mu.RUnlock()
	if !loaded.At.IsZero() && time.Since(loaded.At) < 30*day && (ver.Data == 0 || loaded.Data.Version == ver.Data) {
		s.stats.record("ebird", "taxonomy", 200, 0, true, len(loaded.Data.Species))
		return loaded, nil
	}
	ttl := 30 * day
	if ver.Data > 0 {
		if saved, _ := read[snapshot[taxonomy]](s.dir, "taxonomy"); saved.Data.Version != ver.Data {
			ttl = 0
		}
	}
	fresh, err := cached(ctx, s, "taxonomy", ttl, func() (taxonomy, error) {
		table := taxonomy{Version: ver.Data, Species: map[string]taxon{}}
		for _, locale := range []string{"en", "ru"} {
			q := url.Values{"fmt": {"json"}, "locale": {locale}, "cat": {"species"}}
			var rows []taxon
			if err := s.api.get(ctx, "taxonomy", "ref/taxonomy/ebird", q, &rows); err != nil {
				return table, err
			}
			for _, r := range rows {
				if !speciesID.MatchString(r.Code) || strings.TrimSpace(r.Scientific) == "" {
					continue
				}
				if locale == "en" {
					table.Species[r.Code] = r
					continue
				}
				if base, ok := table.Species[r.Code]; ok && base.Scientific == r.Scientific {
					base.Russian = russian(r.English)
					base.RussianFamily = russian(r.Family)
					table.Species[r.Code] = base
				}
			}
			if len(table.Species) == 0 || len(rows) == 0 {
				return table, errSource
			}
		}
		return table, nil
	})
	if err == nil && !fresh.Stale {
		s.mu.Lock()
		if fresh.At.After(s.catalogue.At) {
			s.catalogue = fresh
		}
		s.mu.Unlock()
	}
	return fresh, err
}
func (s *Service) regionCodes(ctx context.Context) (snapshot[[]Region], error) {
	return cached(ctx, s, "regions", 30*day, func() ([]Region, error) {
		var rows []Region
		err := s.api.get(ctx, "regions", "ref/region/list/subnational1/TH", url.Values{"fmt": {"json"}}, &rows)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			return nil, errSource
		}
		for i, r := range rows {
			if name := provinces[r.Code]; name != "" {
				rows[i].Name = name
			}
		}
		return rows, nil
	})
}
func (s *Service) list(ctx context.Context, region string) (snapshot[[]string], error) {
	return cached(ctx, s, "list_"+region, 7*day, func() ([]string, error) {
		var rows []string
		err := s.api.get(ctx, "list", "product/spplist/"+region, nil, &rows)
		if err == nil && len(rows) > 0 && !slices.ContainsFunc(rows, speciesID.MatchString) {
			return nil, errSource
		}
		return rows, err
	})
}
func (s *Service) sync(ctx context.Context, queue chan<- []taxon) error {
	// Seed our two cities first. A single TH hotspot table spans all provinces.
	homeList, err := s.list(ctx, home)
	if err != nil {
		return err
	}
	taxa, err := s.taxonomy(ctx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	enqueue := func(codes []string) {
		var jobs []taxon
		for _, code := range codes {
			if v, ok := taxa.Data.Species[code]; ok && !seen[code] {
				jobs = append(jobs, v)
				seen[code] = true
			}
		}
		select {
		case queue <- jobs:
		case <-ctx.Done():
		}
	}
	enqueue(homeList.Data)
	s.reportHomeReadiness()
	_, problem := s.hotspots(ctx)
	regions, err := s.regionCodes(ctx)
	if err != nil {
		problem = err
	}
	for _, code := range []string{"TH-10", "TH"} {
		list, err := s.list(ctx, code)
		if err != nil {
			problem = err
			continue
		}
		enqueue(list.Data)
	}
	for _, region := range regions.Data {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if region.Code == home || region.Code == "TH-10" || provinces[region.Code] == "" {
			continue
		}
		if _, err := s.list(ctx, region.Code); err != nil {
			problem = err
		}
	}
	s.syncIcons(ctx, taxa.Data)
	s.syncArtwork(ctx, taxa.Data, seen)
	s.reportHomeReadiness()
	return problem
}
func (s *Service) assetsLoop(ctx context.Context, queue <-chan []taxon) {
	for {
		select {
		case <-ctx.Done():
			return
		case jobs := <-queue:
			for i, t := range jobs {
				if ctx.Err() != nil {
					return
				}
				s.syncAsset(ctx, t)
				s.enqueueStoredProbe(t)
				if (i+1)%25 == 0 {
					s.reportHomeReadiness()
				}
			}
			if len(jobs) > 0 {
				s.reportHomeReadiness()
			}
		}
	}
}
func mediaFiles(m MediaResult) []Media { return append(slices.Clone(m.Photos), m.Recordings...) }
func (s *Service) syncAsset(ctx context.Context, t taxon) {
	s.mu.RLock()
	old := s.assets[t.Code]
	s.mu.RUnlock()
	if old.Scientific == t.Scientific && (time.Now().Before(old.Retry) || time.Since(old.Checked) < 30*day && old.Retry.IsZero() && len(old.Removed) == 0) {
		return
	}
	a := old
	if len(a.Removed) == 0 {
		m, err := s.media.refresh(ctx, t.Scientific, mediaFiles(old.Data))
		if ctx.Err() != nil {
			return
		}
		a = mergeAsset(old, t.Scientific, m, err, time.Now().UTC())
		if err := save(s.dir, "asset_"+t.Code, a); err != nil {
			return
		}
		s.mu.Lock()
		s.assets[t.Code] = a
		s.mu.Unlock()
	}
	if len(a.Removed) > 0 && s.media.Remove(ctx, a.Removed, mediaFiles(a.Data)) == nil {
		a.Removed = nil
		if save(s.dir, "asset_"+t.Code, a) == nil {
			s.mu.Lock()
			s.assets[t.Code] = a
			s.mu.Unlock()
		}
	}
}

// A successful empty result revokes the old licence even if an unrelated
// source failed. Keep the old files only for the source we could not verify.
func mergeAsset(old asset, scientific string, m MediaResult, err error, now time.Time) asset {
	a := asset{Scientific: scientific, Checked: now, Data: m, Removed: mediaFiles(old.Data)}
	if err != nil {
		a.Retry = now.Add(time.Hour)
	}
	if old.Scientific != scientific {
		return a
	}
	if !m.PhotosChecked {
		a.Data.Photos = preserveUnverified(m.Photos, old.Data.Photos, m)
		if m.Russian == "" {
			a.Data.Russian = old.Data.Russian
		}
		if m.Family == "" {
			a.Data.Family = old.Data.Family
		}
		if m.TaxonID == 0 {
			a.Data.TaxonID = old.Data.TaxonID
		}
	}
	if !m.RecordingsChecked {
		a.Data.Recordings = preserveUnverified(m.Recordings, old.Data.Recordings, m)
	}
	// Transient metadata bookkeeping must not enter persisted state.
	a.Data.checkedSources, a.Data.excluded = nil, nil
	return a
}

// Cached media may survive a metadata outage, not a successful source
// selection or an explicit disqualification for that source object.
// Retain at most five, keeping current verified metadata ahead of stale items.
func preserveUnverified(fresh, previous []Media, m MediaResult) []Media {
	out := slices.Clone(fresh)
	for _, v := range previous {
		if len(out) == 5 {
			break
		}
		if m.checkedSources[v.Source] || m.excluded[v.SourceURL] {
			continue
		}
		if slices.ContainsFunc(out, func(item Media) bool {
			return item.SourceURL == v.SourceURL && item.Source == v.Source
		}) {
			continue
		}
		out = append(out, v)
	}
	return out
}

package birds

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Media struct {
	URL          string `json:"url,omitempty"`
	ThumbnailURL string `json:"thumbnail_url,omitempty"`
	Sonogram     string `json:"sonogram,omitempty"` // Source metadata, omitted from the public API.
	Author       string `json:"author"`
	License      string `json:"license"`
	LicenseURL   string `json:"license_url"`
	Source       string `json:"source"`
	SourceURL    string `json:"source_url"`
	Type         string `json:"type"`
	Duration     int    `json:"duration,omitempty"`
	Quality      string `json:"quality,omitempty"`
	Key          string `json:"key,omitempty"`
	ThumbnailKey string `json:"thumbnail_key,omitempty"`
}
type MediaResult struct {
	reused map[string]bool
	// A metadata pass and a file download may fail independently. Never
	// keep an old file whose source has responded with a new selection,
	// or whose exact identity was explicitly rejected by current metadata.
	checkedSources, excluded         map[string]bool
	PhotosChecked, RecordingsChecked bool `json:"-"`
	Family                           string
	Russian                          string
	TaxonID                          int
	Photos, Recordings               []Media
}

func (r *MediaResult) markChecked(source string) {
	if r.checkedSources == nil {
		r.checkedSources = map[string]bool{}
	}
	r.checkedSources[source] = true
}

func (r *MediaResult) exclude(sourceURL string) {
	if r.excluded == nil {
		r.excluded = map[string]bool{}
	}
	r.excluded[sourceURL] = true
}

type MediaService struct {
	bucket        *birdBucket
	token         string
	client        *http.Client
	report        func(string, string, int, time.Duration, bool, int)
	mu            sync.Mutex
	next, blocked map[string]time.Time
	interval      time.Duration
	costs         []mediaCost
}
type mediaCost struct {
	at    time.Time
	bytes int64
}

var errLargeRecording = errors.New("recording exceeds storage limit")
var errMedia = errors.New("bird media source unavailable")

func NewMediaService(env func(string) string, report func(string, string, int, time.Duration, bool, int)) *MediaService {
	return &MediaService{bucket: openBirdBucket(env), token: strings.TrimSpace(env("XENO_CANTO_API_KEY")), report: report,
		client: &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 4 || via[0].URL.Query().Has("key") || !safeBirdMedia(r.URL) {
				return errMedia
			}
			return nil
		}},
		interval: time.Second, next: make(map[string]time.Time), blocked: make(map[string]time.Time)}
}
func (m *MediaService) AudioEnabled() bool { return m.bucket != nil && m.token != "" }

func safeBirdMedia(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || u.Query().Has("key") {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "inaturalist-open-data.s3.amazonaws.com", "inaturalist-open-data.s3.us-east-1.amazonaws.com", "static.inaturalist.org", "www.inaturalist.org", "inaturalist.org", "upload.wikimedia.org", "xeno-canto.org", "www.xeno-canto.org", "static.xeno-canto.org":
		return true
	}
	return false
}
func awaitMedia(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
func (m *MediaService) admit(ctx context.Context, source string) error {
	m.mu.Lock()
	now := time.Now()
	if now.Before(m.blocked[source]) {
		m.mu.Unlock()
		return errMedia
	}
	at := m.next[source]
	if at.Before(now) {
		at = now
	}
	m.next[source] = at.Add(m.interval)
	m.mu.Unlock()
	if err := awaitMedia(ctx, time.Until(at)); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if time.Now().Before(m.blocked[source]) {
		return errMedia
	}
	return nil
}

// Reserve before reading a byte. The windows roll rather than reset at midnight.
func (m *MediaService) budget(n int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	day, hour := n, n
	live := m.costs[:0]
	for _, item := range m.costs {
		age := now.Sub(item.at)
		if age >= 24*time.Hour {
			continue
		}
		live = append(live, item)
		day += item.bytes
		if age < time.Hour {
			hour += item.bytes
		}
	}
	m.costs = live
	if day > 24_000_000_000 || hour > 5_000_000_000 {
		return false
	}
	m.costs = append(live, mediaCost{now, n})
	return true
}

// Only fixed labels and counts enter the log. Never use the query,
// candidate path, response, author, location or URL as a label.
func mediaRequestKind(path string, file bool) string {
	if file {
		return "file"
	}
	switch path {
	case "/v1/taxa":
		return "taxa"
	case "/v1/observations":
		return "observations"
	case "/api/3/recordings":
		return "recordings"
	default:
		return "commons"
	}
}
func mediaRecords(data []byte, file bool) int {
	if file {
		return 1
	}
	var envelope struct {
		Results    []struct{}
		Recordings []struct{}
		Query      struct{ Pages map[string]struct{} }
	}
	if json.Unmarshal(data, &envelope) != nil {
		return 0
	}
	return len(envelope.Results) + len(envelope.Recordings) + len(envelope.Query.Pages)
}

func (m *MediaService) fetch(ctx context.Context, source, raw string, file bool) ([]byte, string, error) {
	for attempt := 0; ; attempt++ {
		if err := m.admit(ctx, source); err != nil {
			return nil, "", err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil || file && !safeBirdMedia(req.URL) {
			return nil, "", errMedia
		}
		req.Header.Set("User-Agent", "Steria/1.0 (bird guide; https://github.com/steria-team/steria)")
		start := time.Now()
		res, err := m.client.Do(req)
		code := 0
		if err == nil {
			code = res.StatusCode
		}
		records := 0
		if m.report != nil {
			kind := mediaRequestKind(req.URL.Path, file)
			if code != http.StatusOK {
				m.report(source, kind, code, time.Since(start), false, 0)
			} else {
				defer func() { m.report(source, kind, code, time.Since(start), false, records) }()
			}
		}
		if err != nil {
			return nil, "", errMedia
		} // url.Error includes the XC key.
		if code != 200 {
			res.Body.Close()
			if code == 401 || code == 403 {
				m.mu.Lock()
				m.blocked[source] = time.Now().Add(time.Hour)
				m.mu.Unlock()
			}
			if (code == 429 || code >= 500) && attempt < 2 {
				delay := time.Duration(1<<attempt) * m.interval
				if sec, _ := strconv.Atoi(res.Header.Get("Retry-After")); sec > 0 && sec <= 3600 {
					delay = max(delay, time.Duration(sec)*time.Second)
				}
				if err := awaitMedia(ctx, delay); err != nil {
					return nil, "", err
				}
				continue
			}
			return nil, "", errMedia
		}
		limit := int64(6 << 20)
		if file {
			limit = 16 << 20
		}
		reserve := res.ContentLength
		if reserve < 0 || res.Uncompressed {
			reserve = limit
		}
		if reserve > limit && file && source == "xeno-canto" {
			res.Body.Close()
			return nil, "", errLargeRecording
		}
		if reserve > limit || file && source == "inaturalist" && !m.budget(reserve) {
			res.Body.Close()
			return nil, "", errMedia
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		res.Body.Close()
		if int64(len(data)) > limit && file && source == "xeno-canto" {
			return nil, "", errLargeRecording
		}
		if err != nil || len(data) == 0 || int64(len(data)) > limit {
			return nil, "", errMedia
		}
		typ, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
		records = mediaRecords(data, file)
		return data, typ, nil
	}
}
func (m *MediaService) read(ctx context.Context, source, endpoint string, q url.Values, dst any) error {
	data, _, err := m.fetch(ctx, source, endpoint+"?"+q.Encode(), false)
	if err != nil {
		return err
	}
	if json.Unmarshal(data, dst) != nil {
		return errMedia
	}
	return nil
}
func (m *MediaService) save(ctx context.Context, sci string, v Media, audio bool, reused map[string]bool) (Media, error) {
	if m.bucket == nil {
		if audio {
			return Media{}, errBucket
		}
		return v, nil
	}
	save := func(raw string) (string, error) {
		source := "inaturalist"
		if audio {
			source = "xeno-canto"
		} else if v.Source == "Wikimedia Commons" {
			source = "commons"
		}
		key := mediaObjectKey(sci, raw)
		// The current source has already passed the attribution, exact
		// taxon and licence checks. Reuse only its identical file URL.
		if reused[key] {
			if m.report != nil {
				m.report(source, "file", 200, 0, true, 1)
			}
			return key, nil
		}
		data, typ, err := m.fetch(ctx, source, raw, true)
		if err != nil {
			return "", err
		}
		detected := http.DetectContentType(data)
		if audio {
			if !strings.HasPrefix(typ, "audio/") && !strings.HasPrefix(detected, "audio/") {
				return "", errMedia
			}
			if strings.HasPrefix(detected, "text/") {
				return "", errMedia
			}
			if !strings.HasPrefix(typ, "audio/") {
				typ = detected
			}
		} else {
			switch detected {
			case "image/jpeg", "image/png", "image/webp":
				typ = detected
			default:
				return "", errMedia
			}
		}
		return key, m.bucket.put(ctx, key, typ, data)
	}
	key, err := save(v.URL)
	if err != nil {
		return Media{}, err
	}
	v.Key = key
	if v.ThumbnailURL != "" {
		v.ThumbnailKey = key
		if v.ThumbnailURL != v.URL {
			thumb, err := save(v.ThumbnailURL)
			if err != nil {
				return Media{}, err
			}
			v.ThumbnailKey = thumb
		}
	}
	v.URL = ""
	v.ThumbnailURL = ""
	return v, nil
}
func (m *MediaService) Lookup(ctx context.Context, scientific string) (MediaResult, error) {
	return m.refresh(ctx, scientific, nil)
}
func (m *MediaService) refresh(ctx context.Context, scientific string, previous []Media) (MediaResult, error) {
	var result MediaResult
	if len(previous) > 0 {
		result.reused = map[string]bool{}
		for _, v := range previous {
			result.reused[v.Key] = true
			result.reused[v.ThumbnailKey] = true
		}
	}
	if len(strings.Fields(scientific)) < 2 {
		return result, errMedia
	}
	photoErr := m.photos(ctx, scientific, &result)
	if photoErr == nil && len(result.Photos) == 0 {
		photoErr = m.commons(ctx, scientific, &result)
	}
	var audioErr error
	if m.AudioEnabled() {
		audioErr = m.voices(ctx, scientific, &result)
	}
	result.reused = nil
	result.PhotosChecked = photoErr == nil
	result.RecordingsChecked = m.AudioEnabled() && audioErr == nil
	return result, errors.Join(photoErr, audioErr)
}

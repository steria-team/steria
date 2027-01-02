package birds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

var errSource = errors.New("bird source unavailable")
var errMissing = errors.New("unknown bird resource")
var errInvalid = errors.New("invalid bird request")

// A single queue per credential, also for retries. Never return raw transport
// errors, bodies or URLs to the application or logs.
type ebird struct {
	key     string
	client  *http.Client
	gate    chan struct{}
	next    time.Time
	spacing time.Duration
	report  func(kind string, status int, elapsed time.Duration, hit bool, count int)
}

func newEBird(key string) *ebird {
	return &ebird{key: key, gate: make(chan struct{}, 1), spacing: time.Second, client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func wait(ctx context.Context, d time.Duration) error {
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
func (e *ebird) get(ctx context.Context, kind, path string, q url.Values, out any) error {
	for attempt := 0; attempt < 3; attempt++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e.gate <- struct{}{}:
		}
		status, err := e.fetch(ctx, kind, path, q, out, attempt)
		<-e.gate
		if err == nil || status != 429 && status < 500 && status != 0 || ctx.Err() != nil {
			return err
		}
	}
	return errSource
}
func (e *ebird) fetch(ctx context.Context, kind, path string, q url.Values, out any, attempt int) (int, error) {
	if time.Until(e.next) > 10*time.Second {
		return http.StatusTooManyRequests, errSource
	}
	if err := wait(ctx, time.Until(e.next)); err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ebird.org/v2/"+path+"?"+q.Encode(), nil)
	if err != nil {
		return 400, errSource
	}
	req.Header.Set("X-eBirdApiToken", e.key)
	req.Header.Set("Accept", "application/json")
	start := time.Now()
	e.next = start.Add(e.spacing)
	resp, err := e.client.Do(req)
	status, n := 0, 0
	defer func() { e.report(kind, status, time.Since(start), false, n) }()
	if err != nil {
		e.next = time.Now().Add(e.spacing << attempt)
		return 0, errSource
	}
	defer resp.Body.Close()
	status = resp.StatusCode
	switch status {
	case http.StatusOK:
		const limit = 20 << 20
		body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil || len(body) > limit || bytes.Equal(bytes.TrimSpace(body), []byte("null")) || json.Unmarshal(body, out) != nil {
			status = 502
			return 422, errSource
		}
		n = recordCount(out)
		return status, nil
	case 401, 403:
		log.Printf("birds: eBird отклонил EBIRD_API_KEY, код %d", status)
		e.next = time.Now().Add(time.Hour)
	case 404, 410:
		return status, errMissing
	default:
		if status == 429 || status >= 500 {
			delay := e.spacing << attempt
			if v, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && v > 0 {
				delay = max(delay, time.Duration(min(v, 3600))*time.Second)
			}
			if v, err := http.ParseTime(resp.Header.Get("Retry-After")); err == nil {
				delay = max(delay, min(time.Hour, time.Until(v)))
			}
			e.next = time.Now().Add(delay)
		}
	}
	return status, errSource
}
func recordCount(v any) int {
	switch x := v.(type) {
	case *[]Observation:
		return len(*x)
	case *[]Hotspot:
		return len(*x)
	case *taxonomy:
		return len(x.Species)
	case *[]taxon:
		return len(*x)
	case *[]string:
		return len(*x)
	case *[]Region:
		return len(*x)
	case *[]rawObservation:
		return len(*x)
	case *[]rawHotspot:
		return len(*x)
	case *[]version:
		return len(*x)
	default:
		return 1
	}
}

type counter struct {
	Source   string `json:"source"`
	Requests int    `json:"requests"`
	Errors   int    `json:"errors"`
	Hits     int    `json:"hits"`
	Limited  int    `json:"rate_limited"`
	Denied   int    `json:"denied"`
	AvgMS    int64  `json:"avg_ms"`
}
type metrics struct {
	mu    sync.Mutex
	dir   string
	hours map[int64]map[string]counter
	dirty bool
}

func (m *metrics) record(source, kind string, status int, elapsed time.Duration, hit bool, n int) {
	log.Printf("birds source=%s kind=%s status=%d elapsed_ms=%d cache_hit=%t records=%d", source, kind, status, elapsed.Milliseconds(), hit, n)
	m.mu.Lock()
	defer m.mu.Unlock()
	hour := time.Now().Unix() / 3600
	for k := range m.hours {
		if k <= hour-168 {
			delete(m.hours, k)
		}
	}
	if m.hours[hour] == nil {
		m.hours[hour] = map[string]counter{}
	}
	c := m.hours[hour][source]
	c.Source = source
	if hit {
		c.Hits++
	} else {
		c.Requests++
		c.AvgMS += elapsed.Milliseconds()
		if status < 200 || status >= 300 {
			c.Errors++
		}
		if status == 429 {
			c.Limited++
		}
		if status == 401 || status == 403 {
			c.Denied++
		}
	}
	m.hours[hour][source] = c
	m.dirty = true
}
func (m *metrics) flush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dirty && m.dir != "" && save(m.dir, "stats", m.hours) == nil {
		m.dirty = false
	}
}
func (m *metrics) totals(days int) []counter {
	m.mu.Lock()
	defer m.mu.Unlock()
	totals := map[string]counter{}
	hour := time.Now().Unix() / 3600
	for k, b := range m.hours {
		if k <= hour-int64(days*24) || k > hour {
			continue
		}
		for source, c := range b {
			v := totals[source]
			v.Source = source
			v.Requests += c.Requests
			v.Hits += c.Hits
			v.Limited += c.Limited
			v.Errors += c.Errors
			v.Denied += c.Denied
			v.AvgMS += c.AvgMS
			totals[source] = v
		}
	}
	out := []counter{}
	for _, v := range totals {
		if v.Requests > 0 {
			v.AvgMS /= int64(v.Requests)
		}
		out = append(out, v)
	}
	return out
}

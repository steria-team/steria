package citymap

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/aiauto"
	"github.com/steria-team/steria/internal/houses"
)

func TestReadOnlyPerformanceBaseline(t *testing.T) {
	data := os.Getenv("PERF_MAP_DIR")
	if data == "" {
		t.Skip("offline fixture path required")
	}
	var dispatched atomic.Int32
	mock := func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		dispatched.Add(1)
		return ResearchResult{}, fmt.Errorf("provider forbidden")
	}
	begun := time.Now()
	index, e := houses.Load()
	if e != nil {
		t.Fatal(e)
	}
	fmt.Printf("LOAD legacy=%.2fms\n", float64(time.Since(begun).Microseconds())/1000)
	begun = time.Now()
	m, e := Load(data, index, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	fmt.Printf("LOAD geometry=%.2fms\n", float64(time.Since(begun).Microseconds())/1000)
	begun = time.Now()
	if e = m.EnableMetropolises(data); e != nil {
		t.Fatal(e)
	}
	fmt.Printf("LOAD metros=%.2fms\n", float64(time.Since(begun).Microseconds())/1000)
	begun = time.Now()
	if e = m.EnableOSMEnrichment(data); e != nil {
		t.Fatal(e)
	}
	fmt.Printf("LOAD samui_sidecar=%.2fms\n", float64(time.Since(begun).Microseconds())/1000)
	begun = time.Now()
	if e = m.EnableCuratedLandmarkPhotos(data); e != nil {
		t.Fatal(e)
	}
	fmt.Printf("LOAD pins=%.2fms\n", float64(time.Since(begun).Microseconds())/1000)
	begun = time.Now()
	m.SetUnifiedFreeClaims(m.FreeBuildingClaims)
	fmt.Printf("LOAD canonical_overlay=%.2fms\n", float64(time.Since(begun).Microseconds())/1000)
	dir := t.TempDir()
	begun = time.Now()
	if e = m.EnableFullResearch(dir, 10, 3, mock); e != nil {
		t.Fatal(e)
	}
	m.SetUnifiedFreeProvider(mock)
	g, e := aiauto.Open(dir, false, false)
	if e != nil {
		t.Fatal(e)
	}
	m.SetAutoAIGuard(g)
	if e = m.EnableUnifiedResearch(dir, 5, 100, 600000, true, mock); e != nil {
		t.Fatal(e)
	}
	if e = m.EnableMskPhotoReview(data, dir); e != nil {
		t.Fatal(e)
	}
	fmt.Printf("LOAD empty_private_journals=%.2fms\n", float64(time.Since(begun).Microseconds())/1000)
	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	rss, _ := os.ReadFile("/proc/self/status")
	var rssLine string
	for _, line := range strings.Split(string(rss), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			rssLine = line
			break
		}
	}
	fmt.Printf("MEM heap_live_MiB=%.2f runtime_sys_MiB=%.2f %s\n", float64(mem.HeapAlloc)/(1<<20), float64(mem.Sys)/(1<<20), rssLine)
	profileDir := os.Getenv("PERF_PROFILE_DIR")
	var cpu *os.File
	if profileDir != "" {
		if e := os.MkdirAll(profileDir, 0700); e != nil {
			t.Fatal(e)
		}
		p, e := os.Create(filepath.Join(profileDir, "alloc-before.pprof"))
		if e != nil {
			t.Fatal(e)
		}
		if e = pprof.Lookup("allocs").WriteTo(p, 0); e != nil {
			t.Fatal(e)
		}
		p.Close()
		cpu, e = os.Create(filepath.Join(profileDir, "cpu-warm.pprof"))
		if e != nil {
			t.Fatal(e)
		}
		if e = pprof.StartCPUProfile(cpu); e != nil {
			t.Fatal(e)
		}
	}
	payloads := map[string][]byte{}
	measure := func(city, operation string, n int, f func() any) {
		// Warm filesystem only: five independent warmups, then measured operation + JSON serialization.
		for range 5 {
			if _, e := json.Marshal(f()); e != nil {
				t.Fatal(e)
			}
		}
		times := make([]float64, 0, n)
		var rawBytes int
		var last []byte
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range n {
			start := time.Now()
			out, e := json.Marshal(f())
			if e != nil {
				t.Fatal(e)
			}
			times = append(times, float64(time.Since(start).Microseconds())/1000)
			rawBytes = len(out)
			if os.Getenv("PERF_COMPRESS") == "1" {
				last = out
			}
		}
		runtime.ReadMemStats(&after)
		sort.Float64s(times)
		p95 := times[(95*n+99)/100-1]
		fmt.Printf("BENCH %s %s n=%d median_ms=%.3f p95_ms=%.3f bytes=%d alloc_B_per_op=%d\n", city, operation, n, times[n/2], p95, rawBytes, (after.TotalAlloc-before.TotalAlloc)/uint64(n))
		if last != nil && len(last) >= 1024 {
			payloads[city+"/"+operation] = last
		}
	}
	for _, s := range []struct {
		city     string
		lon, lat float64
		query    string
	}{
		{"spb", 30.3351, 59.9343, "Невский проспект, 28"},
		{"msk", 37.6175, 55.7558, "Тверская"},
		{"nyc", -73.9857, 40.7484, "Broadway"},
		{"bangkok", 100.5169, 13.7261, "สาทร"},
		{"samui", 100.065, 9.529, "Chaweng"},
	} {
		b := Bounds{s.lon - .004, s.lat - .002, s.lon + .004, s.lat + .002}
		v := m.Features(s.city, b, 17)
		known := 0
		var id, legacyID string
		for _, f := range v.Features {
			if id == "" {
				id = f.ID
				legacyID = f.Properties.LegacyID
			}
			if f.Properties.HasMeaningfulInfo != nil && *f.Properties.HasMeaningfulInfo {
				known++
				if legacyID == "" && (f.Properties.Address != "" || f.Properties.Name != "") {
					id = f.ID
					legacyID = f.Properties.LegacyID
				}
			}
		}
		fmt.Printf("SAMPLE %s bounds=%v zoom=17 count=%d meaningful=%d truncated=%v exact_id=%s legacy_id=%s\n", s.city, b, len(v.Features), known, v.Truncated, id, legacyID)
		exactJSON, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		fmt.Printf("VIEWPORT_JSON_SHA256 %s %x\n", s.city, sha256.Sum256(exactJSON))
		measure(s.city, "viewport17", 30, func() any { return m.Features(s.city, b, 17) })
		measure(s.city, "viewport14", 100, func() any { return m.Features(s.city, b, 14) })
		if os.Getenv("PERF_VIEWPORT_ONLY") == "1" {
			continue
		}
		if id != "" {
			measure(s.city, "exact_detail", 100, func() any {
				d, ok := m.Detail(s.city, id)
				if !ok {
					t.Fatalf("detail failed %s/%s", s.city, id)
				}
				return d
			})
			uid := id
			if s.city == "spb" && legacyID != "" {
				uid = legacyID
			}
			if _, ok := m.UnifiedRead(s.city, uid, "mock-owner", true, index, nil); ok {
				measure(s.city, "exact_canonical_status", 100, func() any {
					d, _ := m.UnifiedRead(s.city, uid, "mock-owner", true, index, nil)
					return ProjectUnifiedAccuracy(d, "expanded")
				})
			}
		}
		if s.city == "spb" {
			measure(s.city, "legacy_lookup", 100, func() any { h, _ := index.Find(s.query); return h })
		} else {
			existing, total, _ := m.HouseFeed(s.city, 0, 20)
			featured := m.FeaturedHouses(s.city)
			fmt.Printf("FEED %s first=%d total=%d featured_metadata=%d\n", s.city, len(existing), total, len(featured))
			measure(s.city, "first_page_plus_featured", 50, func() any {
				h, n, next := m.HouseFeed(s.city, 0, 20)
				return struct {
					H        []houses.House
					N        int
					Next     *int
					Featured []houses.House
				}{h, n, next, m.FeaturedHouses(s.city)}
			})
			suggestions := m.Suggest(s.city, s.query)
			fmt.Printf("SUGGEST %s query=%q count=%d\n", s.city, s.query, len(suggestions))
			measure(s.city, "suggest", 100, func() any { return m.Suggest(s.city, s.query) })
		}
	}
	if cpu != nil {
		pprof.StopCPUProfile()
		cpu.Close()
		runtime.GC()
		p, e := os.Create(filepath.Join(profileDir, "alloc-after.pprof"))
		if e != nil {
			t.Fatal(e)
		}
		if e = pprof.Lookup("allocs").WriteTo(p, 0); e != nil {
			t.Fatal(e)
		}
		p.Close()
	}
	// Compression experiment only AFTER timing/profile collection; no payload
	// is written, only aggregate byte counts and local compressor time.
	keys := make([]string, 0, len(payloads))
	for k := range payloads {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		raw := payloads[k]
		times := make([]float64, 0, 15)
		var compressed int
		for range 15 {
			start := time.Now()
			var b bytes.Buffer
			w, e := gzip.NewWriterLevel(&b, gzip.BestSpeed)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = w.Write(raw); e != nil {
				t.Fatal(e)
			}
			if e = w.Close(); e != nil {
				t.Fatal(e)
			}
			compressed = b.Len()
			times = append(times, float64(time.Since(start).Microseconds())/1000)
		}
		sort.Float64s(times)
		fmt.Printf("GZIP %s raw=%d gzip_best_speed=%d savings=%.1f%% median_compress_ms=%.3f\n", k, len(raw), compressed, 100*(1-float64(compressed)/float64(len(raw))), times[len(times)/2])
	}
	if dispatched.Load() != 0 {
		t.Fatalf("unexpected provider call count %d", dispatched.Load())
	}
	fmt.Printf("PROVIDER_CALLS=0\n")
}

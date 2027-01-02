package birds

import (
	"errors"
	"log"
	"os"
	"slices"
	"time"
)

const inatHourlyBytes = 5_000_000_000
const inatDailyBytes = 24_000_000_000
const inatQuotaFile = "inat_quota"

type quotaReservation struct {
	At    time.Time
	Bytes int64
}

// Load before download on start and again after the background worker lease
// changes hands. Missing means a new store; a damaged store must not reset
// the quota to zero. Do not persist provider URL, taxon or source metadata.
func (m *MediaService) loadQuota(dir string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.quotaDir = dir
	m.costs = nil
	m.quotaUnreadable = false
	records, err := read[[]quotaReservation](dir, inatQuotaFile)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil && records != nil {
		for _, r := range records {
			if r.At.IsZero() || r.Bytes < 0 || r.Bytes > inatDailyBytes {
				err = errMedia
				break
			}
			if time.Since(r.At) < 24*time.Hour {
				m.costs = append(m.costs, mediaCost{r.At, r.Bytes})
			}
		}
		if err == nil {
			return
		}
	}
	m.quotaUnreadable = true
	log.Print("birds iNaturalist media quota unavailable; new downloads blocked")
}

// Reserve before reading a byte. Minute buckets use the *end* of the minute,
// so a restart never makes a reservation expire earlier. This bounds file
// size while preserving conservative sliding-hour and sliding-day limits.
func (m *MediaService) budget(n int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.quotaUnreadable || n < 0 || n > inatHourlyBytes {
		return false
	}
	now := time.Now().UTC()
	day, hour := n, n
	live := make([]mediaCost, 0, len(m.costs)+1)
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
	if day > inatDailyBytes || hour > inatHourlyBytes {
		return false
	}
	if n == 0 {
		return true
	}
	at := now.Truncate(time.Minute).Add(time.Minute)
	next := slices.Clone(live)
	combined := false
	for i := range next {
		if next[i].at.Equal(at) {
			next[i].bytes += n
			combined = true
			break
		}
	}
	if !combined {
		next = append(next, mediaCost{at, n})
	}
	if m.quotaDir != "" {
		records := make([]quotaReservation, 0, len(next))
		for _, item := range next {
			records = append(records, quotaReservation{item.at, item.bytes})
		}
		if save(m.quotaDir, inatQuotaFile, records) != nil {
			return false
		}
		dir, err := os.Open(m.quotaDir)
		if err != nil {
			return false
		}
		err = dir.Sync()
		_ = dir.Close()
		if err != nil {
			// The reservation may already be on disk. Count it
			// conservatively even though no media bytes are admitted.
			m.costs = next
			return false
		}
	}
	m.costs = next
	return true
}

package birds

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const birdProbeOrigin = "https://steria-team.github.io"

type bucketProbeCandidate struct{ kind, key string }
type rangeProbe struct {
	status, sampled                                     int
	rangeOK, cors, privateCache, hourExpiry, safeExpiry bool
}

// Only routine, already committed and licensed media may enter the probe.
// A process samples at most one preview, postcard and audio, irrespective of
// the number of species or repeated toggles. No probe uploads or public route.
func (s *Service) enqueueStoredProbe(t taxon) {
	if s.media.bucket == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.assets[t.Code]
	if a.Scientific != t.Scientific {
		return
	}
	enqueue := func(kind, key string) {
		if key == "" || s.probeScheduled[kind] {
			return
		}
		select {
		case s.probeQueue <- bucketProbeCandidate{kind, key}:
			s.probeScheduled[kind] = true
		default:
		}
	}
	for _, photo := range a.Data.Photos {
		if readinessMedia(photo) {
			enqueue("photo_card", photo.Key)
			enqueue("photo_preview", photo.ThumbnailKey)
		}
	}
	if s.media.AudioEnabled() {
		for _, recording := range a.Data.Recordings {
			if readinessMedia(recording) {
				enqueue("audio", recording.Key)
			}
		}
	}
}

// Separate, bounded read-only diagnostic worker. It does not delay media
// processing or dispatch another request for a reported kind.
func (s *Service) bucketProbeLoop(ctx context.Context) {
	if s.media.bucket == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case candidate := <-s.probeQueue:
			deadline, cancel := context.WithTimeout(ctx, 12*time.Second)
			s.media.bucket.checkReadiness(deadline, candidate)
			cancel()
		}
	}
}

func (b *birdBucket) checkReadiness(ctx context.Context, candidate bucketProbeCandidate) {
	signed := b.sign(candidate.key)
	u, err := url.Parse(signed)
	if err != nil || signed == "" || u.Scheme != "https" || u.Host == "" {
		log.Printf("birds bucket_probe kind=%s signing=false", candidate.kind)
		return
	}
	// A presigned GET is the only credential. Check the same object without
	// any query or Authorization header and stop an unexpectedly public read
	// after its headers; do not download full media.
	u.RawQuery = ""
	u.ForceQuery = false
	anon := b.probeGET(ctx, u.String(), "bytes=0-1", false)
	first := b.probeGET(ctx, signed, "bytes=0-1", true)
	second := b.probeGET(ctx, signed, "bytes=2-", true)
	denied := anon.status == 401 || anon.status == 403 || anon.status == 404
	log.Printf("birds bucket_probe kind=%s signing=true unsigned_status=%d unsigned_denied=%t first_status=%d first_bytes=%d first_range=%t second_status=%d second_bytes=%d second_range=%t cors=%t private_cache=%t safe_expiry=%t hour_expiry=%t",
		candidate.kind, anon.status, denied, first.status, first.sampled, first.rangeOK, second.status, second.sampled, second.rangeOK, first.cors && second.cors, first.privateCache && second.privateCache, first.safeExpiry && second.safeExpiry, first.hourExpiry && second.hourExpiry)
}

func (b *birdBucket) probeGET(ctx context.Context, address, rangeHeader string, inspect bool) rangeProbe {
	var result rangeProbe
	const perRequest = 4 * time.Second
	requestCtx, cancel := context.WithTimeout(ctx, perRequest)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, address, nil)
	if err != nil {
		return result
	}
	req.Header.Set("Origin", birdProbeOrigin)
	req.Header.Set("Range", rangeHeader)
	response, err := b.client.Options().HTTPClient.Do(req)
	if err != nil {
		// Transport errors may embed the presigned URL: never expose them.
		return result
	}
	defer response.Body.Close()
	result.status = response.StatusCode
	if !inspect || result.status != http.StatusPartialContent {
		return result
	}
	start, end, total := int64(0), int64(0), int64(0)
	n, err := fmt.Sscanf(response.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total)
	if err != nil || n != 3 || total <= 2 {
		return result
	}
	expected, limit := int64(2), int64(3)
	if rangeHeader == "bytes=2-" {
		expected, limit = min(2, total-2), int64(2)
		result.rangeOK = start == 2 && end == total-1
	} else {
		result.rangeOK = start == 0 && end == 1
	}
	// Read only the initial bytes; the full object is left for playback.
	data, err := io.ReadAll(io.LimitReader(response.Body, limit))
	result.sampled = len(data)
	result.rangeOK = result.rangeOK && err == nil && int64(result.sampled) == expected
	result.cors = response.Header.Get("Access-Control-Allow-Origin") == birdProbeOrigin
	cacheControl := strings.ToLower(response.Header.Get("Cache-Control"))
	result.privateCache = strings.Contains(cacheControl, "private") && strings.Contains(cacheControl, "must-revalidate")
	if expiry, err := http.ParseTime(response.Header.Get("Expires")); err == nil {
		now := time.Now()
		result.safeExpiry = !expiry.After(now.Add(mediaReuse + 5*time.Second))
		result.hourExpiry = result.safeExpiry && expiry.After(now)
	}
	return result
}

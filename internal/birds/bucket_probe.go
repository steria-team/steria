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
	corsMissing, corsWildcard, corsMismatch, plainRead  bool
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
			deadline, cancel := context.WithTimeout(ctx, 16*time.Second)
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
	// Only on a CORS mismatch, compare a regular credentialless GET on the
	// same signed object. A two-byte read distinguishes a Range-only issue
	// from a general CORS failure without downloading or exposing the asset.
	plainAttempted := !first.cors || !second.cors
	var plain rangeProbe
	if plainAttempted {
		plain = b.probeGET(ctx, signed, "", true)
	}
	log.Printf("birds bucket_probe kind=%s signing=true unsigned_status=%d unsigned_denied=%t first_status=%d first_bytes=%d first_range=%t second_status=%d second_bytes=%d second_range=%t cors=%t private_cache=%t safe_expiry=%t hour_expiry=%t first_cors_exact=%t first_cors_missing=%t first_cors_wildcard=%t first_cors_mismatch=%t second_cors_exact=%t second_cors_missing=%t second_cors_wildcard=%t second_cors_mismatch=%t plain_attempted=%t plain_status=%d plain_bytes=%d plain_read=%t plain_cors_exact=%t plain_cors_missing=%t plain_cors_wildcard=%t plain_cors_mismatch=%t",
		candidate.kind, anon.status, denied, first.status, first.sampled, first.rangeOK, second.status, second.sampled, second.rangeOK, first.cors && second.cors, first.privateCache && second.privateCache, first.safeExpiry && second.safeExpiry, first.hourExpiry && second.hourExpiry,
		first.cors, first.corsMissing, first.corsWildcard, first.corsMismatch, second.cors, second.corsMissing, second.corsWildcard, second.corsMismatch, plainAttempted, plain.status, plain.sampled, plain.plainRead, plain.cors, plain.corsMissing, plain.corsWildcard, plain.corsMismatch)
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
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	response, err := b.client.Options().HTTPClient.Do(req)
	if err != nil {
		// Transport errors may embed the presigned URL: never expose them.
		return result
	}
	defer response.Body.Close()
	result.status = response.StatusCode
	if !inspect {
		return result
	}
	// Never log header values: classify only. Multiple conflicting ACAO
	// header fields are not an exact browser-origin match.
	origins := response.Header.Values("Access-Control-Allow-Origin")
	switch {
	case len(origins) == 0 || len(origins) == 1 && strings.TrimSpace(origins[0]) == "":
		result.corsMissing = true
	case len(origins) == 1 && strings.TrimSpace(origins[0]) == birdProbeOrigin:
		result.cors = true
	case len(origins) == 1 && strings.TrimSpace(origins[0]) == "*":
		result.corsWildcard = true
	default:
		result.corsMismatch = true
	}
	if rangeHeader == "" {
		if result.status == http.StatusOK {
			data, err := io.ReadAll(io.LimitReader(response.Body, 2))
			result.sampled = len(data)
			result.plainRead = err == nil && result.sampled == 2
		}
		return result
	}
	if result.status != http.StatusPartialContent {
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
	cacheControl := strings.ToLower(response.Header.Get("Cache-Control"))
	result.privateCache = strings.Contains(cacheControl, "private") && strings.Contains(cacheControl, "must-revalidate")
	if expiry, err := http.ParseTime(response.Header.Get("Expires")); err == nil {
		now := time.Now()
		result.safeExpiry = !expiry.After(now.Add(mediaReuse + 5*time.Second))
		result.hourExpiry = result.safeExpiry && expiry.After(now)
	}
	return result
}

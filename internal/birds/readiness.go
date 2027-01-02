package birds

import (
	"log"
	"time"
)

// Aggregate metadata only. This is not a claim that a signed URL or original
// media object is readable. Never log per-species IDs or provider responses.
type readiness struct {
	listed, catalogued, photos, bucketPhotos, audio, icons, russian, pending, retry int
}

func (s *Service) homeReadiness(codes []string, taxa taxonomy) readiness {
	var r readiness
	seen := map[string]bool{}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, code := range codes {
		if !speciesID.MatchString(code) || seen[code] {
			continue
		}
		seen[code] = true
		r.listed++
		t, ok := taxa.Species[code]
		if !ok || t.Code != code || t.Scientific == "" {
			r.pending++
			continue
		}
		r.catalogued++
		a := s.assets[code]
		if a.Scientific != t.Scientific {
			a = asset{}
		}
		if a.Checked.IsZero() {
			r.pending++
		}
		if !a.Retry.IsZero() || len(a.Removed) > 0 {
			r.retry++
		}
		name, source := display(s.corrections[code].Name, t.Russian, a.Data.Russian, t.English, t.Scientific)
		if name != "" && (source == "manual" || source == "ebird" || source == "inaturalist") {
			r.russian++
		}
		photo, bucket := false, false
		for _, media := range a.Data.Photos {
			if !readinessMedia(media) {
				continue
			}
			if s.media.bucket != nil && media.Key != "" && media.ThumbnailKey != "" {
				bucket = true
			}
			if media.URL != "" || bucket {
				photo = true
			}
		}
		if photo {
			r.photos++
		}
		if bucket {
			r.bucketPhotos++
		}
		if s.media.AudioEnabled() {
			for _, media := range a.Data.Recordings {
				if readinessMedia(media) && media.Key != "" {
					r.audio++
					break
				}
			}
		}
		if i, ok := s.icons[code]; s.media.bucket != nil && ok && i.Scientific == t.Scientific && iconKey(code, i.Digest) != "" {
			r.icons++
		}
	}
	return r
}

func readinessMedia(media Media) bool {
	return media.Author != "" && media.SourceURL != "" && licensedBirdMedia(media)
}

func (s *Service) reportHomeReadiness() {
	list, err := read[snapshot[[]string]](s.dir, "list_"+home)
	if err != nil || list.At.IsZero() {
		return
	}
	taxa, err := read[snapshot[taxonomy]](s.dir, "taxonomy")
	if err != nil {
		return
	}
	r := s.homeReadiness(list.Data, taxa.Data)
	log.Printf("birds catalogue region=TH-84 listed=%d catalogued=%d photo_metadata=%d bucket_photo_metadata=%d audio_metadata=%d icon_metadata=%d russian_names=%d pending=%d retry=%d updated_at=%s stale=%t", r.listed, r.catalogued, r.photos, r.bucketPhotos, r.audio, r.icons, r.russian, r.pending, r.retry, list.At.UTC().Format(time.RFC3339), time.Since(list.At) >= 7*day || time.Since(taxa.At) >= 30*day)
}

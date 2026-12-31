package citymap

import (
	"sort"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

type sharedFeedItem struct {
	id string
	at time.Time
}
type sharedFeedCache struct {
	revision        uint64
	unifiedRevision uint64
	items           []sharedFeedItem
}

// Only dynamically researched records are considered, never all map
// footprints. Cache per durable journal revision; no repeated disk scan on GET.
// The old static feed is unchanged except a prefix of new saved cards.
func (m *Map) additionalFeed(city string) []sharedFeedItem {
	r := m.research
	if r == nil && m.unified == nil {
		return nil
	}
	m.sharedFeedMu.Lock()
	defer m.sharedFeedMu.Unlock()
	unifiedRevision, unifiedCandidates := m.unifiedFeed(city)
	revision := uint64(0)
	if r != nil {
		r.mu.Lock()
		revision = r.revision
	}
	if cached, ok := m.sharedFeeds[city]; ok && cached.revision == revision && cached.unifiedRevision == unifiedRevision {
		if r != nil {
			r.mu.Unlock()
		}
		return cached.items
	}
	candidates := map[string]time.Time{}
	if r != nil {
		for k, rec := range r.db.Records {
			var id string
			var ok bool
			if id, ok = strings.CutPrefix(k, purposeKey(city, "")); ok {
				if len(rec.Info) == 0 && len(rec.FactClaims) == 0 {
					continue
				}
			} else if id, ok = strings.CutPrefix(k, photoKey(city, "")); ok {
				if rec.Photo == nil || !validLicensedPhoto(rec.Photo) {
					continue
				}
			} else if city == "msk" {
				id, ok = strings.CutPrefix(k, key(city, ""))
				if !ok || len(rec.Info) == 0 && len(rec.FactClaims) == 0 {
					continue
				}
			} else {
				continue
			}
			if rec.At.After(candidates[id]) {
				candidates[id] = rec.At
			}
		}
		r.mu.Unlock()
	}
	for id, at := range unifiedCandidates {
		if at.After(candidates[id]) {
			candidates[id] = at
		}
	}
	var output []sharedFeedItem
	for id, at := range candidates {
		f, ok := m.Feature(city, id)
		if !ok || MetroCity(city) && f.Properties.HasInfo {
			continue
		}
		d, ok := m.Detail(city, id)
		if !ok {
			continue
		}
		h, ok := d.House.(houses.House)
		if !ok {
			continue
		}
		actual := h.Photo != nil
		for _, field := range []string{"purpose", "original_purpose", "years", "architect", "style"} {
			x := h.BuildingFacts[field]
			if len(x.Sources) > 0 {
				actual = true
			}
		}
		if !actual {
			continue
		}
		output = append(output, sharedFeedItem{id, at})
	}
	sort.Slice(output, func(i, j int) bool {
		if output[i].at.Equal(output[j].at) {
			return output[i].id < output[j].id
		}
		return output[i].at.After(output[j].at)
	})
	if m.sharedFeeds == nil {
		m.sharedFeeds = map[string]sharedFeedCache{}
	}
	m.sharedFeeds[city] = sharedFeedCache{revision: revision, unifiedRevision: unifiedRevision, items: output}
	return output
}

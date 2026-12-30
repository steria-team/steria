package pictures

import (
	"context"
	"errors"
	"github.com/steria-team/steria/internal/citymap"
	"net/url"
	"strings"
	"time"
)

// Yandex image result URLs are never downloaded or returned. A safe Commons
// File *page* can only supply a title to the independent Commons metadata API.
func yandexCommonsFileTitle(raw string) string {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Hostname() != "commons.wikimedia.org" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery ||
		!strings.HasPrefix(u.Path, "/wiki/File:") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") || strings.Contains(strings.ToLower(u.EscapedPath()), "%5c") {
		return ""
	}
	title := strings.ReplaceAll(strings.TrimPrefix(u.Path, "/wiki/"), "_", " ")
	if !safeMskDirectTitle(title) {
		return ""
	}
	lower := strings.ToLower(title)
	if !strings.HasSuffix(lower, ".jpg") && !strings.HasSuffix(lower, ".jpeg") && !strings.HasSuffix(lower, ".png") {
		return ""
	}
	return title
}

func yandexCommonsTitles(ctx context.Context, req citymap.ResearchRequest, discover yandexPhotoDiscover) ([]string, error) {
	if req.City != "msk" || req.Scope != "building" || !req.ExplicitPhoto || !req.AllowYandexPhotoDiscovery || discover == nil {
		return nil, nil
	}
	name, address := queryText(req.Name), queryText(req.Address)
	if name == "" && address == "" {
		return nil, nil
	}
	query := strings.TrimSpace(name+" "+address) + " Москва фасад site:commons.wikimedia.org"
	searchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	results, e := discover(searchCtx, query)
	if e != nil {
		return nil, errors.New("Yandex photo discovery failed")
	} // no raw provider response
	seen := map[string]bool{}
	var titles []string
	for _, r := range results[:min(20, len(results))] {
		if title := yandexCommonsFileTitle(r.Page); title != "" && !seen[title] {
			seen[title] = true
			titles = append(titles, title)
			if len(titles) == 4 {
				break
			}
		}
	}
	return titles, nil
}

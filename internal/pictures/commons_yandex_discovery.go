package pictures

import (
	"context"
	"crypto/md5" // Wikimedia's public, non-security filename shard convention.
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/citymap"
)

// Yandex result URLs are untrusted discovery hints. Never request their
// URLs or thumbnails. Both parsers return only a safe Commons File title.
func yandexCommonsURL(raw, host string) *url.URL {
	if len(raw) == 0 || len(raw) > 2048 || strings.Contains(raw, "#") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != host || u.Opaque != "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return nil
	}
	escaped := strings.ToLower(u.EscapedPath())
	if strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%5c") || !utf8.ValidString(u.Path) {
		return nil
	}
	return u
}

func yandexSafeCommonsTitle(name string) string {
	title := "File:" + strings.ReplaceAll(name, "_", " ")
	if !safeMskDirectTitle(title) {
		return ""
	}
	lower := strings.ToLower(title)
	if !strings.HasSuffix(lower, ".jpg") && !strings.HasSuffix(lower, ".jpeg") && !strings.HasSuffix(lower, ".png") {
		return ""
	}
	return title
}

func yandexCommonsFileTitle(raw string) string {
	u := yandexCommonsURL(raw, "commons.wikimedia.org")
	if u == nil || !strings.HasPrefix(u.Path, "/wiki/File:") {
		return ""
	}
	return yandexSafeCommonsTitle(strings.TrimPrefix(u.Path, "/wiki/File:"))
}

// A canonical Wikimedia upload path exposes the original filename. This is
// NOT a permission/subject signal: local-language Wikipedia files (including
// fair use), noncanonical paths and unrelated hosts are not Commons hints.
// Require both hash shards and (for thumbnails) the exact original filename
// in the derived raster thumbnail suffix. Hashing is only path validation,
// not authentication: independently validate metadata before accepting a photo.
func yandexCommonsImageTitle(raw string) string {
	u := yandexCommonsURL(raw, "upload.wikimedia.org")
	if u == nil || !strings.HasPrefix(u.Path, "/wikipedia/commons/") {
		return ""
	}
	path := strings.TrimPrefix(u.Path, "/wikipedia/commons/")
	parts := strings.Split(path, "/")
	thumb := len(parts) == 5 && parts[0] == "thumb"
	if thumb {
		parts = parts[1:]
	}
	if (!thumb && len(parts) != 3) || (thumb && len(parts) != 4) {
		return ""
	}
	name := parts[2]
	// Upload paths use underscores for spaces in the canonical filename.
	// Reject aliases/dot segments instead of normalizing a noncanonical path.
	if strings.Contains(name, " ") || name == "" || name == "." || name == ".." {
		return ""
	}
	title := yandexSafeCommonsTitle(name)
	if title == "" {
		return ""
	}
	digest := md5.Sum([]byte(name))
	shard := hex.EncodeToString(digest[:])
	if parts[0] != shard[:1] || parts[1] != shard[:2] {
		return ""
	}
	if thumb {
		widthText, suffix, ok := strings.Cut(parts[3], "px-")
		if !ok || suffix != name || len(widthText) == 0 || len(widthText) > 5 ||
			strings.Trim(widthText, "0123456789") != "" || widthText[0] == '0' {
			return ""
		}
		width, err := strconv.Atoi(widthText)
		if err != nil || width < 1 || width > 10000 {
			return ""
		}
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
	results, err := discover(searchCtx, query)
	if err != nil {
		return nil, errors.New("Yandex photo discovery failed")
	} // no raw provider response
	seen := map[string]bool{}
	var titles []string
	for _, r := range results[:min(20, len(results))] {
		// Preserve provider order and at most one candidate per hit. Prefer
		// the direct File page, falling back to an original/canonical thumb
		// upload URL in Image. Never consider the untrusted Thumbnail field.
		title := yandexCommonsFileTitle(r.Page)
		if title == "" {
			title = yandexCommonsImageTitle(r.Image)
		}
		if title != "" && !seen[title] {
			seen[title] = true
			titles = append(titles, title)
			if len(titles) == 4 {
				break
			}
		}
	}
	return titles, nil
}

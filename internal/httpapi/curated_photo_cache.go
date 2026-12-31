package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/houses"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const curatedPrivateCacheMax = 100 << 20

var errCuratedPolicy = errors.New("reviewed media source refused access")

// CuratedLandmarksConfigured is one authoritative gate for metadata and bytes.
// Old staged false values may remain; only the exact emergency override
// and private mode/durable directory control the approved default.
func CuratedLandmarksConfigured() bool {
	return auth.OwnerOnlyEnabled() && os.Getenv("CURATED_LANDMARKS_EMERGENCY_OFF") != "true" && os.Getenv("MAP_RESEARCH_DIR") != ""
}
func curatedPhotoCacheDir() string {
	if !CuratedLandmarksConfigured() {
		return ""
	}
	dir := os.Getenv("MAP_RESEARCH_DIR")
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "curated-photo-cache-v1")
}
func validPinnedCachePhoto(p *houses.Photo) bool {
	if p == nil || p.SourceBytes <= 0 || p.SourceBytes > 5<<20 || !p.DisplayOnly() || len(p.SourceSHA256) != 64 || strings.ToLower(p.SourceSHA256) != p.SourceSHA256 {
		return false
	}
	_, e := hex.DecodeString(p.SourceSHA256)
	return e == nil
}
func syncPhotoCacheDir(path string) error {
	d, e := os.Open(path)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func readCuratedPhoto(path string, p *houses.Photo) (*photoFile, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, int64(p.SourceBytes)+1))
	if e != nil || len(b) != p.SourceBytes {
		return nil, errors.New("reviewed cached photo size changed")
	}
	digest := sha256.Sum256(b)
	if hex.EncodeToString(digest[:]) != p.SourceSHA256 || http.DetectContentType(b) != "image/jpeg" {
		return nil, errors.New("reviewed cached photo content changed")
	}
	return &photoFile{photoCacheKey(p), "image/jpeg", b}, nil
}
func (proxy *photoProxy) fetchCurated(ctx context.Context, p *houses.Photo) (*photoFile, error) {
	if proxy.curatedDir == "" || !validPinnedCachePhoto(p) {
		return nil, errors.New("private curated photo unavailable")
	}
	if e := os.MkdirAll(proxy.curatedDir, 0700); e != nil {
		return nil, e
	}
	dest := filepath.Join(proxy.curatedDir, p.SourceSHA256+".jpg")
	if f, e := readCuratedPhoto(dest, p); e == nil {
		return f, nil
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	lock, e := lockCuratedSource(ctx, filepath.Join(proxy.curatedDir, "source.lock"))
	if e != nil {
		return nil, e
	}
	defer lock.Close()
	// Another process may have safely filled the exact file while we waited.
	if f, e := readCuratedPhoto(dest, p); e == nil {
		return f, nil
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	paused := filepath.Join(proxy.curatedDir, "source-paused")
	if _, e := os.Stat(paused); e == nil || !os.IsNotExist(e) {
		return nil, errors.New("reviewed media source paused")
	}
	active := filepath.Join(proxy.curatedDir, "source-inflight")
	if _, e := os.Stat(active); e == nil || !os.IsNotExist(e) {
		return nil, errors.New("reviewed media source outcome unknown")
	}
	marker := filepath.Join(proxy.curatedDir, p.SourceSHA256+".attempt")
	f, e := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, errors.New("reviewed photo already attempted or unavailable")
	}
	if _, e = f.WriteString("attempted\n"); e == nil {
		e = f.Sync()
	}
	if x := f.Close(); e == nil {
		e = x
	}
	if e != nil {
		return nil, e
	}
	if e = syncPhotoCacheDir(proxy.curatedDir); e != nil {
		return nil, e
	}
	entries, e := os.ReadDir(proxy.curatedDir)
	if e != nil {
		return nil, e
	}
	var count int64
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".jpg") {
			info, e := entry.Info()
			if e != nil {
				return nil, e
			}
			count += info.Size()
		}
	}
	if count+int64(p.SourceBytes) > curatedPrivateCacheMax {
		return nil, errors.New("private photo cache full")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	af, e := os.OpenFile(active, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	if _, e = af.WriteString("request in flight\n"); e == nil {
		e = af.Sync()
	}
	if x := af.Close(); e == nil {
		e = x
	}
	if e != nil {
		return nil, e
	}
	if e = syncPhotoCacheDir(proxy.curatedDir); e != nil {
		return nil, e
	}
	// A crash or unknown transport leaves this global marker. Only observed
	// HTTP failure or verified response is settled; never silently continue
	// after an unknown source outcome during a rolling deployment.
	file, _, e := proxy.request(ctx, p)
	if e != nil {
		if errors.Is(e, errCuratedPolicy) {
			f, x := os.OpenFile(paused, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if x == nil {
				_, x = f.WriteString("source refusal\n")
				if x == nil {
					x = f.Sync()
				}
				if y := f.Close(); x == nil {
					x = y
				}
				if x == nil {
					x = syncPhotoCacheDir(proxy.curatedDir)
				}
			}
			if x != nil && !os.IsExist(x) {
				return nil, x
			}
			if x = os.Remove(active); x != nil {
				return nil, x
			}
			if x = syncPhotoCacheDir(proxy.curatedDir); x != nil {
				return nil, x
			}
		}
		return nil, e
	}
	if len(file.body) != p.SourceBytes || http.DetectContentType(file.body) != "image/jpeg" {
		return nil, errors.New("reviewed original content type or size changed")
	}
	tmp, e := os.CreateTemp(proxy.curatedDir, ".verified-photo-")
	if e != nil {
		return nil, e
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, e = tmp.Write(file.body); e == nil {
		e = tmp.Sync()
	}
	if x := tmp.Close(); e == nil {
		e = x
	}
	if e != nil {
		return nil, e
	}
	if e = os.Rename(path, dest); e != nil {
		return nil, e
	}
	if e = syncPhotoCacheDir(proxy.curatedDir); e != nil {
		return nil, e
	}
	if e = os.Remove(active); e != nil {
		return nil, e
	}
	if e = syncPhotoCacheDir(proxy.curatedDir); e != nil {
		return nil, e
	}
	return file, nil
}

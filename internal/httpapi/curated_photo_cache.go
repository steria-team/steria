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

func curatedPhotoCacheDir() string {
	if !auth.OwnerOnlyEnabled() || os.Getenv("MAP_CURATED_LANDMARK_PHOTOS_ENABLED") != "true" {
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
	proxy.curatedMu.Lock()
	defer proxy.curatedMu.Unlock()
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
	paused := filepath.Join(proxy.curatedDir, "source-paused")
	if _, e := os.Stat(paused); e == nil || !os.IsNotExist(e) {
		return nil, errors.New("reviewed media source paused")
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
	if count+int64(3*(5<<20)) > curatedPrivateCacheMax {
		return nil, errors.New("private photo cache full")
	}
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
	return file, nil
}

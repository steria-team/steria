package httpapi

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

const (
	photoCacheBytes = 64 << 20
	photoMaxBytes   = 4 << 20
	// How many photos to load from Wikimedia at a time.
	photoLoads   = 3
	photoTimeout = 12 * time.Second
	// Generic on purpose: names neither the project nor its owner.
	photoUserAgent = "building-photo-proxy/1.0"
)

type photoFile struct {
	id, contentType string
	body            []byte
}

// photoProxy serves photos from Wikimedia Commons, which often refuses the
// requests of browsers and apps. It only loads the photos of known houses.
type photoProxy struct {
	curatedDir string
	find       func(id string) (*houses.Photo, bool)
	client     *http.Client
	slots      chan struct{}
	limit      int

	mutex   sync.Mutex
	size    int
	files   map[string]*list.Element
	recent  *list.List // of *photoFile, the last used first
	loading map[string]*photoLoad
}

type photoLoad struct {
	done chan struct{}
	file *photoFile
	err  error
}

func newPhotoProxy(find func(id string) (*houses.Photo, bool)) *photoProxy {
	return &photoProxy{
		curatedDir: curatedPhotoCacheDir(),
		find:       find,
		client:     &http.Client{},
		slots:      make(chan struct{}, photoLoads),
		limit:      photoCacheBytes,
		files:      map[string]*list.Element{},
		recent:     list.New(),
		loading:    map[string]*photoLoad{},
	}
}

func (proxy *photoProxy) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	photo, ok := proxy.find(request.PathValue("id"))
	if !ok {
		writeError(writer, http.StatusNotFound, "No such photo")
		return
	}
	file, err := proxy.get(request.Context(), photo)
	if err != nil {
		if request.Context().Err() == nil {
			log.Printf("photo %s: %v", photo.Page, err)
		}
		writer.Header().Set("Cache-Control", "no-store")
		writeError(writer, http.StatusBadGateway, "Could not load the photo")
		return
	}
	header := writer.Header()
	header.Set("Content-Type", file.contentType)
	header.Set("Content-Length", strconv.Itoa(len(file.body)))
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Link", "<"+photo.Page+`>; rel="license"`)
	if photo.DisplayOnly() && photo.LicenseURL != "" {
		header.Set("Link", "<"+photo.LicenseURL+`>; rel="license", <`+photo.Page+`>; rel="describedby"`)
	}
	// The ID changes together with the photo.
	if houses.MapHouseID(photo.ID) {
		header.Set("Cache-Control", "no-cache")
	} else {
		header.Set("Cache-Control", "public, max-age=2592000, immutable")
	}
	writer.Write(file.body)
}

// get returns the photo from memory or loads it, once for all who wait for it.
func photoCacheKey(p *houses.Photo) string {
	if houses.MapHouseID(p.ID) {
		return p.ID + "|" + p.Source + "|" + p.SourceSHA256
	}
	return p.ID
}
func (proxy *photoProxy) get(ctx context.Context, photo *houses.Photo) (*photoFile, error) {
	proxy.mutex.Lock()
	if element, ok := proxy.files[photoCacheKey(photo)]; ok {
		proxy.recent.MoveToFront(element)
		proxy.mutex.Unlock()
		return element.Value.(*photoFile), nil
	}
	load, ok := proxy.loading[photoCacheKey(photo)]
	if !ok {
		load = &photoLoad{done: make(chan struct{})}
		proxy.loading[photoCacheKey(photo)] = load
		// Goes on without the first visitor: others may wait for it too.
		go proxy.run(load, photo)
	}
	proxy.mutex.Unlock()
	select {
	case <-load.done:
		return load.file, load.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// photoStatus is the refusal of Wikimedia to give a photo.
type photoStatus int

func (status photoStatus) Error() string { return fmt.Sprintf("status %d", int(status)) }

// first loads the first of the pictures that exists: a file narrower than 960
// pixels has no preview of this size. They stay in memory, so an approval
// does not load them again.
func (proxy *photoProxy) first(ctx context.Context, id string, sources []string) (file *photoFile, source string, err error) {
	err = errors.New("no pictures")
	for i, source := range sources {
		file, err = proxy.get(ctx, &houses.Photo{ID: strconv.Itoa(i) + "-" + id, Source: source})
		if err == nil {
			return file, source, nil
		}
		// «Too many requests» is not a reason to ask for a larger file.
		if status := photoStatus(0); !errors.As(err, &status) || status != 400 && status != 404 {
			break
		}
	}
	return nil, "", err
}

func (proxy *photoProxy) run(load *photoLoad, photo *houses.Photo) {
	ctx, cancel := context.WithTimeout(context.Background(), photoTimeout)
	defer cancel()
	load.file, load.err = proxy.fetch(ctx, photo)

	proxy.mutex.Lock()
	defer proxy.mutex.Unlock()
	delete(proxy.loading, photoCacheKey(photo))
	if load.err == nil {
		proxy.files[photoCacheKey(photo)] = proxy.recent.PushFront(load.file)
		proxy.size += len(load.file.body)
		for proxy.size > proxy.limit {
			oldest := proxy.recent.Remove(proxy.recent.Back()).(*photoFile)
			delete(proxy.files, oldest.id)
			proxy.size -= len(oldest.body)
		}
	}
	close(load.done)
}

// fetch loads the photo and, when asked to come back in a moment, does so once.
func (proxy *photoProxy) fetch(ctx context.Context, photo *houses.Photo) (*photoFile, error) {
	if photo.LocalAsset != "" {
		raw, err := citymap.MytishchiReviewedPhotoBytes(photo)
		if err != nil {
			return nil, err
		}
		return &photoFile{photoCacheKey(photo), "image/jpeg", raw}, nil
	}
	select {
	case proxy.slots <- struct{}{}:
		defer func() { <-proxy.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if photo.SourceBytes > 0 {
		return proxy.fetchCurated(ctx, photo)
	}
	file, wait, err := proxy.request(ctx, photo)
	if err == nil || wait <= 0 || wait > 5*time.Second {
		return file, err
	}
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		return nil, err
	}
	file, _, err = proxy.request(ctx, photo)
	return file, err
}

func (proxy *photoProxy) request(ctx context.Context, photo *houses.Photo) (*photoFile, time.Duration, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, photo.Source, nil)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("User-Agent", photoUserAgent)
	if photo.SourceSHA256 != "" {
		request.Header.Set("User-Agent", "Steria/1.0 (building architecture research; https://github.com/steria-team/steria)")
		request.Header.Set("Accept", "image/jpeg")
	}
	client := proxy.client
	if houses.MapHouseID(photo.ID) {
		copy := *client
		copy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if photo.SourceBytes > 0 || len(via) >= 4 || req.URL.Scheme != "https" || (req.URL.Hostname() != "upload.wikimedia.org" && req.URL.Hostname() != "thumb.wikimedia.org") || req.URL.Port() != "" || req.URL.User != nil || !strings.HasPrefix(req.URL.Path, "/wikipedia/commons/") || req.URL.Hostname() == "thumb.wikimedia.org" && !strings.HasPrefix(req.URL.Path, "/wikipedia/commons/thumb/") {
				return errors.New("restricted photo redirect")
			}
			return nil
		}
		client = &copy
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if photo.SourceBytes > 0 && (response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusUnauthorized) {
			return nil, 0, errCuratedPolicy
		}
		seconds, _ := strconv.Atoi(response.Header.Get("Retry-After"))
		return nil, time.Duration(seconds) * time.Second, photoStatus(response.StatusCode)
	}
	contentType := response.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "image/") || houses.MapHouseID(photo.ID) && !strings.HasPrefix(contentType, "image/jpeg") && !strings.HasPrefix(contentType, "image/png") {
		return nil, 0, fmt.Errorf("not an image: %q", contentType)
	}
	limit := photoMaxBytes
	if photo.SourceSHA256 != "" && photo.SourceBytes > 0 && photo.SourceBytes <= 5<<20 {
		limit = photo.SourceBytes
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, int64(limit)+1))
	if err != nil {
		return nil, 0, err
	}
	if len(body) > limit || photo.SourceBytes > 0 && len(body) != photo.SourceBytes {
		return nil, 0, errors.New("photo is too large")
	}
	if photo.SourceSHA256 != "" {
		digest := sha256.Sum256(body)
		if hex.EncodeToString(digest[:]) != photo.SourceSHA256 {
			return nil, 0, errors.New("reviewed photo content changed")
		}
	}
	return &photoFile{photoCacheKey(photo), contentType, body}, 0, nil
}

package birds

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go/logging"
)

// Store only object keys. Presign at the HTTP projection boundary, never in the
// catalogue, so a persisted snapshot survives credential and URL rotation.
type birdBucket struct {
	client *s3.Client
	signer *s3.PresignClient
	name   string
	mu     sync.Mutex
	links  map[string]*list.Element
	order  list.List
}

const (
	mediaLinkTTL  = 24 * time.Hour
	mediaReuse    = time.Hour
	maxMediaLinks = 4096
	mediaControl  = "private, must-revalidate"
)

type signedMedia struct {
	key, url string
	until    time.Time
}

func (b *birdBucket) discard(key string) {
	if e := b.links[key]; e != nil {
		b.order.Remove(e)
		delete(b.links, key)
	}
}
func (b *birdBucket) invalidate(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.discard(key)
}

var errBucket = errors.New("bird storage unavailable")

func openBirdBucket(env func(string) string) *birdBucket {
	value := func(k string) string { return strings.TrimSpace(env("BIRDS_BUCKET_" + k)) }
	name, endpoint, region, id, secret := value("NAME"), value("ENDPOINT"), value("REGION"), value("ACCESS_KEY_ID"), value("SECRET_ACCESS_KEY")
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || name == "" || region == "" || id == "" || secret == "" {
		return nil
	}
	return newBirdBucket(s3.Options{
		BaseEndpoint: aws.String(strings.TrimRight(endpoint, "/")), Region: region,
		Credentials: credentials.NewStaticCredentialsProvider(id, secret, ""),
		HTTPClient:  &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, name)
}

// New Railway buckets use virtual-hosted-style addressing on this exact
// endpoint. Keep the existing path-style behavior for legacy storage hosts,
// local fixtures and any other configured S3-compatible endpoint.
func railwayVirtualHost(endpoint *string) bool {
	return endpoint != nil && (*endpoint == "https://t3.storageapi.dev" || *endpoint == "https://t3.storageapi.dev/")
}

func newBirdBucket(o s3.Options, name string) *birdBucket {
	o.UsePathStyle = !railwayVirtualHost(o.BaseEndpoint)
	o.Logger = logging.Nop{}
	o.RetryMaxAttempts = 3
	o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	c := s3.New(o)
	return &birdBucket{client: c, signer: s3.NewPresignClient(c), name: name, links: make(map[string]*list.Element)}
}
func mediaObjectKey(species, raw string) string {
	sum := sha256.Sum256([]byte(species + "\x00" + raw))
	return "birds/v1/" + hex.EncodeToString(sum[:])
}
func (b *birdBucket) put(ctx context.Context, key, contentType string, data []byte) error {
	_, err := b.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &b.name, Key: &key, ContentType: &contentType, Body: bytes.NewReader(data),
		// A gateway which ignores the per-request expiry must revalidate.
		CacheControl: aws.String(mediaControl), Expires: aws.Time(time.Unix(0, 0).UTC())})
	if err != nil {
		return errBucket
	}
	b.invalidate(key)
	return nil
}
func (b *birdBucket) sign(key string) string {
	if b == nil || !strings.HasPrefix(key, "birds/v1/") || strings.Contains(key, "..") {
		return ""
	}
	// Credentials are static and local. Reuse a URL only for the first
	// hour of its 24h lifetime so returning PWAs can hit the browser cache.
	// Keep the bound per bucket and drop old entries in issuance order.
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now().UTC().Truncate(time.Second)
	for first := b.order.Front(); first != nil; first = b.order.Front() {
		entry := first.Value.(signedMedia)
		if entry.until.After(now) && !entry.until.After(now.Add(mediaReuse)) {
			break
		}
		b.discard(entry.key)
	}
	if hit := b.links[key]; hit != nil {
		return hit.Value.(signedMedia).url
	}
	until := now.Add(mediaReuse)
	// An absolute deadline is essential: a relative max-age would begin at
	// the time of a delayed GET, potentially outliving its signature.
	p, err := b.signer.PresignGetObject(context.Background(), &s3.GetObjectInput{
		Bucket: &b.name, Key: &key, ResponseExpires: &until,
		ResponseCacheControl: aws.String(mediaControl),
	}, s3.WithPresignExpires(mediaLinkTTL))
	if err != nil {
		return ""
	}
	if len(b.links) >= maxMediaLinks {
		b.discard(b.order.Front().Value.(signedMedia).key)
	}
	b.links[key] = b.order.PushBack(signedMedia{key, p.URL, until})
	return p.URL
}
func (b *birdBucket) remove(ctx context.Context, key string) error {
	if !strings.HasPrefix(key, "birds/v1/") || strings.Contains(key, "..") {
		return errBucket
	}
	_, err := b.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &b.name, Key: &key})
	if err != nil {
		return errBucket
	}
	b.invalidate(key)
	return nil
}

func (m *MediaService) Public(items []Media) []Media {
	out := make([]Media, 0, len(items))
	for _, v := range items {
		if v.Key != "" {
			v.URL = m.bucket.sign(v.Key)
			v.ThumbnailURL = m.bucket.sign(v.ThumbnailKey)
		}
		if !licensedBirdMedia(v) || v.URL == "" || v.Author == "" || v.License == "" || v.SourceURL == "" || v.LicenseURL == "" {
			continue
		}
		v.Key = ""
		v.ThumbnailKey = ""
		v.Sonogram = ""
		out = append(out, v)
	}
	return out
}
func (m *MediaService) Remove(ctx context.Context, old, current []Media) error {
	if m.bucket == nil {
		return nil
	}
	retained := map[string]bool{"": true}
	for _, v := range current {
		retained[v.Key] = true
		retained[v.ThumbnailKey] = true
	}
	var result error
	for _, v := range old {
		for _, key := range []string{v.Key, v.ThumbnailKey} {
			if !retained[key] {
				if err := m.bucket.remove(ctx, key); err != nil {
					result = err
				}
				retained[key] = true
			}
		}
	}
	return result
}

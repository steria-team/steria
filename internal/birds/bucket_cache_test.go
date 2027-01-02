package birds

import (
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestMediaCacheWindowAndInvalidation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := testGuide(t)
		fixtureMediaWithBucket(t, s)
		b := s.media.bucket
		const key = "birds/v1/recording"
		first := b.sign(key)
		parsed, err := url.Parse(first)
		if err != nil || parsed.Query().Get("X-Amz-SignedHeaders") != "host" || parsed.Query().Get("response-cache-control") != "private, must-revalidate" {
			t.Fatal("invalid signed GET")
		}
		signed, err := time.Parse("20060102T150405Z", parsed.Query().Get("X-Amz-Date"))
		if err != nil || parsed.Query().Get("X-Amz-Expires") != "86400" {
			t.Fatal("unexpected signing time")
		}
		deadline, err := http.ParseTime(parsed.Query().Get("response-expires"))
		if err != nil || deadline.Sub(signed) != time.Hour {
			t.Fatal("private browser cache deadline")
		}
		time.Sleep(time.Hour - time.Second)
		if b.sign(key) != first || time.Until(signed.Add(24*time.Hour)) < 23*time.Hour {
			t.Fatal("cache missed or signature too old")
		}
		time.Sleep(time.Second)
		if b.sign(key) == first || len(b.links) != 1 || b.order.Len() != 1 {
			t.Fatal("did not rotate expired link")
		}
		if b.put(t.Context(), key, "audio/mpeg", []byte{1, 2}) != nil || len(b.links) != 0 || b.order.Len() != 0 {
			t.Fatal("overwrite must invalidate old URL")
		}
		if b.sign(key) == "" || b.remove(t.Context(), key) != nil || len(b.links) != 0 || b.order.Len() != 0 {
			t.Fatal("delete must invalidate old URL")
		}
	})
}
func TestMediaCacheCapacityAndParallelReads(t *testing.T) {
	s, _ := testGuide(t)
	fixtureMediaWithBucket(t, s)
	b := s.media.bucket
	const prefix = "birds/v1/capacity/"
	// Exercise eviction independently of signing throughput.
	for i := range maxMediaLinks {
		key := prefix + strconv.Itoa(i)
		b.links[key] = b.order.PushBack(signedMedia{key, "fixture", time.Now().UTC().Truncate(time.Second).Add(mediaReuse)})
	}
	const key = prefix + "new"
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			for range 10 {
				if b.sign(key) == "" {
					t.Error("missing signature")
				}
			}
		})
	}
	wg.Wait()
	if len(b.links) != maxMediaLinks || b.order.Len() != maxMediaLinks || b.links[prefix+"0"] != nil || b.links[key] == nil {
		t.Fatal("incorrect eviction or duplicate insertion")
	}
}

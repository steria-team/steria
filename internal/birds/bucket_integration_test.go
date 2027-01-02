//go:build integration

package birds

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Requires both an explicit test build and explicit confirmation of the
// exact bucket. Never log the signed URL, SDK error text or object bytes.
func TestPrivateBucketRoundTrip(t *testing.T) {
	target := os.Getenv("BIRDS_S3_TEST_BUCKET")
	if target == "" {
		t.Skip("set BIRDS_S3_TEST_BUCKET to the exact test bucket name")
	}
	if os.Getenv("BIRDS_BUCKET_NAME") != target {
		t.Fatal("bucket confirmation does not match")
	}
	if ca := os.Getenv("BIRDS_S3_TEST_CA"); ca != "" {
		u, err := url.Parse(os.Getenv("BIRDS_BUCKET_ENDPOINT"))
		if err != nil || !net.ParseIP(u.Hostname()).IsLoopback() {
			t.Fatal("test CA is for a loopback fixture only")
		}
		raw, err := os.ReadFile(ca)
		pool := x509.NewCertPool()
		if err != nil || !pool.AppendCertsFromPEM(raw) {
			t.Fatal("invalid local test CA")
		}
		previous := http.DefaultTransport
		local := previous.(*http.Transport).Clone()
		local.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}
		http.DefaultTransport = local
		t.Cleanup(func() { local.CloseIdleConnections(); http.DefaultTransport = previous })
	}
	b := openBirdBucket(os.Getenv)
	if b == nil {
		t.Fatal("incomplete private bucket configuration")
	}
	key := "birds/v1/integration/" + rand.Text()
	data := []byte("Steria private S3 round trip " + rand.Text())
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	if b.put(ctx, key, "application/octet-stream", data) != nil {
		t.Fatal("temporary PUT failed")
	}
	removed := false
	defer func() {
		if !removed {
			cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
			defer stop()
			if b.remove(cleanup, key) != nil {
				t.Error("cleanup failed for temporary object", key)
			}
		}
	}()
	signed := b.sign(key)
	parsed, err := url.Parse(signed)
	if err != nil || parsed.Scheme != "https" || parsed.Query().Get("X-Amz-Signature") == "" {
		t.Fatal("signature unavailable")
	}
	if parsed.Query().Get("X-Amz-Expires") != "86400" || parsed.Query().Get("X-Amz-SignedHeaders") != "host" || b.sign(key) != signed {
		t.Fatal("unstable or range-bound signature")
	}
	deadline, err := http.ParseTime(parsed.Query().Get("response-expires"))
	if err != nil || time.Until(deadline) > mediaReuse || time.Until(deadline) < mediaReuse-time.Minute {
		t.Fatal("invalid HTTP cache time")
	}
	parsed.RawQuery = ""
	origin := os.Getenv("BIRDS_S3_TEST_ORIGIN")
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(raw, part string) (int, []byte) {
		req, e := http.NewRequestWithContext(ctx, "GET", raw, nil)
		if e != nil {
			t.Fatal("invalid object URL")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if part != "" {
			req.Header.Set("Range", part)
		}
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal("object GET failed")
		}
		defer resp.Body.Close()
		if resp.StatusCode == 200 || resp.StatusCode == 206 {
			if origin != "" && resp.Header.Get("Access-Control-Allow-Origin") != origin && resp.Header.Get("Access-Control-Allow-Origin") != "*" {
				t.Fatal("missing media CORS", resp.StatusCode)
			}
			exp, err := http.ParseTime(resp.Header.Get("Expires"))
			if err != nil || !exp.Equal(deadline) || resp.Header.Get("Cache-Control") != mediaControl {
				t.Fatal("unexpected cache headers", resp.StatusCode, resp.Header.Get("Cache-Control"), resp.Header.Get("Expires"))
			}
			if resp.StatusCode == 206 {
				if !strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes ") || !strings.HasSuffix(resp.Header.Get("Content-Range"), "/"+strconv.Itoa(len(data))) {
					t.Fatal("missing Content-Range")
				}
			}
		}
		out, e := io.ReadAll(io.LimitReader(resp.Body, 1024))
		if e != nil {
			t.Fatal("object body unavailable")
		}
		return resp.StatusCode, out
	}
	if status, _ := get(parsed.String(), ""); status != 403 && status != 401 && status != 404 {
		t.Fatal("anonymous read was not denied", status)
	}
	if status, body := get(signed, ""); status != 200 || !bytes.Equal(body, data) {
		t.Fatal("signed GET mismatch", status)
	}
	if status, body := get(signed, "bytes=0-5"); status != 206 || !bytes.Equal(body, data[:6]) {
		t.Fatal("range GET mismatch", status)
	}
	if status, body := get(signed, "bytes=0-1"); status != 206 || !bytes.Equal(body, data[:2]) {
		t.Fatal("two-byte audio probe failed", status)
	}
	if status, body := get(signed, "bytes=2-"); status != 206 || !bytes.Equal(body, data[2:]) {
		t.Fatal("open-ended audio range failed", status)
	}
	if b.remove(ctx, key) != nil {
		t.Fatal("temporary DELETE failed")
	}
	removed = true
	if status, _ := get(signed, ""); status != 404 && status != 403 {
		t.Fatal("object still accessible after removal", status)
	}
	t.Log("PUT, private access, signed GET, absolute HTTP cache expiry, Range 206 including 0-1 and 2-, DELETE and removal verified")
}

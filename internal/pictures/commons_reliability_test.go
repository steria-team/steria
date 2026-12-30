package pictures

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

func TestCommonsReliabilityHTTP200AndSharedGate(t *testing.T) {
	now := time.Now().UTC()
	gate := citymap.OpenCommonsCircuit(t.TempDir(), func() time.Time { return now })
	calls := 0
	client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body := `{"batchcomplete":true}`
		if calls == 1 {
			body = `{"error":{"code":"maxlag","info":"secret raw text"}}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	params := url.Values{"generator": {"geosearch"}}
	ctx, _ := withCommonsGate(context.Background(), citymap.ResearchRequest{CommonsGate: gate, PhotoOrigin: "automatic"})
	_, err := queryCommonsPhotos(ctx, client, params)
	f := citymap.PhotoFailureFor(err)
	if f.Code != "commons_maxlag" || f.APICode != "maxlag" || f.Status != 200 || f.Operation != "geosearch" || calls != 1 {
		t.Fatal(f, calls)
	}
	_, err = queryCommonsPhotos(ctx, client, params)
	if f := citymap.PhotoFailureFor(err); f.Code != "commons_backoff" || calls != 1 {
		t.Fatal(f, calls)
	}
	now = f.RetryAt.Add(time.Second)
	_, err = queryCommonsPhotos(ctx, client, params)
	if f := citymap.PhotoFailureFor(err); f.Detail != "manual_probe_required" || calls != 1 {
		t.Fatal(f, calls)
	}
	paid, _ := withCommonsGate(context.Background(), citymap.ResearchRequest{CommonsGate: gate, PhotoOrigin: "manual", AllowYandexPhotoDiscovery: true})
	if _, b := beginCommons(paid, "discovery", true); b.Detail != "manual_probe_required" {
		t.Fatal(b)
	}
	manual, _ := withCommonsGate(context.Background(), citymap.ResearchRequest{CommonsGate: gate, PhotoOrigin: "manual"})
	if _, err = queryCommonsPhotos(manual, client, params); err != nil || calls != 2 {
		t.Fatal(err, calls)
	}
	if _, err = queryCommonsPhotos(ctx, client, params); err != nil || calls != 3 {
		t.Fatal(err, calls)
	}
}
func TestCommonsReliabilitySafeDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		body              string
		status            int
		code, api, detail string
	}{
		{`{"error":{"code":"private-secret","info":"TOKEN"}}`, 200, "commons_api_error", "other", "api_code"},
		{`{"error":{"code":"badvalue"}}`, 200, "commons_request_invalid", "badvalue", "api_code"},
		{`{"error":{"code":"maxlag"}}`, 503, "commons_maxlag", "maxlag", "api_code"},
		{`{}`, 429, "commons_rate_limited", "", "http"},
		{`null`, 200, "commons_invalid_response", "", "json"},
		{`{}`, 200, "commons_invalid_response", "", "json"},
		{`{"query":{"pages":null}}`, 200, "commons_invalid_response", "", "json"},
		{`{"batchcomplete":true}junk`, 200, "commons_invalid_response", "", "json"},
	} {
		t.Run(tc.code+tc.body, func(t *testing.T) {
			client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {"application/json"}, "Retry-After": {"120"}}, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})}
			_, err := queryCommonsPhotos(context.Background(), client, url.Values{"generator": {"search"}})
			f := citymap.PhotoFailureFor(err)
			if f.Code != tc.code || f.APICode != tc.api || f.Detail != tc.detail || f.Status != tc.status || f.Operation != "named_search" || f.RetryAt.Before(time.Now().Add(119*time.Second)) {
				t.Fatal(f)
			}
		})
	}
	client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
		return nil, &net.DNSError{Err: "sensitive", Name: "private"}
	})}
	_, err := queryCommonsPhotos(context.Background(), client, url.Values{"generator": {"search"}})
	if f := citymap.PhotoFailureFor(err); f.Code != "photo_network" || f.Detail != "dns" || f.Status != 0 || f.Operation != "named_search" {
		t.Fatal(f)
	}
}

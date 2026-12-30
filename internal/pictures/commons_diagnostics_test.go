package pictures

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func TestCommonsTypedPhotoFailure(t *testing.T) {
	for _, tc := range []struct {
		name, body, code string
		status           int
		transportErr     error
	}{
		{"maxlag", "{\"error\":{\"code\":\"maxlag\",\"info\":\"private-secret\"}}", "commons_maxlag", 200, nil},
		{"429", "", "commons_rate_limited", 429, nil},
		{"503", "", "commons_unavailable", 503, nil},
		{"403", "", "commons_auth", 403, nil},
		{"invalid json", "{\"query\":", "commons_invalid_response", 200, nil},
		{"unknown code", "{\"error\":{\"code\":\"private-secret\",\"info\":\"private-secret\"}}", "commons_api_error", 200, nil},
		{"bad shape", "{\"error\":{\"code\":[]}}", "commons_invalid_response", 200, nil},
		{"cancel", "", "photo_cancelled", 0, context.Canceled},
		{"timeout", "", "photo_timeout", 0, context.DeadlineExceeded},
		{"network", "", "photo_network", 0, errors.New("private-secret")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if tc.transportErr != nil {
					return nil, tc.transportErr
				}
				return &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})}
			req := citymap.ResearchRequest{City: "msk", Scope: "building", Address: "улица Каховка, 14 к1", Lat: 55.5, Lon: 37.5, AllowYandexPhotoDiscovery: true}
			paid := 0
			p, err := findCommonsBuildingPhoto(context.Background(), req, client, func(context.Context, string) ([]WebPhoto, error) { paid++; return nil, nil })
			f := citymap.PhotoFailureFor(err)
			if p != nil || err == nil || f.Code != tc.code || f.Status != tc.status || calls != 1 || paid != 0 || strings.Contains(err.Error(), "private-secret") {
				t.Fatal(p, f, calls, paid, err)
			}
			// The second curated source endpoint uses the same classification.
			calls = 0
			ok, err := commonsExactDepicts(context.Background(), client, 123, "Q1")
			f = citymap.PhotoFailureFor(err)
			if ok || err == nil || f.Code != tc.code || f.Status != tc.status || calls != 1 || strings.Contains(err.Error(), "private-secret") {
				t.Fatal(ok, f, calls, err)
			}
		})
	}
}

func TestCommonsRedirectFailureDoesNotExposeURL(t *testing.T) {
	client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://private.example/secret-query"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})}
	_, err := queryCommonsPhotos(context.Background(), client, url.Values{"action": {"query"}})
	if f := citymap.PhotoFailureFor(err); f.Code != "commons_redirect_denied" || strings.Contains(err.Error(), "secret-query") {
		t.Fatal(f, err)
	}
}

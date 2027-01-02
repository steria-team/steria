package birds

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func probeFixtureBucket(t *testing.T, mode string) (*birdBucket, *[]int) {
	t.Helper()
	calls := []int{}
	b := newBirdBucket(s3.Options{
		BaseEndpoint: aws.String("https://fixture.invalid"), Region: "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider("fixture-probe-id", "fixture-probe-secret", ""),
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != birdProbeOrigin {
				t.Error("probe is not a credentialless GET with intended origin")
			}
			if r.URL.Query().Get("X-Amz-Signature") == "" {
				calls = append(calls, 0)
				return tripResponse(403, "private"), nil
			}
			if mode == "transport" {
				return nil, errors.New("fixture private signed URL")
			}
			q := r.URL.Query()
			resp := &http.Response{StatusCode: 206, Header: http.Header{
				"Access-Control-Allow-Origin": {birdProbeOrigin},
				"Cache-Control":               {q.Get("response-cache-control")},
				"Expires":                     {q.Get("response-expires")},
			}}
			// Header literals are canonicalized by Header.Set.
			resp.Header.Set("Access-Control-Allow-Origin", birdProbeOrigin)
			switch r.Header.Get("Range") {
			case "bytes=0-1":
				calls = append(calls, 1)
				resp.Header.Set("Content-Range", "bytes 0-1/8")
				resp.Body = io.NopCloser(strings.NewReader("ab"))
			case "bytes=2-":
				calls = append(calls, 2)
				resp.Header.Set("Content-Range", "bytes 2-7/8")
				resp.Body = io.NopCloser(strings.NewReader("cdefgh"))
			case "":
				calls = append(calls, 3)
				resp.StatusCode = http.StatusOK
				resp.Body = io.NopCloser(strings.NewReader("abcdefgh"))
			default:
				t.Fatal("unexpected range")
			}
			switch mode {
			case "invalid-range":
				resp.Header.Set("Content-Range", "bad")
			case "wrong-start":
				resp.Header.Set("Content-Range", "bytes 3-7/8")
			case "no-cors":
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Expires")
				resp.Header.Del("Cache-Control")
			case "range-no-cors":
				if r.Header.Get("Range") != "" {
					resp.Header.Del("Access-Control-Allow-Origin")
				}
			case "wildcard":
				resp.Header.Set("Access-Control-Allow-Origin", "*")
			case "mismatch":
				resp.Header.Set("Access-Control-Allow-Origin", "https://other-origin.invalid")
			case "multiple":
				resp.Header.Add("Access-Control-Allow-Origin", "https://other-origin.invalid")
			case "full-object":
				resp.StatusCode = 200
			}
			return resp, nil
		})},
	}, "test")
	return b, &calls
}

func TestBucketReadinessProbeSafeRangeAndLogs(t *testing.T) {
	old := log.Writer()
	defer log.SetOutput(old)
	for _, mode := range []string{"success", "invalid-range", "wrong-start", "no-cors", "range-no-cors", "wildcard", "mismatch", "multiple", "full-object", "transport"} {
		t.Run(mode, func(t *testing.T) {
			b, calls := probeFixtureBucket(t, mode)
			var output bytes.Buffer
			log.SetOutput(&output)
			b.checkReadiness(t.Context(), bucketProbeCandidate{"audio", "birds/v1/fixture-object"})
			line := output.String()
			if !strings.Contains(line, "unsigned_status=403 unsigned_denied=true") {
				t.Fatal("unsigned privacy check missing")
			}
			if mode == "success" {
				for _, want := range []string{"first_status=206 first_bytes=2 first_range=true", "second_status=206 second_bytes=2 second_range=true", "cors=true private_cache=true safe_expiry=true hour_expiry=true"} {
					if !strings.Contains(line, want) {
						t.Fatal("probe did not confirm", want, line)
					}
				}
				if len(*calls) != 3 || (*calls)[0] != 0 || (*calls)[1] != 1 || (*calls)[2] != 2 {
					t.Fatal(*calls)
				}
			} else if strings.Contains(line, "first_range=true second_status=206 second_bytes=2 second_range=true cors=true private_cache=true safe_expiry=true hour_expiry=true") {
				t.Fatal("probe incorrectly reported complete success")
			}
			switch mode {
			case "success":
				if !strings.Contains(line, "first_cors_exact=true first_cors_missing=false first_cors_wildcard=false first_cors_mismatch=false") || !strings.Contains(line, "plain_attempted=false") {
					t.Fatal("exact origin misclassified")
				}
			case "no-cors", "range-no-cors", "wildcard", "mismatch", "multiple":
				for _, want := range []string{"plain_attempted=true plain_status=200 plain_bytes=2 plain_read=true", "cors=false"} {
					if !strings.Contains(line, want) {
						t.Fatal("missing bounded nonrange comparison", want)
					}
				}
				if len(*calls) != 4 || (*calls)[3] != 3 {
					t.Fatal("nonrange comparison repeated", *calls)
				}
				switch mode {
				case "no-cors", "range-no-cors":
					if !strings.Contains(line, "first_cors_exact=false first_cors_missing=true") || !strings.Contains(line, "second_cors_exact=false second_cors_missing=true") {
						t.Fatal("missing header not classified")
					}
					if mode == "range-no-cors" && !strings.Contains(line, "plain_cors_exact=true") {
						t.Fatal("Range-only failure not distinguished")
					}
					if mode == "no-cors" && !strings.Contains(line, "plain_cors_exact=false plain_cors_missing=true") {
						t.Fatal("nonrange missing header not classified")
					}
				case "wildcard":
					if !strings.Contains(line, "first_cors_exact=false first_cors_missing=false first_cors_wildcard=true first_cors_mismatch=false") {
						t.Fatal("wildcard misclassified as exact or mismatch")
					}
				case "mismatch", "multiple":
					if !strings.Contains(line, "first_cors_exact=false first_cors_missing=false first_cors_wildcard=false first_cors_mismatch=true") {
						t.Fatal("different or multiple header values not classified")
					}
				}
			}
			for _, restricted := range []string{"fixture-object", "fixture.invalid", "fixture-probe-id", "fixture-probe-secret", "X-Amz", "private signed URL", "other-origin.invalid"} {
				if strings.Contains(line, restricted) {
					t.Fatal("probe logs leaked details")
				}
			}
		})
	}
	var output bytes.Buffer
	log.SetOutput(&output)
	b, _ := probeFixtureBucket(t, "success")
	b.checkReadiness(t.Context(), bucketProbeCandidate{"photo_card", "not-a-bird-key"})
	if !strings.Contains(output.String(), "signing=false") {
		t.Fatal("invalid reference signed")
	}
	if r := b.probeGET(t.Context(), "\n", "bytes=0-1", true); r.status != 0 {
		t.Fatal(r)
	}
}

func TestBucketProbeOneRoutineLicensedAssetPerKind(t *testing.T) {
	s := fixtureMediaService(t)
	taxonRow := taxon{Code: "comkin1", Scientific: fixtureMediaSci}
	s.enqueueStoredProbe(taxonRow) // no bucket
	b, _ := probeFixtureBucket(t, "success")
	s.media.bucket, s.media.token = b, "fixture-xc"
	s.assets[taxonRow.Code] = asset{Scientific: "another species"}
	s.enqueueStoredProbe(taxonRow)
	if len(s.probeQueue) != 0 {
		t.Fatal("wrong species queued")
	}
	photo := Media{Source: "iNaturalist", SourceURL: "https://www.inaturalist.org/photos/123", Author: "Fixture", License: "CC BY", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", Key: "birds/v1/photo", ThumbnailKey: "birds/v1/thumb"}
	audio := Media{Source: "xeno-canto", SourceURL: "https://xeno-canto.org/321", Author: "Fixture", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", Key: "birds/v1/audio"}
	bad := Media{Source: "iNaturalist", License: "©", Key: "birds/v1/invalid"}
	s.assets[taxonRow.Code] = asset{Scientific: fixtureMediaSci, Data: MediaResult{Photos: []Media{bad, photo}, Recordings: []Media{bad, audio}}}
	for range 10 {
		s.enqueueStoredProbe(taxonRow)
	}
	if len(s.probeQueue) != 3 || len(s.probeScheduled) != 3 {
		t.Fatal("probe repeated or missed media")
	}
	capture := workerLog{events: make(chan string, 32)}
	old := log.Writer()
	log.SetOutput(capture)
	defer log.SetOutput(old)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.bucketProbeLoop(ctx) }()
	defer func() { cancel(); <-done }()
	for _, kind := range []string{"photo_card", "photo_preview", "audio"} {
		awaitWorkerLog(t, capture, "birds bucket_probe kind="+kind+" signing=true")
	}
	s.enqueueStoredProbe(taxonRow)
	if len(s.probeQueue) != 0 {
		t.Fatal("repeated diagnostic")
	}
}

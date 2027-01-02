package birds

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestRailwayBucketAddressingExactEndpoint(t *testing.T) {
	const name = "fixture-bucket"
	const key = "birds/v1/existing-object"
	for _, tc := range []struct {
		endpoint, host, path string
		virtual              bool
	}{
		{"https://t3.storageapi.dev", name + ".t3.storageapi.dev", "/" + key, true},
		{"https://t3.storageapi.dev/", name + ".t3.storageapi.dev", "/" + key, true},
		{"https://storage.railway.app", "storage.railway.app", "/" + name + "/" + key, false},
		{"https://fixture.invalid", "fixture.invalid", "/" + name + "/" + key, false},
		{"https://t3.storageapi.dev.example.invalid", "t3.storageapi.dev.example.invalid", "/" + name + "/" + key, false},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			var methods []string
			b := newBirdBucket(s3.Options{
				BaseEndpoint: aws.String(tc.endpoint), Region: "auto",
				Credentials: credentials.NewStaticCredentialsProvider("fixture", "fixture-secret", ""),
				HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if r.URL.Host != tc.host || r.URL.Path != tc.path {
						t.Fatal("write/delete did not address existing object correctly")
					}
					methods = append(methods, r.Method)
					return tripResponse(200, ""), nil
				})},
			}, name)
			if b.client.Options().UsePathStyle == tc.virtual {
				t.Fatal("wrong addressing mode")
			}
			signed, err := url.Parse(b.sign(key))
			if err != nil || signed.Host != tc.host || signed.Path != tc.path || signed.Query().Get("X-Amz-SignedHeaders") != "host" || signed.Query().Get("X-Amz-Signature") == "" {
				t.Fatal("presigned GET did not address existing object")
			}
			if b.sign(key) == "" {
				t.Fatal("presigned cache unavailable")
			}
			if b.put(t.Context(), key, "audio/mpeg", []byte{1, 2}) != nil || b.remove(t.Context(), key) != nil || len(methods) != 2 || methods[0] != "PUT" || methods[1] != "DELETE" {
				t.Fatal("existing write/delete addressing changed unexpectedly")
			}
		})
	}
	for _, endpoint := range []string{"http://t3.storageapi.dev", "https://t3.storageapi.dev:443", "https://t3.storageapi.dev/path", "https://t3.storageapi.dev?", "https://t3.storageapi.dev#", "https://user@t3.storageapi.dev"} {
		if railwayVirtualHost(&endpoint) {
			t.Fatal("nonexact endpoint enabled virtual-host mode")
		}
	}
	if railwayVirtualHost(nil) {
		t.Fatal("default endpoint enabled virtual-host mode")
	}
}

func TestOpenRailwayBucketUsesDocumentedVirtualHost(t *testing.T) {
	env := map[string]string{"BIRDS_BUCKET_NAME": "fixture-bucket", "BIRDS_BUCKET_ENDPOINT": "https://t3.storageapi.dev/", "BIRDS_BUCKET_REGION": "auto", "BIRDS_BUCKET_ACCESS_KEY_ID": "fixture", "BIRDS_BUCKET_SECRET_ACCESS_KEY": "fixture-secret"}
	b := openBirdBucket(func(k string) string { return env[k] })
	if b == nil || b.client.Options().UsePathStyle {
		t.Fatal("configured Railway endpoint did not enable virtual hosting")
	}
	signed, err := url.Parse(b.sign("birds/v1/object"))
	if err != nil || signed.Host != "fixture-bucket.t3.storageapi.dev" || signed.Path != "/birds/v1/object" {
		t.Fatal("wrong virtual-host presigned address")
	}
}

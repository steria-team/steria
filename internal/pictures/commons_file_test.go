package pictures

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCommonsFile(t *testing.T) {
	answer := `{"batchcomplete":true,"query":{"pages":[{"title":"File:A.jpg","pageid":1,"imageinfo":[{"thumburl":"https://upload.wikimedia.org/wikipedia/commons/thumb/a/ab/A.jpg/960px-A.jpg","extmetadata":{"Artist":{"value":"<a href=\"x\">Автор &amp; друг</a>"},"LicenseShortName":{"value":"CC BY-SA 4.0"},"LicenseUrl":{"value":"http://creativecommons.org/licenses/by-sa/4.0/"}}}]}]}}`
	client := &http.Client{Transport: fileAnswer(func(r *http.Request) string {
		if r.URL.Query().Get("titles") != "File:A.jpg" {
			t.Error(r.URL)
		}
		return answer
	})}
	p, err := commonsFile(t.Context(), "File:A.jpg", client)
	if err != nil || p.Author != "Автор & друг" || p.License != "CC BY-SA 4.0" || p.LicenseURL != "https://creativecommons.org/licenses/by-sa/4.0/" || !strings.HasSuffix(p.Source, "/960px-A.jpg") {
		t.Fatalf("%+v %v", p, err)
	}
	answer = `{"batchcomplete":true}`
	if p, err = commonsFile(t.Context(), "File:A.jpg", client); p != nil || err != nil {
		t.Fatalf("a file that is not there: %+v %v", p, err)
	}
}

type fileAnswer func(*http.Request) string

func (f fileAnswer) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(f(r))), Request: r}, nil
}

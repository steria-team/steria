package pictures

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// Reduced actual wildcard group from https://www.mos.ru/robots.txt,
// reviewed 2026-12-31. Values below are real directive shapes. The fake
// page is never fetched from the web by this test.
const reviewedMoscowRobots = `Clean-param: referrer
User-agent: *
Allow: */event/337206257/
Disallow: /?*
Disallow: */*?action=*
Disallow: */*?utm_source=*
Disallow: */local*
Disallow: */afisha/event*
Disallow: *MessageSearch*
Disallow: *onsite_from*
Disallow: /search
User-agent: Twitterbot
Allow: /altmosprx/api/1/share*
`

func TestReviewedMoscowWildcardRules(t *testing.T) {
	cases := map[string]string{
		"/news/item/123/":               "",
		"/afisha/event/337206257/":      "",
		"/afisha/event/337999999/":      "robots_disallow",
		"/city/local/hidden":            "robots_disallow",
		"/news/item/123/?action=secret": "robots_disallow",
		"/news/item/123/?utm_source=x":  "robots_disallow",
		"/news/onsite_from123":          "robots_disallow",
		"/news/MessageSearch/":          "robots_disallow",
		"/search":                       "robots_disallow",
	}
	for path, want := range cases {
		if got := robotsDecision(reviewedMoscowRobots, path, true); got != want {
			t.Errorf("%s got %q want %q", path, got, want)
		}
	}
	if robotsAllows(reviewedMoscowRobots, "/news/item/123/") {
		t.Fatal("unreviewed host/legacy wildcard extension")
	}
	for _, rules := range []string{
		"User-agent: *\nDisallow: malformed",
		"User-agent: *\nDisallow: *%zz",
		"User-agent: *\nCrawl-delay: 5",
		"User-agent: *\nRequest-rate: 1/m",
		"User-agent: *\nUnknown-rule: x",
		"User-agent: Other\nDisallow:",
	} {
		if got := robotsDecision(rules, "/news/item/123/", true); got != "robots_invalid" {
			t.Fatal("unsupported policy allowed", got)
		}
	}
	if got := robotsDecision("User-agent: *\nDisallow: *private*\nUser-agent: SteriaBuildingResearchBot\nDisallow: /", "/news/item/123/", true); got != "robots_disallow" {
		t.Fatal("specific deny ignored", got)
	}
}

func TestReviewedMoscowReadReasonsNoBypass(t *testing.T) {
	for _, tc := range []struct {
		name, target, rules, pageType, header string
		pageStatus, robotsStatus, calls       int
		want                                  string
	}{
		{"allowed", "https://www.mos.ru/news/item/123/", reviewedMoscowRobots, "text/html", "", 200, 200, 2, ""},
		{"path deny", "https://www.mos.ru/search", reviewedMoscowRobots, "text/html", "", 200, 200, 1, "robots_disallow"},
		{"invalid", "https://www.mos.ru/news/item/123/", "User-agent: *\nBad: x", "", "", 200, 200, 1, "robots_invalid"},
		{"AI signal", "https://www.mos.ru/news/item/123/", reviewedMoscowRobots + "\nContent-Signal: ai-input=no", "", "", 200, 200, 1, "robots_content"},
		{"query still forbidden", "https://www.mos.ru/news/item/123/?action=secret", reviewedMoscowRobots, "", "", 200, 200, 0, "host_or_route"},
		{"unapproved host", "https://other.example/news/item/123/", reviewedMoscowRobots, "", "", 200, 200, 0, "host_or_route"},
		{"missing policy", "https://www.mos.ru/news/item/123/", reviewedMoscowRobots, "", "", 200, 404, 1, "robots_fetch"},
		{"redirect not followed", "https://www.mos.ru/news/item/123/", reviewedMoscowRobots, "", "", 302, 200, 2, "page_status"},
		{"header deny", "https://www.mos.ru/news/item/123/", reviewedMoscowRobots, "text/html", "nosnippet", 200, 200, 2, "page_header"},
		{"PDF still denied", "https://www.mos.ru/news/item/123/", reviewedMoscowRobots, "application/pdf", "", 200, 200, 2, "page_mime"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: retrievalTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Hostname() != "www.mos.ru" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
					t.Fatal("unexpected destination/auth", req.URL)
				}
				res := &http.Response{StatusCode: tc.pageStatus, Header: http.Header{"Content-Type": []string{tc.pageType}}, Body: io.NopCloser(strings.NewReader("public article")), Request: req}
				if req.URL.Path == "/robots.txt" {
					res.StatusCode = tc.robotsStatus
					res.Header.Set("Content-Type", "text/plain")
					res.Body = io.NopCloser(strings.NewReader(tc.rules))
				} else {
					res.Header.Set("X-Robots-Tag", tc.header)
					res.Header.Set("Location", "https://127.0.0.1/private")
				}
				return res, nil
			})}
			r := &managedRetrieval{sourceHosts: map[string]bool{"www.mos.ru": true}, unifiedPolicy: true}
			got, err := r.readAuthorized(t.Context(), tc.target, client)
			if calls != tc.calls {
				t.Fatal(calls, tc.calls)
			}
			if tc.want == "" {
				if err != nil || got != "public article" {
					t.Fatal(got, err)
				}
				return
			}
			if got != "" || sourceReadReason(err) != tc.want || !(errors.Is(err, errRetrievalPolicy) || errors.Is(err, errRetrievalUnavailable) || errors.Is(err, errRetrievalNotAllowed)) {
				t.Fatal(got, err, sourceReadReason(err))
			}
		})
	}
}

// Optional exact public policy snapshot supplied by the developer. CI uses
// the fixed representative fixture above, not an external network request.
func TestReviewedMoscowActualRobotsFixture(t *testing.T) {
	p := os.Getenv("UNIFIED_MOS_ROBOTS_FIXTURE")
	if p == "" {
		t.Skip("no offline full policy fixture")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := robotsDecision(string(raw), "/news/item/123/", true); got != "" {
		t.Fatal(got)
	}
	for _, path := range []string{"/search", "/city/local/hidden", "/news/item/123/?action=secret", "/afisha/event/337999999/"} {
		if got := robotsDecision(string(raw), path, true); got != "robots_disallow" {
			t.Fatal(path, got)
		}
	}
}

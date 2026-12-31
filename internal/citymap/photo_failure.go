package citymap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"regexp"
	"time"
)

// PhotoFailure contains only reviewed diagnostics. No provider text, URL,
// request body, headers, token or personal content is retained.
type PhotoFailure struct {
	Code      string    `json:"photo_failure_code,omitempty"`
	Status    int       `json:"photo_failure_status,omitempty"`
	APICode   string    `json:"photo_failure_api_code,omitempty"`
	Operation string    `json:"photo_failure_operation,omitempty"`
	Detail    string    `json:"photo_failure_detail,omitempty"`
	RetryAt   time.Time `json:"photo_failure_retry_at,omitzero"`
}

func NewPhotoFailure(code string, status int) PhotoFailure {
	return sanitizePhotoFailure(PhotoFailure{Code: code, Status: status})
}

func sanitizePhotoFailure(f PhotoFailure) PhotoFailure {
	if f.Code == "" {
		return PhotoFailure{}
	}
	switch f.Code {
	case "commons_maxlag", "commons_rate_limited", "commons_unavailable", "commons_auth", "commons_api_error", "commons_http_error", "commons_invalid_response", "commons_redirect_denied", "commons_request_invalid", "commons_backoff", "photo_timeout", "photo_cancelled", "photo_network", "photo_search_other":
	default:
		f.Code = "photo_search_other"
	}
	if f.Status < 100 || f.Status > 599 {
		f.Status = 0
	}
	switch f.APICode {
	case "", "maxlag", "ratelimited", "throttled", "readapidenied", "permissiondenied", "badtoken", "notloggedin", "readonly", "internal_api_error", "backend-failure", "badvalue", "missingparam", "invalidparammix", "invalidtitle", "unknown_action", "paramvalidator-badvalue", "other":
	default:
		if !CommonsSearchCode(f.APICode) {
			f.APICode = "other"
		}
	}
	switch f.Operation {
	case "", "geosearch", "named_search", "exact_title", "depicts", "discovery":
	default:
		f.Operation = ""
	}
	switch f.Detail {
	case "", "dns", "timeout", "cancelled", "tls", "network", "json", "api_code", "http", "redirect", "request", "circuit_open", "manual_probe_required", "probe_busy", "storage", "other":
	default:
		f.Detail = "other"
	}
	if !f.RetryAt.IsZero() {
		if f.RetryAt.Year() < 2000 || f.RetryAt.Year() > 9999 {
			f.RetryAt = time.Time{}
		} else {
			f.RetryAt = f.RetryAt.UTC()
		}
	}
	return f
}

// CommonsSearchCode reports whether a code of an API error belongs to the text
// search of Commons or names an internal exception, e.g.
// cirrussearch-too-busy-error. Those are too many to list, so the family and
// the shape are checked; the text of the error is never kept.
func CommonsSearchCode(code string) bool { return commonsSearchCode.MatchString(code) }

var commonsSearchCode = regexp.MustCompile(`^(?:cirrussearch-[a-z-]{1,60}|search-[a-z-]{1,60}|internal_api_error_[A-Za-z]{1,60})$`)

// SearchOnly tells that Commons answered, but could not search by text. Reading
// files and searching by coordinates go on working, so it is no reason to
// pause them. An error with a time to wait until is a request to stop.
func (f PhotoFailure) SearchOnly() bool {
	return f.Operation == "named_search" && f.Code == "commons_api_error" && f.RetryAt.IsZero()
}
func (f PhotoFailure) Error() string { return sanitizePhotoFailure(f).Code }
func (f PhotoFailure) Unwrap() error {
	switch f.Code {
	case "photo_timeout":
		return context.DeadlineExceeded
	case "photo_cancelled":
		return context.Canceled
	}
	return nil
}

// PhotoFailureFor classifies typed errors without reading their message.
func PhotoFailureFor(err error) PhotoFailure {
	if err == nil {
		return PhotoFailure{}
	}
	var f PhotoFailure
	if errors.As(err, &f) {
		return sanitizePhotoFailure(f)
	}
	var p *PhotoFailure
	if errors.As(err, &p) && p != nil {
		return sanitizePhotoFailure(*p)
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		code := "photo_network"
		if dns.Timeout() {
			code = "photo_timeout"
		}
		return PhotoFailure{Code: code, Detail: "dns"}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return PhotoFailure{Code: "photo_timeout", Detail: "timeout"}
	}
	if errors.Is(err, context.Canceled) {
		return PhotoFailure{Code: "photo_cancelled", Detail: "cancelled"}
	}
	var tlsHeader tls.RecordHeaderError
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var cert x509.CertificateInvalidError
	if errors.As(err, &tlsHeader) || errors.As(err, &authority) || errors.As(err, &hostname) || errors.As(err, &cert) {
		return PhotoFailure{Code: "photo_network", Detail: "tls"}
	}
	var network net.Error
	if errors.As(err, &network) {
		if network.Timeout() {
			return PhotoFailure{Code: "photo_timeout", Detail: "timeout"}
		}
		return PhotoFailure{Code: "photo_network", Detail: "network"}
	}
	return PhotoFailure{Code: "photo_search_other", Detail: "other"}
}
func safePhotoOrigin(s string) string {
	switch s {
	case "automatic", "manual", "research", "night_research", "paid_discovery", "night_discovery":
		return s
	}
	return ""
}
func photoAttempt(rec *record, origin string) {
	rec.PhotoAttemptOrigin = safePhotoOrigin(origin)
	if rec.PhotoAttemptCount < 1000000 {
		rec.PhotoAttemptCount++
	}
}
func copyPhotoDiagnostics(dst *record, src record) {
	dst.PhotoFailureCode = src.PhotoFailureCode
	dst.PhotoFailureStatus = src.PhotoFailureStatus
	dst.PhotoFailureAt = src.PhotoFailureAt
	dst.PhotoFailureAPICode = src.PhotoFailureAPICode
	dst.PhotoFailureOperation = src.PhotoFailureOperation
	dst.PhotoFailureDetail = src.PhotoFailureDetail
	dst.PhotoFailureRetryAt = src.PhotoFailureRetryAt
	dst.PhotoAttemptOrigin = src.PhotoAttemptOrigin
	dst.PhotoAttemptCount = src.PhotoAttemptCount
}
func setPhotoFailure(rec *record, f PhotoFailure, now time.Time) {
	if f.Code == "" {
		return
	}
	f = sanitizePhotoFailure(f)
	rec.PhotoFailureCode, rec.PhotoFailureStatus, rec.PhotoFailureAt = f.Code, f.Status, now.UTC()
	rec.PhotoFailureAPICode, rec.PhotoFailureOperation, rec.PhotoFailureDetail, rec.PhotoFailureRetryAt = f.APICode, f.Operation, f.Detail, f.RetryAt
}

// Expose the latest sanitized failure. Origin/count are accepted worker jobs,
// not proof a remote request was sent (circuit can block before transport).
func attachPhotoFailure(d *Detail, rec record) {
	if rec.PhotoAttemptCount > 0 {
		d.PhotoAttemptOrigin = safePhotoOrigin(rec.PhotoAttemptOrigin)
		d.PhotoAttemptCount = min(1000000, max(0, rec.PhotoAttemptCount))
	}
	if rec.PhotoFailureCode == "" || rec.PhotoFailureAt.IsZero() || d.PhotoFailureAt != nil && !rec.PhotoFailureAt.After(*d.PhotoFailureAt) {
		return
	}
	f := sanitizePhotoFailure(PhotoFailure{Code: rec.PhotoFailureCode, Status: rec.PhotoFailureStatus, APICode: rec.PhotoFailureAPICode, Operation: rec.PhotoFailureOperation, Detail: rec.PhotoFailureDetail, RetryAt: rec.PhotoFailureRetryAt})
	at := rec.PhotoFailureAt.UTC()
	d.PhotoFailureCode, d.PhotoFailureStatus, d.PhotoFailureAt = f.Code, f.Status, &at
	d.PhotoFailureAPICode, d.PhotoFailureOperation, d.PhotoFailureDetail = f.APICode, f.Operation, f.Detail
	if !f.RetryAt.IsZero() {
		d.PhotoFailureRetryAt = &f.RetryAt
	}
}

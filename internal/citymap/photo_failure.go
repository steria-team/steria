package citymap

import (
	"context"
	"errors"
	"net"
	"time"
)

// PhotoFailure carries only a reviewed diagnostic code and observed HTTP status.
// No remote response, URL, request, token, or user content is retained.
type PhotoFailure struct {
	Code   string `json:"photo_failure_code,omitempty"`
	Status int    `json:"photo_failure_status,omitempty"`
}

func NewPhotoFailure(code string, status int) PhotoFailure {
	switch code {
	case "commons_maxlag", "commons_rate_limited", "commons_unavailable", "commons_auth", "commons_api_error", "commons_http_error", "commons_invalid_response", "commons_redirect_denied", "photo_timeout", "photo_cancelled", "photo_network", "photo_search_other":
	default:
		code = "photo_search_other"
	}
	if status < 100 || status > 599 {
		status = 0
	}
	return PhotoFailure{Code: code, Status: status}
}

func (f PhotoFailure) Error() string { return NewPhotoFailure(f.Code, f.Status).Code }
func (f PhotoFailure) Unwrap() error {
	switch f.Code {
	case "photo_timeout":
		return context.DeadlineExceeded
	case "photo_cancelled":
		return context.Canceled
	default:
		return nil
	}
}

// PhotoFailureFor maps arbitrary internal errors without reading their text.
func PhotoFailureFor(err error) PhotoFailure {
	if err == nil {
		return PhotoFailure{}
	}
	var f PhotoFailure
	if errors.As(err, &f) {
		return NewPhotoFailure(f.Code, f.Status)
	}
	var ptr *PhotoFailure
	if errors.As(err, &ptr) && ptr != nil {
		return NewPhotoFailure(ptr.Code, ptr.Status)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return NewPhotoFailure("photo_timeout", 0)
	}
	if errors.Is(err, context.Canceled) {
		return NewPhotoFailure("photo_cancelled", 0)
	}
	var network net.Error
	if errors.As(err, &network) {
		if network.Timeout() {
			return NewPhotoFailure("photo_timeout", 0)
		}
		return NewPhotoFailure("photo_network", 0)
	}
	return NewPhotoFailure("photo_search_other", 0)
}

func setPhotoFailure(rec *record, failure PhotoFailure, now time.Time) {
	if failure.Code == "" {
		return
	}
	failure = NewPhotoFailure(failure.Code, failure.Status)
	rec.PhotoFailureCode, rec.PhotoFailureStatus, rec.PhotoFailureAt = failure.Code, failure.Status, now.UTC()
}

// The photo diagnostics may come from the dedicated photo record or earlier
// text+photo research. Expose only the newest safe failure for this building.
func attachPhotoFailure(d *Detail, rec record) {
	if rec.PhotoFailureCode == "" || rec.PhotoFailureAt.IsZero() || d.PhotoFailureAt != nil && !rec.PhotoFailureAt.After(*d.PhotoFailureAt) {
		return
	}
	f := NewPhotoFailure(rec.PhotoFailureCode, rec.PhotoFailureStatus)
	at := rec.PhotoFailureAt.UTC()
	d.PhotoFailureCode, d.PhotoFailureStatus, d.PhotoFailureAt = f.Code, f.Status, &at
}

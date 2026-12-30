package pictures

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

type commonsScopeKey struct{}
type commonsScope struct {
	gate   *citymap.CommonsCircuit
	manual bool
	last   citymap.PhotoFailure
}

func withCommonsGate(ctx context.Context, req citymap.ResearchRequest) (context.Context, *commonsScope) {
	scope := &commonsScope{gate: req.CommonsGate, manual: req.PhotoOrigin == "manual" && !req.AllowYandexPhotoDiscovery}
	return context.WithValue(ctx, commonsScopeKey{}, scope), scope
}
func scopeFor(ctx context.Context) *commonsScope {
	scope, _ := ctx.Value(commonsScopeKey{}).(*commonsScope)
	return scope
}
func commonsOperation(params url.Values) string {
	if params.Get("action") == "wbgetentities" {
		return "depicts"
	}
	if params.Get("titles") != "" {
		return "exact_title"
	}
	switch params.Get("generator") {
	case "geosearch":
		return "geosearch"
	case "search":
		return "named_search"
	}
	return ""
}

func beginCommons(ctx context.Context, operation string, paidDiscovery bool) (func(citymap.PhotoFailure, bool) citymap.PhotoFailure, citymap.PhotoFailure) {
	scope := scopeFor(ctx)
	var gate *citymap.CommonsCircuit
	manual := false
	if scope != nil {
		gate = scope.gate
		manual = scope.manual && !paidDiscovery
	}
	finish, blocked := gate.Acquire(ctx, manual)
	if blocked.Code != "" {
		blocked.Operation = operation
		if scope != nil {
			scope.last = blocked
		}
		return nil, blocked
	}
	return func(f citymap.PhotoFailure, confirmed bool) citymap.PhotoFailure {
		if f.Code != "" && f.Operation == "" {
			f.Operation = operation
		}
		f = finish(f, confirmed)
		if f.Code != "" && scope != nil {
			scope.last = f
		}
		return f
	}, citymap.PhotoFailure{}
}

// Retry-After can be delta seconds or HTTP-date. Own exponential pauses are
// bounded, but a longer valid provider delay is never shortened.
func commonsRetryAt(raw string, now time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	if seconds, e := strconv.ParseUint(raw, 10, 64); e == nil {
		if seconds == 0 {
			return time.Time{}
		}
		if seconds > uint64((1<<63-1)/int64(time.Second)) {
			return time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
		}
		at := now.Add(time.Duration(seconds) * time.Second).UTC()
		if at.Year() > 9999 {
			return time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
		}
		return at
	}
	if strings.Trim(raw, "0123456789") == "" {
		return time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	}
	if at, e := http.ParseTime(raw); e == nil && at.After(now) && at.Year() <= 9999 {
		return at.UTC()
	}
	return time.Time{}
}

func commonsObservedFailure(f citymap.PhotoFailure, response *http.Response, operation string) citymap.PhotoFailure {
	if response != nil {
		f.Status = response.StatusCode
		f.RetryAt = commonsRetryAt(response.Header.Get("Retry-After"), time.Now())
	}
	f.Operation = operation
	return f
}

func commonsTransportFailure(err error, operation string) citymap.PhotoFailure {
	f := citymap.PhotoFailureFor(err)
	f.Operation = operation
	return f
}

func commonsResponseError(response *http.Response, operation string) citymap.PhotoFailure {
	f := commonsHTTPFailure(response.StatusCode)
	// A 503 can carry actual MediaWiki maxlag. Only interpret a bounded JSON
	// error object; otherwise retain the observed HTTP category, never guess.
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if contentType == "application/json" || strings.HasSuffix(contentType, "+json") {
		if raw, e := io.ReadAll(io.LimitReader(response.Body, 8193)); e == nil && len(raw) <= 8192 {
			var envelope struct{ Error json.RawMessage }
			if json.Unmarshal(raw, &envelope) == nil && len(envelope.Error) > 0 && string(envelope.Error) != "null" {
				api := commonsAPIFailure(envelope.Error, response.StatusCode)
				f.APICode = api.APICode
				if api.Code == "commons_maxlag" {
					f.Code = api.Code
					f.Detail = "api_code"
				}
			}
		}
	}
	return commonsObservedFailure(f, response, operation)
}

func decodeCommonsMetadata(ctx context.Context, response *http.Response, operation string, dst any) citymap.PhotoFailure {
	raw, e := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	if e != nil {
		if ctx.Err() != nil {
			e = ctx.Err()
		}
		f := commonsTransportFailure(e, operation)
		if f.Code == "photo_search_other" {
			f.Code = "photo_network"
			f.Detail = "network"
		}
		return commonsObservedFailure(f, response, operation)
	}
	if len(raw) > 2<<20 || json.Unmarshal(raw, dst) != nil {
		f := citymap.NewPhotoFailure("commons_invalid_response", response.StatusCode)
		f.Detail = "json"
		return commonsObservedFailure(f, response, operation)
	}
	return citymap.PhotoFailure{}
}

func invalidCommonsResponse(response *http.Response, operation string) citymap.PhotoFailure {
	f := citymap.NewPhotoFailure("commons_invalid_response", response.StatusCode)
	f.Detail = "json"
	return commonsObservedFailure(f, response, operation)
}

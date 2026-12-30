package pictures

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"
)

// The public Cloud quota table currently documents 1 synchronous web request
// per second. Leave headroom after the previous response, not just between
// local starts: network jitter and overlapping work otherwise hit a rolling
// provider window. The Responses web_search tool also uses this quota.
// This gate coordinates one Yandex instance only, not other processes/cloud
// clients or the internal calls made by a model tool.
const webSearchSpacing = 1200 * time.Millisecond
const webSearchCooldown = time.Minute

var errWebSearchCooldown = errors.New("web search locally paused after provider quota rejection")

func webRetryAfter(raw string, now time.Time) time.Duration {
	if n, err := strconv.ParseUint(raw, 10, 64); err == nil {
		const maxDuration = time.Duration(1<<63 - 1)
		if n > uint64(maxDuration/time.Second) {
			return maxDuration
		}
		return time.Duration(n) * time.Second
	}
	if at, err := http.ParseTime(raw); err == nil {
		return max(0, at.Sub(now))
	}
	return 0
}

func (yandex *Yandex) acquireWebSearch(ctx context.Context) (func(error), error) {
	select {
	case yandex.webGate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	release := func() { <-yandex.webGate }
	if e := ctx.Err(); e != nil {
		release()
		return nil, e
	}
	if time.Now().Before(yandex.webBlockedUntil) {
		// This is a local rejection, not a fabricated HTTP 429. No provider
		// request and no retry. The caller retains its durable reservation.
		release()
		return nil, errWebSearchCooldown
	}
	if delay := time.Until(yandex.webNext); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			release()
			return nil, ctx.Err()
		}
	}
	if e := ctx.Err(); e != nil {
		release()
		return nil, e
	}
	return func(err error) {
		defer release()
		now := time.Now()
		yandex.webNext = now.Add(webSearchSpacing)
		var status *statusError
		var xmlErr *searchXMLFailure
		if errors.As(err, &status) && (status.code == http.StatusTooManyRequests || status.providerCode == "resource_exhausted" || status.providerCode == "rate_limit_exceeded" || status.providerCode == "insufficient_quota") {
			yandex.webBlockedUntil = now.Add(max(webSearchCooldown, status.retryAfter))
		} else if errors.As(err, &xmlErr) && xmlErr.category() == "rate_limited" {
			yandex.webBlockedUntil = now.Add(webSearchCooldown)
		}
	}, nil
}

package api

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

const (
	maxAttempts  = 3
	maxRetryWait = 30 * time.Second
)

// retryTransport replays rate-limited (429) requests: the server rejected them
// unprocessed, so replaying is safe for any method. 5xx and network errors are
// never retried because a write may already have landed.
type retryTransport struct {
	base    http.RoundTripper // nil means http.DefaultTransport
	sleep   func(ctx context.Context, d time.Duration) error
	onRetry func(wait time.Duration)
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	var waited time.Duration
	for attempt := 1; ; attempt++ {
		resp, err := base.RoundTrip(req)
		if err != nil || resp.StatusCode != http.StatusTooManyRequests || attempt >= maxAttempts {
			return resp, err
		}
		wait := time.Second << (attempt - 1)
		if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
			wait = time.Duration(n) * time.Second
		}
		if waited+wait > maxRetryWait {
			return resp, nil
		}
		// A deadline that expires mid-sleep would turn the 429 into a deadline error.
		if dl, ok := req.Context().Deadline(); ok && time.Until(dl) <= wait {
			return resp, nil
		}
		replay := req
		if req.Body != nil && req.Body != http.NoBody {
			if req.GetBody == nil {
				return resp, nil
			}
			body, err := req.GetBody()
			if err != nil {
				return resp, nil
			}
			replay = req.Clone(req.Context())
			replay.Body = body
		}
		resp.Body.Close()
		if t.onRetry != nil {
			t.onRetry(wait)
		}
		if err := t.sleep(req.Context(), wait); err != nil {
			return nil, err
		}
		waited += wait
		req = replay
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

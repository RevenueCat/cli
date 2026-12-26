package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// retryServer answers each request with the next status in statuses (the last repeats),
// setting Retry-After when retryAfter is non-empty, and records every request body.
func retryServer(t *testing.T, retryAfter string, statuses ...int) (*Client, *[]string, *[]time.Duration) {
	t.Helper()
	var n atomic.Int32
	bodies := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*bodies = append(*bodies, string(b))
		i := int(n.Add(1)) - 1
		if i >= len(statuses) {
			i = len(statuses) - 1
		}
		if statuses[i] == http.StatusTooManyRequests && retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.WriteHeader(statuses[i])
		if statuses[i] >= 400 {
			w.Write([]byte(`{"type":"err","message":"nope"}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(Options{APIKey: "sk_test", BaseURL: srv.URL})
	slept := &[]time.Duration{}
	c.http.Transport.(*retryTransport).sleep = func(_ context.Context, d time.Duration) error {
		*slept = append(*slept, d)
		return nil
	}
	return c, bodies, slept
}

func TestDo_Retries429ThenSucceeds(t *testing.T) {
	c, bodies, slept := retryServer(t, "3", 429, 200)
	var onRetry []time.Duration
	c.http.Transport.(*retryTransport).onRetry = func(wait time.Duration) { onRetry = append(onRetry, wait) }

	var out map[string]bool
	if err := c.do(context.Background(), http.MethodGet, "/x", nil, &out); err != nil {
		t.Fatal(err)
	}
	if !out["ok"] || len(*bodies) != 2 {
		t.Fatalf("out=%v requests=%d, want ok after 2 requests", out, len(*bodies))
	}
	want := []time.Duration{3 * time.Second}
	if !reflect.DeepEqual(*slept, want) || !reflect.DeepEqual(onRetry, want) {
		t.Errorf("slept=%v onRetry=%v, want %v", *slept, onRetry, want)
	}
}

func TestDo_Gives429AfterThreeAttemptsWithBackoff(t *testing.T) {
	c, bodies, slept := retryServer(t, "", 429)

	err := c.do(context.Background(), http.MethodGet, "/x", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 429 {
		t.Fatalf("want 429 *APIError, got %v", err)
	}
	if len(*bodies) != 3 {
		t.Errorf("requests = %d, want 3", len(*bodies))
	}
	if want := []time.Duration{time.Second, 2 * time.Second}; !reflect.DeepEqual(*slept, want) {
		t.Errorf("slept = %v, want %v", *slept, want)
	}
}

func TestDo_RetryResendsIdenticalBody(t *testing.T) {
	c, bodies, _ := retryServer(t, "1", 429, 429, 200)

	if err := c.do(context.Background(), http.MethodPost, "/x", map[string]string{"a": "b"}, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{`{"a":"b"}`, `{"a":"b"}`, `{"a":"b"}`}
	if !reflect.DeepEqual(*bodies, want) {
		t.Errorf("bodies = %v, want %v", *bodies, want)
	}
}

func TestDo_WaitOverCapReturnsImmediately(t *testing.T) {
	c, bodies, slept := retryServer(t, "120", 429, 200)

	err := c.do(context.Background(), http.MethodGet, "/x", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.RetryAfterSeconds != 120 {
		t.Fatalf("want 429 *APIError with RetryAfterSeconds=120, got %v", err)
	}
	if len(*bodies) != 1 || len(*slept) != 0 {
		t.Errorf("requests=%d sleeps=%v, want 1 request and no sleep", len(*bodies), *slept)
	}
}

func TestDo_WaitPastContextDeadlineReturns429(t *testing.T) {
	c, bodies, slept := retryServer(t, "30", 429, 200)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	err := c.do(ctx, http.MethodGet, "/x", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 429 || apiErr.RetryAfterSeconds != 30 {
		t.Fatalf("want 429 *APIError with RetryAfterSeconds=30, got %v", err)
	}
	if len(*bodies) != 1 || len(*slept) != 0 {
		t.Errorf("requests=%d sleeps=%v, want 1 request and no sleep", len(*bodies), *slept)
	}
}

func TestDo_CumulativeWaitIsCapped(t *testing.T) {
	c, bodies, slept := retryServer(t, "20", 429)

	if err := c.do(context.Background(), http.MethodGet, "/x", nil, nil); err == nil {
		t.Fatal("want error")
	}
	if len(*bodies) != 2 || len(*slept) != 1 {
		t.Errorf("requests=%d sleeps=%v, want 2 requests and one 20s sleep", len(*bodies), *slept)
	}
}

func TestDo_ContextCancelledDuringWait(t *testing.T) {
	c, bodies, _ := retryServer(t, "5", 429, 200)
	ctx, cancel := context.WithCancel(context.Background())
	c.http.Transport.(*retryTransport).sleep = func(ctx context.Context, _ time.Duration) error {
		cancel()
		return sleepCtx(ctx, time.Minute)
	}

	err := c.do(ctx, http.MethodGet, "/x", nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if len(*bodies) != 1 {
		t.Errorf("requests = %d, want 1", len(*bodies))
	}
}

func TestDo_DoesNotRetry5xx(t *testing.T) {
	c, bodies, slept := retryServer(t, "", 500, 200)

	err := c.do(context.Background(), http.MethodPost, "/x", map[string]string{}, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 500 {
		t.Fatalf("want 500 *APIError, got %v", err)
	}
	if len(*bodies) != 1 || len(*slept) != 0 {
		t.Errorf("requests=%d sleeps=%v, want no retry", len(*bodies), *slept)
	}
}

func TestRaw_Retries429(t *testing.T) {
	c, bodies, slept := retryServer(t, "2", 429, 200)

	data, status, err := c.Raw(context.Background(), http.MethodPost, "/x", []byte(`{"a":"b"}`))
	if err != nil || status != 200 || string(data) != `{"ok":true}` {
		t.Fatalf("data=%s status=%d err=%v, want 200 after retry", data, status, err)
	}
	if want := []string{`{"a":"b"}`, `{"a":"b"}`}; !reflect.DeepEqual(*bodies, want) {
		t.Errorf("bodies = %v, want %v", *bodies, want)
	}
	if want := []time.Duration{2 * time.Second}; !reflect.DeepEqual(*slept, want) {
		t.Errorf("slept = %v, want %v", *slept, want)
	}
}

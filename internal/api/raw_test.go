package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestRawWrapsNonJSONErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("X-Request-Id", "req_123")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte("<html><body>Method Not Allowed</body></html>"))
	}))
	t.Cleanup(srv.Close)

	client := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	_, status, err := client.Raw(context.Background(), http.MethodPost, "/wrong", nil)
	if status != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", status)
	}
	var apiErr *api.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %T %v", err, err)
	}
	if got, want := apiErr.Error(), "http_error (HTTP 405): upstream returned a non-JSON response (Method Not Allowed)"; got != want {
		t.Fatalf("error = %q, want %q", got, want)
	}
	if apiErr.RequestID != "req_123" {
		t.Fatalf("request ID = %q", apiErr.RequestID)
	}
}

func TestRawEscapesPlainTextPaths(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
	}))
	t.Cleanup(srv.Close)

	client := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	if _, _, err := client.Raw(context.Background(), http.MethodGet, "/customers/50% off", nil); err != nil {
		t.Fatal(err)
	}
	if want := "/customers/50%25%20off"; gotPath != want {
		t.Errorf("path = %s, want %s", gotPath, want)
	}
}

package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCustomersBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/projects/proj/customers/blocked_customers" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"blocked_customer","zulu":{"updated_at_ms":1710000000000},"alpha":{"updated_at_ms":1710000000001}}`)
	}))
	defer srv.Close()
	out, _, err := runProjectSetupCommand(t, srv.URL, "customers", "blocked", "--no-input")
	if err != nil || !strings.Contains(out, "alpha") || strings.Index(out, "alpha") >= strings.Index(out, "zulu") {
		t.Fatalf("expected sorted blocked IDs, got %q, %v", out, err)
	}
	out, _, err = runProjectSetupCommand(t, srv.URL, "customers", "blocked", "--json", "--format", ".data.alpha.updated_at_ms")
	if err != nil || strings.TrimSpace(out) != "1710000000001" {
		t.Fatalf("unexpected JSON %s, %v", out, err)
	}
}

func TestCustomerBlockActions(t *testing.T) {
	for verb, method := range map[string]string{"block": http.MethodPost, "unblock": http.MethodDelete} {
		t.Run(verb, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != method || r.URL.EscapedPath() != "/projects/proj/customers/blocked_customers/test%20id" {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
				}
				if method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
				}
			}))
			defer srv.Close()
			out, _, err := runProjectSetupCommand(t, srv.URL, "customers", verb, "test id", "--yes", "--json", "--format", ".data.ok")
			if err != nil || calls != 1 || strings.TrimSpace(out) != "true" {
				t.Fatalf("%d calls, got %q, %v", calls, out, err)
			}
			_, stderr, err := runProjectSetupCommand(t, srv.URL, "customers", verb, "test id", "--yes")
			if err != nil || !strings.Contains(stderr, map[string]string{"block": "Blocked", "unblock": "Unblocked"}[verb]+" test id") {
				t.Fatalf("confirmation: %q, %v", stderr, err)
			}
		})
	}
}

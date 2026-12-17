package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCustomerEvents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.EscapedPath() != "/projects/proj/customers/auth0%7C123/events" || r.URL.Query().Get("environment") != "production" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"object":"list","items":[
   {"id":"evt_1","type":"RENEWAL","app_id":"app_1","created_at":3000,"occurred_at":2000,"body":{"transaction_id":"txn_1"}},
   {"id":"evt_2","type":"INITIAL_PURCHASE","created_at":1000,"body":{}}
  ]}`)
	}))
	defer srv.Close()
	out, _, err := runProjectSetupCommand(t, srv.URL, "customers", "events", "auth0|123", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"00:00:02", "00:00:01", "RENEWAL", "app_1", "evt_2"} {
		if !strings.Contains(out, value) {
			t.Errorf("missing %q in %q", value, out)
		}
	}
	if strings.Contains(out, "txn_1") {
		t.Error("human output included event body")
	}
	out, _, err = runProjectSetupCommand(t, srv.URL, "customers", "events", "auth0|123", "--json", "--format", ".data.items[0].body.transaction_id")
	if err != nil || strings.TrimSpace(out) != "txn_1" {
		t.Fatalf("event body: %q, %v", out, err)
	}
}

func TestCustomerEventsSandboxCursor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("environment") != "sandbox" || q.Get("starting_after") != "evt_1" || q.Get("limit") != "1" {
			t.Errorf("unexpected query: %s", r.URL)
		}
		io.WriteString(w, `{"object":"list","items":[{"id":"evt_2","type":"RENEWAL","created_at":1000,"body":{}}],"next_page":"/projects/proj/customers/cus_1/events?environment=sandbox&starting_after=evt_2"}`)
	}))
	defer srv.Close()
	out, _, err := runProjectSetupCommand(t, srv.URL, "customers", "events", "cus_1", "--sandbox", "--cursor", "evt_1", "--limit", "1", "--json", "--format", ".pagination.next_cursor")
	if err != nil || strings.TrimSpace(out) != "evt_2" {
		t.Fatalf("next cursor: %q, %v", out, err)
	}
}

package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCustomerCenterShowAndUpdate(t *testing.T) {
	var update map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/proj/customer_center" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query()["locales"]; len(got) != 1 || got[0] != "fr" {
			t.Errorf("%s locales = %v, want [fr]", r.Method, got)
		}
		switch r.Method {
		case http.MethodGet:
			_, _ = io.WriteString(w, `{"object":"customer_center","support":{"email":"shown@example.com"}}`)
		case http.MethodPatch:
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Error(err)
			}
			_, _ = io.WriteString(w, `{"object":"customer_center","support":{"email":"saved@example.com"}}`)
		default:
			t.Errorf("method = %s", r.Method)
		}
	}))
	defer server.Close()

	out, _, err := runProjectSetupCommand(t, server.URL, "customer-center", "show", "--locale", "fr", "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "shown@example.com") {
		t.Fatalf("missing configuration in output: %s", out)
	}

	path := filepath.Join(t.TempDir(), "customer-center.json")
	if err := os.WriteFile(path, []byte(`{"support":{"email":"saved@example.com"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, err = runProjectSetupCommand(t, server.URL, "customer-center", "update", "--config", path, "--locale", "fr", "--json", "--no-input", "--yes")
	if err != nil {
		t.Fatal(err)
	}
	if len(update) != 1 || string(update["support"]) != `{"email":"saved@example.com"}` {
		t.Fatalf("update sent %s, want only support", update)
	}
	if !strings.Contains(out, "saved@example.com") {
		t.Fatalf("missing saved configuration in output: %s", out)
	}
}

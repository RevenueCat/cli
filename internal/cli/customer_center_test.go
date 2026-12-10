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

func TestCustomerCenterUpdateSendsNullDeletes(t *testing.T) {
	var sent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
		_, _ = io.WriteString(w, `{"object":"customer_center"}`)
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "customer-center.json")
	config := `{"localization":{"localized_strings":{"gone":null,"title":{"fr":null}}}}`
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runProjectSetupCommand(t, server.URL, "customer-center", "update", "--config", path, "--no-input", "--yes"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent, `"gone":null`) || !strings.Contains(sent, `"title":{"fr":null}`) {
		t.Fatalf("null deletes not sent: %s", sent)
	}
}

func TestCustomerCenterUpdateRejectsInvalidConfigBeforeSending(t *testing.T) {
	for _, tc := range []struct {
		name, config, want string
	}{
		{"missing required key", `{"support":{"display_purchase_history_link":true}}`, "email"},
		{"read-only locale field", `{"localization":{"default":"en","localized_strings":{}}}`, "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				_, _ = io.WriteString(w, `{"object":"customer_center"}`)
			}))
			defer server.Close()

			path := filepath.Join(t.TempDir(), "customer-center.json")
			if err := os.WriteFile(path, []byte(tc.config), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, err := runProjectSetupCommand(t, server.URL, "customer-center", "update", "--config", path, "--no-input", "--yes")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error naming %q, got %v", tc.want, err)
			}
			if requests != 0 {
				t.Fatalf("sent %d requests for an invalid config", requests)
			}
		})
	}
}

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

func TestUIConfigShowAndUpdate(t *testing.T) {
	const stored = `{"object":"ui_config","fonts":{"body":"Inter"},"colors":{"primary":{"light":{"type":"hex","value":"#FF0000"}}},"presets":{"saved_colors":["#1A2B3C"],"saved_gradients":[]},"custom_variables":{"greeting":{"type":"string","default_value":"Hello"}}}`
	var update map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/proj/ui_config" {
			t.Errorf("path = %s", r.URL.Path)
		}
		switch r.Method {
		case http.MethodGet:
		case http.MethodPost:
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf("method = %s", r.Method)
		}
		_, _ = io.WriteString(w, stored)
	}))
	defer server.Close()

	out, _, err := runProjectSetupCommand(t, server.URL, "ui-config", "show", "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	var shown struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &shown); err != nil {
		t.Fatal(err)
	}
	if _, ok := shown.Data["colors"]; ok {
		t.Fatalf("show printed colors, which update refuses: %s", out)
	}
	if !strings.Contains(string(shown.Data["fonts"]), "Inter") {
		t.Fatalf("plain font name missing from output: %s", out)
	}

	config, err := json.Marshal(map[string]any{"presets": shown.Data["presets"], "custom_variables": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ui-config.json")
	if err := os.WriteFile(path, config, 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, err = runProjectSetupCommand(t, server.URL, "ui-config", "update", "--config", path, "--json", "--no-input", "--yes")
	if err != nil {
		t.Fatal(err)
	}
	if len(update) != 2 || string(update["presets"]) != `{"saved_colors":["#1A2B3C"],"saved_gradients":[]}` || string(update["custom_variables"]) != `{}` {
		t.Fatalf("update sent %s, want presets as shown and an empty custom_variables", update)
	}
	if !strings.Contains(out, "greeting") {
		t.Fatalf("missing saved configuration in output: %s", out)
	}
}

func TestUIConfigUpdateRejectsInvalidConfigBeforeSending(t *testing.T) {
	for _, tc := range []struct {
		name, config, want string
	}{
		{"missing variable default", `{"custom_variables":{"greeting":{"type":"string"}}}`, "/custom_variables/greeting: missing property 'default_value'"},
		{"null variable default", `{"custom_variables":{"greeting":{"type":"string","default_value":null}}}`, "/custom_variables/greeting/default_value: can't be null"},
		{"unknown section", `{"object":"ui_config"}`, "object"},
		{"colors", `{"colors":{},"custom_variables":{}}`, "can't update colors"},
		{"no sections", `{}`, "no sections"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				_, _ = io.WriteString(w, `{"object":"ui_config"}`)
			}))
			defer server.Close()

			path := filepath.Join(t.TempDir(), "ui-config.json")
			if err := os.WriteFile(path, []byte(tc.config), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, err := runProjectSetupCommand(t, server.URL, "ui-config", "update", "--config", path, "--no-input", "--yes")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
			if requests != 0 {
				t.Fatalf("sent %d requests for an invalid config", requests)
			}
		})
	}
}

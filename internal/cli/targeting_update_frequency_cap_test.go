package cli_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTargetingUpdateFrequencyCap(t *testing.T) {
	const replacement = `[{"max":4,"mode":"period","window_seconds":3600}]`
	const conflictMessage = "The Dashboard draft changes how often this rule can show its Flow to a customer. Publish or discard the draft, then try again."
	for _, tc := range []struct {
		name, config, wantCap, wantErr string
		conflict, approve              bool
	}{
		{"omitted", `{"display_name":"Changed"}`, rollingCapJSON, "", false, true},
		{"replace", `{"frequency_cap":` + replacement + `}`, replacement, "", false, true},
		{"clear", `{"frequency_cap":null}`, "null", "", false, true},
		{"conflict", `{"frequency_cap":` + replacement + `}`, rollingCapJSON, conflictMessage, true, true},
		{"confirmation", `{"frequency_cap":null}`, rollingCapJSON, "--yes", false, false},
		{"invalid", `{"frequency_cap":[]}`, rollingCapJSON, "exactly one", false, true},
		{"multiple", `{"frequency_cap":[{"max":3,"mode":"period","window_seconds":60},{"max":1,"mode":"period","window_seconds":60}]}`, rollingCapJSON, "exactly one", false, true},
		{"replace with session", `{"frequency_cap":[{"max":1,"mode":"session"}]}`, `[{"max":1,"mode":"session"}]`, "", false, true},
		{"session with window", `{"frequency_cap":[{"max":3,"mode":"session","window_seconds":60}]}`, rollingCapJSON, "only be set with mode period", false, true},
		{"bad max", `{"frequency_cap":[{"max":0,"mode":"period","window_seconds":60}]}`, rollingCapJSON, "positive integer", false, true},
		{"bad window", `{"frequency_cap":[{"max":3,"mode":"period","window_seconds":61}]}`, rollingCapJSON, "multiple of 60", false, true},
		{"extra key", `{"frequency_cap":[{"max":3,"mode":"period","window_seconds":60,"extra":true}]}`, rollingCapJSON, "unknown frequency_cap field", false, true},
		{"replace confirmation", `{"frequency_cap":` + replacement + `}`, rollingCapJSON, "--yes", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			published, staged := rollingCapJSON, replacement
			posts := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost {
					posts++
					var body map[string]json.RawMessage
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					if tc.conflict {
						w.WriteHeader(http.StatusConflict)
						fmt.Fprintf(w, `{"type":"invalid_request","message":%q,"retryable":false}`, conflictMessage)
						return
					}
					if cap, ok := body["frequency_cap"]; ok {
						published = string(cap)
					}
				}
				fmt.Fprintf(w, `{"id":"rule1","rule_type":"checkpoint","display_name":"Rule","state":"active","audience_id":"aud1","flow_id":"wf1","frequency_cap":%s}`, published)
			}))
			t.Cleanup(server.Close)
			t.Setenv("RC_BASE_URL", server.URL)
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"targeting", "update", "rule1", "--config", path, "--project-id", "proj", "--api-key", "sk_test", "--no-input"}
			if tc.approve {
				args = append(args, "--yes")
			}
			_, preview, err := runAgentCmd(t, args...)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err=%v, want %q", err, tc.wantErr)
			}
			if tc.name == "replace confirmation" && !strings.Contains(preview, "Replace with 4 per rolling 1h") {
				t.Errorf("missing replacement in preview: %s", preview)
			}
			if tc.name == "confirmation" && !strings.Contains(preview, "Clear") {
				t.Errorf("missing clear in preview: %s", preview)
			}
			if tc.wantErr != "" && !tc.conflict && posts != 0 {
				t.Fatalf("unexpected POST for %s", tc.name)
			}
			if tc.conflict && (posts != 1 || staged != replacement) {
				t.Fatalf("conflict posts=%d staged=%s", posts, staged)
			}
			out, _, err := runAgentCmd(t, "targeting", "show", "rule1", "--project-id", "proj", "--api-key", "sk_test", "--no-input", "--json")
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Data struct {
					Cap json.RawMessage `json:"frequency_cap"`
				} `json:"data"`
			}
			if err := json.Unmarshal([]byte(out), &result); err != nil {
				t.Fatal(err)
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, result.Data.Cap); err != nil {
				t.Fatal(err)
			}
			if compact.String() != tc.wantCap {
				t.Fatalf("fresh show cap=%s, want %s", result.Data.Cap, tc.wantCap)
			}
		})
	}
}

func TestTargetingUpdateFrequencyCapRejectsLegacy(t *testing.T) {
	for _, value := range []string{"null", rollingCapJSON} {
		t.Run(value, func(t *testing.T) {
			posts := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					posts++
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"id":"rule1","rule_type":"legacy","display_name":"Rule","state":"inactive"}`)
			}))
			t.Cleanup(server.Close)
			t.Setenv("RC_BASE_URL", server.URL)
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(`{"frequency_cap":`+value+`}`), 0600); err != nil {
				t.Fatal(err)
			}
			_, _, err := runAgentCmd(t, "targeting", "update", "rule1", "--config", path, "--project-id", "proj", "--api-key", "sk_test", "--no-input")
			if err == nil || !strings.Contains(err.Error(), "only be set on checkpoint") || posts != 0 {
				t.Fatalf("err=%v posts=%d", err, posts)
			}
		})
	}
}

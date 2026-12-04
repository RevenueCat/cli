package cli_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTargetingShowPreservesFrequencyCap(t *testing.T) {
	for _, tc := range []struct {
		name, ruleType, capJSON, summary string
	}{
		{"rolling", "checkpoint", `[{"max":3,"mode":"period","window_seconds":86400}]`, "3 per rolling 24h"},
		{"rolling without a window", "checkpoint", `[{"max":3,"mode":"period"}]`, "See --json"},
		{"session", "checkpoint", `[{"max":3,"mode":"session"}]`, "3 per session"},
		{"ever", "checkpoint", `[{"max":3,"mode":"ever"}]`, "3 since install"},
		{"uncapped", "checkpoint", "null", ""},
		{"omitted", "checkpoint", "", ""},
		{"legacy", "legacy", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/projects/proj/targeting_rules/rule1" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				cap := ""
				if tc.capJSON != "" {
					cap = `,"frequency_cap":` + tc.capJSON
				}
				_, _ = fmt.Fprintf(w, `{"id":"rule1","rule_type":%q,"display_name":"Rule"%s}`, tc.ruleType, cap)
			}))
			t.Cleanup(server.Close)
			t.Setenv("RC_BASE_URL", server.URL)
			args := []string{"targeting", "show", "rule1", "--project-id", "proj", "--api-key", "sk_test", "--no-input"}
			out, _, err := runAgentCmd(t, args...)
			wantDelivery := tc.summary != ""
			if err != nil || strings.Contains(out, "Delivery") != wantDelivery ||
				strings.Contains(out, "Frequency cap") != wantDelivery ||
				wantDelivery && !strings.Contains(out, tc.summary) {
				t.Fatalf("unexpected terminal output: err=%v output=%s", err, out)
			}
			out, _, err = runAgentCmd(t, append(args, "--json")...)
			if err != nil {
				t.Fatal(err)
			}
			var envelope struct {
				Data struct {
					FrequencyCap json.RawMessage `json:"frequency_cap"`
				}
			}
			if err := json.Unmarshal([]byte(out), &envelope); err != nil {
				t.Fatal(err)
			}
			var cap bytes.Buffer
			if raw := envelope.Data.FrequencyCap; len(raw) != 0 {
				if err := json.Compact(&cap, raw); err != nil {
					t.Fatal(err)
				}
			}
			if cap.String() != tc.capJSON {
				t.Fatalf("frequency_cap = %s, expected %q", cap.String(), tc.capJSON)
			}
		})
	}
}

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

const rollingCapJSON = `[{"max":3,"mode":"period","window_seconds":86400}]`

func TestTargetingCreateFrequencyCap(t *testing.T) {
	const checkpoint = `"rule_type":"checkpoint","display_name":"Capped","audience_id":"aud1","flow_id":"wf1","checkpoints":[{"checkpoint_id":"chkpt1"}]`
	const capped = checkpoint + `,"frequency_cap":` + rollingCapJSON
	const start = "2030-01-01T10:00:00Z"
	const schedule = `,"schedule":{"start_date":"` + start + `","end_date":"2030-01-02T10:00:00Z"}`
	for _, tc := range []struct {
		name, config, wantError string
		approve                 bool
		status                  int
		stateFlag, wantState    string
	}{
		{"active config requires confirmation", checkpoint + `,"state":"active","frequency_cap":` + rollingCapJSON, "--yes", false, 0, "", ""},
		{"active flag requires confirmation", checkpoint + `,"frequency_cap":` + rollingCapJSON, "--yes", false, 0, "active", ""},
		{"active", checkpoint + `,"state":"active","frequency_cap":` + rollingCapJSON, "", true, http.StatusCreated, "", "active"},
		{"inactive", checkpoint + `,"state":"inactive","frequency_cap":` + rollingCapJSON, "", false, http.StatusCreated, "", "inactive"},
		{"inactive uncapped", checkpoint, "", false, http.StatusCreated, "", "inactive"},
		{"active state flag", checkpoint + `,"frequency_cap":` + rollingCapJSON, "", true, http.StatusCreated, "active", "active"},
		{"inactive state flag", checkpoint + `,"frequency_cap":` + rollingCapJSON, "", false, http.StatusCreated, "inactive", "inactive"},
		{"state flag overrides config", checkpoint + `,"state":"scheduled","frequency_cap":` + rollingCapJSON, "", true, http.StatusCreated, "active", "active"},
		{"scheduled config requires confirmation", capped + `,"state":"scheduled"` + schedule, "--yes", false, 0, "", ""},
		{"scheduled flag requires confirmation", capped + schedule, "--yes", false, 0, "scheduled", ""},
		{"scheduled", capped + `,"state":"scheduled"` + schedule, "", true, http.StatusCreated, "", "scheduled"},
		{"scheduled flag with start only", capped + `,"schedule":{"start_date":"` + start + `"}`, "", true, http.StatusCreated, "scheduled", "scheduled"},
		{"schedule alone leaves state inactive", capped + schedule, "", false, http.StatusCreated, "", "inactive"},
		{"scheduled flag requires schedule", capped + `,"state":"active"`, "requires schedule.start_date", true, 0, "scheduled", ""},
		{"scheduled rejects null schedule", capped + `,"state":"scheduled","schedule":null`, "requires schedule.start_date", true, 0, "", ""},
		{"scheduled rejects missing start", capped + `,"state":"scheduled","schedule":{"end_date":"2030-01-02T10:00:00Z"}`, "requires schedule.start_date", true, 0, "", ""},
		{"omitted state defaults to inactive", checkpoint + `,"frequency_cap":` + rollingCapJSON, "", false, http.StatusCreated, "", "inactive"},
		{"yes alone leaves omitted state inactive", checkpoint + `,"frequency_cap":` + rollingCapJSON, "", true, http.StatusCreated, "", "inactive"},
		{"active accepts null schedule", capped + `,"state":"active","schedule":null`, "", true, http.StatusCreated, "", "active"},
		{"active with null schedule previews immediate activation", capped + `,"state":"active","schedule":null`, "--yes", false, 0, "", ""},
		{"active with empty schedule previews immediate activation", capped + `,"state":"active","schedule":{}`, "--yes", false, 0, "", ""},
		{"multiple", checkpoint + `,"state":"active","frequency_cap":[{"max":3,"mode":"period","window_seconds":86400},{"max":1,"mode":"ever"}]`, "exactly one", true, 0, "", ""},
		{"null", checkpoint + `,"state":"inactive","frequency_cap":null`, "exactly one", true, 0, "", ""},
		{"max zero", checkpoint + `,"state":"inactive","frequency_cap":[{"max":0,"mode":"period","window_seconds":86400}]`, "positive integer", true, 0, "", ""},
		{"window seconds", checkpoint + `,"state":"inactive","frequency_cap":[{"max":3,"mode":"period","window_seconds":61}]`, "multiple of 60", true, 0, "", ""},
		{"session", checkpoint + `,"state":"active","frequency_cap":[{"max":3,"mode":"session"}]`, "", true, http.StatusCreated, "", "active"},
		{"ever", checkpoint + `,"state":"active","frequency_cap":[{"max":1,"mode":"ever"}]`, "", true, http.StatusCreated, "", "active"},
		{"ever with window", checkpoint + `,"state":"active","frequency_cap":[{"max":1,"mode":"ever","window_seconds":60}]`, "only be set with mode period", true, 0, "", ""},
		{"period without window", checkpoint + `,"state":"active","frequency_cap":[{"max":3,"mode":"period"}]`, "multiple of 60", true, 0, "", ""},
		{"unknown mode", checkpoint + `,"state":"active","frequency_cap":[{"max":3,"mode":"daily"}]`, "mode must be period, session, or ever", true, 0, "", ""},
		{"legacy", `"rule_type":"legacy","state":"inactive","display_name":"Legacy","offering_id":"ofrng1","frequency_cap":` + rollingCapJSON, "only be set on checkpoint", true, 0, "", ""},
		{"unsupported key", checkpoint + `,"state":"active","frequency_cap":[{"max":3,"mode":"period","window_seconds":86400,"extra":true}]`, `unknown frequency_cap field "extra"`, true, 0, "", ""},
		{"noncanonical key", checkpoint + `,"state":"active","frequency_cap":[{"Max":3,"mode":"period","window_seconds":86400}]`, `unknown frequency_cap field "Max"`, true, 0, "", ""},
		{"denied", checkpoint + `,"state":"active","frequency_cap":` + rollingCapJSON, "Cap authoring disabled", true, http.StatusForbidden, "", "active"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := []byte("{" + tc.config + "}")
			var configured map[string]json.RawMessage
			if err := json.Unmarshal(config, &configured); err != nil {
				t.Fatal(err)
			}
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.Method != http.MethodPost || r.URL.Path != "/projects/proj/targeting_rules" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				for _, field := range []string{"frequency_cap", "schedule"} {
					if string(body[field]) != string(configured[field]) {
						t.Errorf("%s in POST = %s, expected %s", field, body[field], configured[field])
					}
				}
				if tc.wantState != "" {
					var state string
					if err := json.Unmarshal(body["state"], &state); err != nil || state != tc.wantState {
						t.Errorf("state in POST = %s, expected %q", body["state"], tc.wantState)
					}
				}
				if tc.status == 0 {
					t.Error("invalid or unconfirmed create reached the API")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				if tc.status == http.StatusForbidden {
					_, _ = io.WriteString(w, `{"type":"authorization_error","message":"Cap authoring disabled"}`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"chkptrule1","rule_type":"checkpoint","display_name":"Capped"}`)
			}))
			t.Cleanup(server.Close)
			t.Setenv("RC_BASE_URL", server.URL)
			path := filepath.Join(t.TempDir(), "targeting.json")
			if err := os.WriteFile(path, config, 0o600); err != nil {
				t.Fatal(err)
			}
			args := []string{"targeting", "create", "--config", path, "--project-id", "proj", "--api-key", "sk_test", "--no-input"}
			if tc.approve {
				args = append(args, "--yes")
			}
			if tc.stateFlag != "" {
				args = append(args, "--state", tc.stateFlag)
			}
			_, preview, err := runAgentCmd(t, args...)
			if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("err=%v, expected %q", err, tc.wantError)
			}
			wantRequests := 0
			if tc.status != 0 {
				wantRequests = 1
			}
			if requests != wantRequests {
				t.Fatalf("sent %d requests, expected %d", requests, wantRequests)
			}
			needsConfirmation := tc.wantError == "--yes"
			if tc.status == 0 && !needsConfirmation && strings.Contains(preview, "Frequency cap") {
				t.Fatalf("invalid input reached the activation preview: %s", preview)
			}
			if needsConfirmation && !strings.Contains(preview, "3 per rolling 24h") {
				t.Fatalf("approval preview missing cap: %s", preview)
			}
			if needsConfirmation && strings.HasPrefix(tc.name, "scheduled ") &&
				(!strings.Contains(err.Error(), "Schedule targeting rule now?") || !strings.Contains(preview, start)) {
				t.Fatalf("scheduled approval missing start or confirmation: err=%v preview=%s", err, preview)
			}
			if needsConfirmation && strings.Contains(tc.name, "previews immediate activation") &&
				(!strings.Contains(err.Error(), "Activate targeting rule now?") || strings.Contains(preview, "scheduled window")) {
				t.Fatalf("approval with no schedule bounds should describe immediate activation: err=%v preview=%s", err, preview)
			}
		})
	}
}

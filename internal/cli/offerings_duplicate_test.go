package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestOfferingsDuplicateSendsFlags(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags []string
		want  map[string]any
	}{
		{"with paywall", []string{"--paywall-name", "Copy paywall"},
			map[string]any{"lookup_key": "copy", "display_name": "Copy", "paywall_name": "Copy paywall"}},
		{"packages only", []string{"--no-paywall"},
			map[string]any{"lookup_key": "copy", "display_name": "Copy", "include_paywall": false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posted map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/projects/proj/offerings/ofrng_src/actions/duplicate" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if err := json.NewDecoder(r.Body).Decode(&posted); err != nil {
					t.Error(err)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"object":"offering","id":"ofrng_copy","lookup_key":"copy","display_name":"Copy","is_current":false,"state":"active","created_at":1,"metadata":null}`)
			}))
			t.Cleanup(srv.Close)
			t.Setenv("RC_BASE_URL", srv.URL)
			args := append([]string{"offerings", "duplicate", "ofrng_src", "--lookup-key", "copy", "--display-name", "Copy", "--project-id", "proj", "--api-key", "sk_test", "--json", "--no-input"}, tc.flags...)
			stdout, _, err := runAgentCmd(t, args...)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(posted, tc.want) {
				t.Fatalf("body = %#v, want %#v", posted, tc.want)
			}
			var out struct {
				Data struct {
					ID string `json:"id"`
				} `json:"data"`
			}
			if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.Data.ID != "ofrng_copy" {
				t.Fatalf("stdout = %s (%v)", stdout, err)
			}
		})
	}
}

func TestOfferingsDuplicateShowsWhatToPublish(t *testing.T) {
	for _, tc := range []struct {
		name, fields, want, notWant string
		json                        bool
	}{
		{"default flow", `"paywall_id":"pw_copy","default_flow_id":"wf_copy"`, "rc flows publish wf_copy", "rc paywalls publish", false},
		{"plain paywall", `"paywall_id":"pw_copy","default_flow_id":null`, "rc paywalls publish pw_copy", "rc flows publish", false},
		{"packages only", `"paywall_id":null,"default_flow_id":null`, "", "when ready", false},
		{"json", `"paywall_id":"pw_copy","default_flow_id":"wf_copy"`, "", "when ready", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"object":"offering","id":"ofrng_copy","lookup_key":"copy","display_name":"Copy","is_current":false,"state":"active","created_at":1,"metadata":null,`+tc.fields+`}`)
			}))
			t.Cleanup(srv.Close)
			t.Setenv("RC_BASE_URL", srv.URL)
			args := []string{"offerings", "duplicate", "ofrng_src", "--lookup-key", "copy", "--display-name", "Copy", "--project-id", "proj", "--api-key", "sk_test", "--no-input"}
			if tc.json {
				args = append(args, "--json")
			}
			stdout, stderr, err := runAgentCmd(t, args...)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(stdout, "publish") {
				t.Errorf("stdout has a publish hint:\n%s", stdout)
			}
			if tc.json {
				var out struct {
					Data struct {
						DefaultFlowID string `json:"default_flow_id"`
					} `json:"data"`
				}
				if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.Data.DefaultFlowID != "wf_copy" {
					t.Errorf("stdout = %s (%v)", stdout, err)
				}
			}
			if tc.want != "" && !strings.Contains(stderr, tc.want) {
				t.Errorf("stderr missing %q:\n%s", tc.want, stderr)
			}
			if strings.Contains(stderr, tc.notWant) {
				t.Errorf("stderr has %q:\n%s", tc.notWant, stderr)
			}
		})
	}
}

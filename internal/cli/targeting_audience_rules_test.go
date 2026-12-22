package cli_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const germanyRulesJSON = `{"groups":[{"conditions":[{"field":"country","operator":"is","value":"DE"}]}]}`

// runTargeting runs a targeting command against a server that answers every
// request with rule. It returns the write request body, nil when none was sent.
func runTargeting(t *testing.T, rule, config string, args ...string) (posted map[string]json.RawMessage, stdout, stderr string, err error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if err := json.NewDecoder(r.Body).Decode(&posted); err != nil {
				t.Error(err)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, rule)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RC_BASE_URL", srv.URL)
	args = append([]string{"targeting"}, args...)
	if config != "" {
		path := filepath.Join(t.TempDir(), "rule.json")
		if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--config", path)
	}
	stdout, stderr, err = runAgentCmd(t, append(args, "--project-id", "proj", "--api-key", "sk_test", "--no-input")...)
	return posted, stdout, stderr, err
}

func TestTargetingShowAudienceRules(t *testing.T) {
	for name, tc := range map[string]struct{ rules, want, reject string }{
		"custom rules": {germanyRulesJSON, "country is DE", "All eligible customers"},
		"everyone":     {`{"groups":[]}`, "All eligible customers", "custom rules"},
	} {
		t.Run(name, func(t *testing.T) {
			rule := `{"id":"trle1","rule_type":"legacy","state":"active","display_name":"Rule","offering_id":"ofrng1","audience_id":"aud_hidden","audience_rules":` + tc.rules + `,"conditions":[]}`
			_, card, _, err := runTargeting(t, rule, "", "show", "trle1")
			if err != nil || !strings.Contains(card, tc.want) || strings.Contains(card, tc.reject) || strings.Contains(card, "aud_hidden") {
				t.Fatalf("err=%v card=%s", err, card)
			}
			_, out, _, err := runTargeting(t, rule, "", "show", "trle1", "--json")
			var compact bytes.Buffer
			if err != nil || json.Compact(&compact, []byte(out)) != nil || !strings.Contains(compact.String(), `"audience_rules":`+tc.rules) {
				t.Fatalf("JSON changed audience_rules: err=%v out=%s", err, out)
			}
		})
	}
}

func TestTargetingWritesAudienceRulesAfterTruthfulPlan(t *testing.T) {
	const current = `{"id":"trle1","rule_type":"legacy","state":"active","display_name":"Rule","offering_id":"ofrng1","audience_id":"aud_hidden","audience_rules":{"groups":[{"conditions":[{"field":"country","operator":"is","value":"FR"}]}]},"conditions":[]}`
	for name, tc := range map[string]struct {
		command  []string
		config   string
		rules    string
		everyone bool
	}{
		"create custom":   {[]string{"create"}, `"display_name":"Rule","offering_id":"ofrng1","state":"active",`, germanyRulesJSON, false},
		"create everyone": {[]string{"create"}, `"display_name":"Rule","offering_id":"ofrng1","state":"active",`, `{"groups":[]}`, true},
		"update custom":   {[]string{"update", "trle1"}, "", germanyRulesJSON, false},
		"update everyone": {[]string{"update", "trle1"}, "", `{"groups":[]}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			config := `{` + tc.config + `"audience_rules":` + tc.rules + `}`
			posted, _, plan, err := runTargeting(t, current, config, append(tc.command, "--yes")...)
			if err != nil || string(posted["audience_rules"]) != tc.rules {
				t.Fatalf("err=%v posted=%s", err, posted)
			}
			if strings.Contains(plan, "matches everyone") != tc.everyone || strings.Contains(plan, "custom rules: country is DE") == tc.everyone {
				t.Fatalf("plan misstates the audience: %s", plan)
			}
			if tc.command[0] == "update" && !strings.Contains(plan, "custom rules: country is FR") {
				t.Fatalf("plan misstates the current audience: %s", plan)
			}
		})
	}
}

func TestTargetingRejectsInvalidAudienceRulesBeforeMutation(t *testing.T) {
	const create = `"display_name":"Rule","offering_id":"ofrng1",`
	for name, tc := range map[string]struct{ command, config, want string }{
		"create with audience":         {"create", create + `"audience_id":"aud1","audience_rules":{"groups":[]}`, "audience_id cannot both be set"},
		"create with conditions":       {"create", create + `"conditions":[{"field":"country","operator":"in","value":["US"]}],"audience_rules":{"groups":[]}`, "conditions cannot both be set"},
		"create checkpoint":            {"create", `"rule_type":"checkpoint","display_name":"Rule","audience_rules":{"groups":[]}`, "cannot be set on checkpoint rules"},
		"update with audience":         {"update", `"audience_id":"aud1","audience_rules":{"groups":[]}`, "audience_id cannot both be set"},
		"update with null":             {"update", `"audience_rules":null`, "must have a groups list"},
		"update without a groups list": {"update", `"audience_rules":{"conditions":[]}`, "must have a groups list"},
	} {
		t.Run(name, func(t *testing.T) {
			command := []string{tc.command, "--yes"}
			if tc.command == "update" {
				command = append(command, "trle1")
			}
			posted, _, _, err := runTargeting(t, `{"id":"trle1","rule_type":"legacy","state":"inactive"}`, "{"+tc.config+"}", command...)
			if err == nil || !strings.Contains(err.Error(), tc.want) || posted != nil {
				t.Fatalf("err=%v posted=%s", err, posted)
			}
		})
	}
}

func TestTargetingDuplicateCopiesOfferingRule(t *testing.T) {
	const delivery = `"schedule":{"start_date":"2030-12-01T00:00:00Z","end_date":null},"placements":{"fallback_offering_id":null,"placement_offerings":[{"placement_identifier":"onboarding","offering_id":"ofrng2"}]}`
	const conditions = `"conditions":[{"context":null,"field":"country","operator":"in","value":["US"]}]`
	for name, tc := range map[string]struct {
		source, want string
		flags        []string
		wantName     string
	}{
		"saved audience": {`"audience_id":"aud1","conditions":[],` + delivery, `"audience_id":"aud1",` + delivery, nil, "Copy of Original"},
		"custom rules":   {`"audience_id":"aud_hidden","conditions":[],"schedule":null,"placements":null,"audience_rules":` + germanyRulesJSON, `"audience_rules":` + germanyRulesJSON, nil, "Copy of Original"},
		"conditions":     {`"audience_id":null,` + conditions, conditions, []string{"--name", "New"}, "New"},
	} {
		t.Run(name, func(t *testing.T) {
			source := `{"id":"trle1","rule_type":"legacy","state":"active","display_name":"Original","offering_id":"ofrng1",` + tc.source + `}`
			posted, _, _, err := runTargeting(t, source, "", append([]string{"duplicate", "trle1"}, tc.flags...)...)
			if err != nil {
				t.Fatal(err)
			}
			var want map[string]json.RawMessage
			if err := json.Unmarshal([]byte(`{"rule_type":"legacy","state":"inactive","display_name":"`+tc.wantName+`","offering_id":"ofrng1",`+tc.want+`}`), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(decodeFields(t, posted), decodeFields(t, want)) {
				t.Fatalf("posted=%s want=%s", posted, want)
			}
		})
	}
}

func decodeFields(t *testing.T, fields map[string]json.RawMessage) map[string]any {
	t.Helper()
	out := map[string]any{}
	for key, raw := range fields {
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Fatal(err)
		}
		out[key] = value
	}
	return out
}

func TestTargetingDuplicateRefusesCheckpointRule(t *testing.T) {
	posted, _, _, err := runTargeting(t, `{"id":"chkptrule1","rule_type":"checkpoint","state":"active","display_name":"Rule","flow_id":"wf1","audience_id":"aud1"}`, "", "duplicate", "chkptrule1")
	if err == nil || !strings.Contains(err.Error(), "only Offering rules") || posted != nil {
		t.Fatalf("err=%v posted=%s", err, posted)
	}
}

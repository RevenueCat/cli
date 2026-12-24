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

	"github.com/revenuecat/cli/internal/cli"
)

// consentGuardCases is the inventory of commands that ask before acting: each
// row is proven below to refuse without --yes and mutate nothing. Together with
// consentGatedWithoutGuardCase it is the set that must carry the
// requires_confirmation annotation.
var consentGuardCases = []struct {
	args      []string
	preflight string
	response  string
	config    string
}{
	{args: []string{"discounts", "update", "discnt_x"}, config: `{"customer_facing_name":"Summer"}`},
	{args: []string{"discounts", "codes", "create", "discnt_x", "--code", "SAVE10"}, response: `[{"code":"SAVE10"}]`},
	{args: []string{"discounts", "codes", "delete", "discnt_x", "SAVE10"}},
	{args: []string{"discounts", "enable", "discnt_x"}},
	{args: []string{"discounts", "disable", "discnt_x"}},
	{args: []string{"audiences", "update", "aud_1"}, config: `{"name":"Renamed"}`},
	{args: []string{"apps", "delete", "app_x"}},
	{args: []string{"apps", "server-notifications", "app_x", "--environment", "sandbox", "--overwrite"}},
	{args: []string{"charts", "annotations", "delete", "ann_x"}},
	{args: []string{"collaborators", "invite", "--email", "ana@example.com", "--role", "developer"}, response: `{"id":"collab_x","email":"ana@example.com","role":"developer"}`},
	{args: []string{"collaborators", "update", "collab_x", "--role", "admin"}, response: `{"id":"collab_x","email":"ana@example.com","role":"admin"}`},
	{args: []string{"collaborators", "remove", "collab_x"}},
	{args: []string{"offerings", "delete", "ofrng_x"}},
	{args: []string{"entitlements", "delete", "entl_x"}},
	{args: []string{"virtual-currencies", "update", "GLD"}, config: `{"product_grants":[]}`},
	{args: []string{"virtual-currencies", "archive", "GLD"}},
	{args: []string{"virtual-currencies", "restore", "GLD"}},
	{args: []string{"virtual-currencies", "delete", "GLD"}},
	{args: []string{"products", "delete", "prod_x"}},
	{args: []string{"packages", "delete", "pkg_x"}},
	{args: []string{"products", "push", "prod_x"}},
	{args: []string{"flows", "publish", "wf_x"}},
	{args: []string{"flows", "unpublish", "wf_x"}},
	{args: []string{"flows", "delete", "wf_x"}},
	{args: []string{"flows", "discard-draft", "wf_x"}},
	{args: []string{"flows", "versions", "restore", "wf_x", "wfv_x"}},
	{args: []string{"integrations", "create"}, config: `{"vendor":"adjust","name":"Example","settings":{},"status":"disabled"}`},
	{args: []string{"integrations", "update", "intg_x"}, config: `{"vendor":"adjust","status":"disabled"}`},
	{args: []string{"integrations", "delete", "intg_x"}},
	{args: []string{"webhooks", "delete", "wh_x"}},
	{args: []string{"webhooks", "update", "wh_x", "--status", "disabled"}},
	{args: []string{"webhooks", "update", "wh_x", "--status", "active"}},
	{args: []string{"ads", "rewards", "delete", "adrwent_x"}},
	{args: []string{"ads", "rewards", "update", "adrwvc_x", "--amount", "20"}},
	{args: []string{"purchases", "refund", "txn_x"}},
	{args: []string{"subscriptions", "cancel", "sub_x"}},
	{args: []string{"subscriptions", "refund", "sub_x"}},
	{args: []string{"products", "store", "discard", "3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01"}},
	{args: []string{"customers", "block", "cust_x"}},
	{args: []string{"customers", "unblock", "cust_x"}},
	{args: []string{"customers", "revoke", "cust_x", "entl_x"}},
	{args: []string{"customers", "grant", "cust_x", "entl_x", "--duration", "monthly"}},
	{args: []string{"customers", "transfer", "cust_x", "--to", "cust_y"}},
	{args: []string{"charts", "export", "revenue"}},
	{args: []string{"experiments", "delete", "exp_x"}, preflight: `{"id":"exp_x","status":"draft"}`},
	{args: []string{"experiments", "start", "exp_x"}, preflight: `{"id":"exp_x","status":"draft"}`},
	{args: []string{"experiments", "pause", "exp_x"}, preflight: `{"id":"exp_x","status":"running"}`},
	{args: []string{"experiments", "resume", "exp_x"}, preflight: `{"id":"exp_x","status":"paused"}`},
	{args: []string{"experiments", "stop", "exp_x"}, preflight: `{"id":"exp_x","status":"running"}`},
	{args: []string{"experiments", "update", "exp_x"}, preflight: `{"id":"exp_x","status":"running"}`, config: `{"enrollment_percentage":25}`},
	{args: []string{"targeting", "delete", "trle_x"}, preflight: `{"id":"trle_x","rule_type":"legacy","state":"inactive"}`},
	{args: []string{"targeting", "duplicate", "chkptrule_x"}, preflight: `{"id":"chkptrule_x","rule_type":"checkpoint","state":"scheduled"}`},
	{args: []string{"targeting", "create", "--name", "Test", "--offering", "ofrng_x", "--state", "active"}},
	{args: []string{"targeting", "update", "trle_x"}, preflight: `{"id":"trle_x","rule_type":"legacy","state":"active"}`, config: `{"position":1}`},
	{args: []string{"targeting", "update", "chkptrule_x"}, preflight: `{"id":"chkptrule_x","rule_type":"checkpoint","state":"inactive"}`, config: `{"flow_id":"wf_x","discard_draft":true}`},
	{args: []string{"checkpoints", "reorder", "chkpt_x", "--rule-ids", "rule_b,rule_a"}, preflight: `{"items":[{"id":"rule_a","checkpoints":[{"checkpoint_id":"chkpt_x","position":0}]},{"id":"rule_b","checkpoints":[{"checkpoint_id":"chkpt_x","position":1}]}]}`},
	{args: []string{"customer-center", "update"}, config: `{"support":{"email":"help@example.com"}}`},
	{args: []string{"ui-config", "update"}, config: `{"custom_variables":{}}`},
}

// consentGatedWithoutGuardCase lists commands that reach confirmOrAbort but
// have no consentGuardCases row yet: they need fixtures, a local config dir or
// an update seam rather than the shared fake server. products store sync and
// screenshot make several writes once approved; their own tests cover refusing
// before the first.
var consentGatedWithoutGuardCase = []string{
	"customers simulate-purchase",
	"offerings set-current",
	"products store apply",
	"products store screenshot",
	"products store sync",
	"profiles delete",
	"update",
}

func TestDestructiveCommandsRequireConsentBeforeMutation(t *testing.T) {
	for _, tc := range consentGuardCases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			mutations := 0
			approved := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet {
					if tc.preflight != "" {
						_, _ = io.WriteString(w, tc.preflight)
					} else {
						_, _ = io.WriteString(w, `{}`)
					}
					return
				}
				mutations++
				if !approved {
					t.Errorf("%s %s reached the API before consent", r.Method, r.URL.Path)
				}
				if tc.response != "" {
					_, _ = io.WriteString(w, tc.response)
					return
				}
				_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","status":"running","state":"active"}`)
			}))
			t.Cleanup(server.Close)
			t.Setenv("RC_BASE_URL", server.URL)
			args := append([]string{}, tc.args...)
			if tc.config != "" {
				path := filepath.Join(t.TempDir(), "update.json")
				if err := os.WriteFile(path, []byte(tc.config), 0o600); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--config", path)
			}
			args = append(args, "--project-id", "proj", "--api-key", "sk_test", "--no-input")
			for _, jsonMode := range []bool{false, true} {
				runArgs := append([]string{}, args...)
				if jsonMode {
					runArgs = append(runArgs, "--json")
				}
				_, _, err := runAgentCmd(t, runArgs...)
				if err == nil || !strings.Contains(err.Error(), "pass --yes") || mutations != 0 {
					t.Fatalf("want consent refusal without mutation: json=%v err=%v mutations=%d", jsonMode, err, mutations)
				}
			}
			approved = true
			_, stderr, err := runAgentCmd(t, append(args, "--yes", "--json")...)
			if err != nil || stderr != "" || mutations != 1 {
				t.Fatalf("explicit consent must allow one mutation: err=%v stderr=%s mutations=%d", err, stderr, mutations)
			}
		})
	}
}

func TestConfirmationAnnotationMatchesInventory(t *testing.T) {
	want := map[string]bool{}
	for _, tc := range consentGuardCases {
		cmd, _, err := cli.NewRootCmd("test").Find(tc.args)
		if err != nil {
			t.Fatalf("resolve %v: %v", tc.args, err)
		}
		want[cmd.CommandPath()] = true
	}
	for _, path := range consentGatedWithoutGuardCase {
		want["rc "+path] = true
	}

	out, _, err := runCmd(t, "commands", "--json")
	if err != nil {
		t.Fatalf("commands --json: %v", err)
	}
	type node struct {
		Path                 string `json:"path"`
		RequiresConfirmation bool   `json:"requires_confirmation"`
		Commands             []node `json:"commands"`
	}
	var got struct {
		Data node `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	annotated := map[string]bool{}
	var walk func(n node)
	walk = func(n node) {
		if n.RequiresConfirmation {
			annotated[n.Path] = true
		}
		for _, c := range n.Commands {
			walk(c)
		}
	}
	walk(got.Data)

	for path := range want {
		if !annotated[path] {
			t.Errorf("%s asks for consent but lacks requires_confirmation", path)
		}
	}
	for path := range annotated {
		if !want[path] {
			t.Errorf("%s has requires_confirmation but isn't in the consent inventory", path)
		}
	}
}

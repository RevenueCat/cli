package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
)

func TestPackagesWriteFlags(t *testing.T) {
	const create = "/projects/proj/offerings/ofr/packages"
	const update = "/projects/proj/packages/pkg"
	const attach = update + "/actions/attach_products"
	for _, tt := range []struct {
		name, path string
		args       []string
		body       string
	}{
		{"insert", create, []string{"create", "ofr", "--display-name", "Annual", "--lookup-key", "annual", "--position", "1"}, `{"lookup_key":"annual","display_name":"Annual","position":1}`},
		{"append", create, []string{"create", "ofr", "--display-name", "Annual", "--lookup-key", "annual"}, `{"lookup_key":"annual","display_name":"Annual"}`},
		{"only move", update, []string{"update", "pkg", "--position", "2"}, `{"position":2}`},
		{"only rename", update, []string{"update", "pkg", "--display-name", "Annual"}, `{"display_name":"Annual"}`},
		{"move and rename", update, []string{"update", "pkg", "--display-name", "Annual", "--position", "32767"}, `{"display_name":"Annual","position":32767}`},
		{"default eligibility", attach, []string{"attach", "pkg", "a", "b"}, `{"products":[{"product_id":"a","eligibility_criteria":"all"},{"product_id":"b","eligibility_criteria":"all"}]}`},
		{
			"per product eligibility", attach,
			[]string{"attach", "pkg", "a", "b", "c", "--eligibility", "c=google_sdk_ge_6", "--eligibility", "a=google_sdk_lt_6"},
			`{"products":[
				{"product_id":"a","eligibility_criteria":"google_sdk_lt_6"},
				{"product_id":"b","eligibility_criteria":"all"},
				{"product_id":"c","eligibility_criteria":"google_sdk_ge_6"}
			]}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var want any
			if err := json.Unmarshal([]byte(tt.body), &want); err != nil {
				t.Fatal(err)
			}
			var requests requestLog
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.add(r.URL.Path)
				if r.Method != http.MethodPost || r.URL.Path != tt.path {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				var got any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("got %#v, want %s", got, tt.body)
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"id":"pkg","object":"package","position":1}`)
			}))
			defer srv.Close()
			args := append([]string{"packages", "--json", "--no-input"}, tt.args...)
			out, _, err := runProjectSetupCommand(t, srv.URL, args...)
			if err != nil {
				t.Fatal(err)
			}
			if n := requests.count(tt.path); n != 1 {
				t.Fatalf("got %d requests to %s, want 1", n, tt.path)
			}
			if !json.Valid([]byte(out)) {
				t.Fatalf("invalid JSON output %q", out)
			}
		})
	}
}

func TestPackageFlagValidationBeforeRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"create", "ofr", "--position", "0"}, "--position 1 for the first package"},
		{[]string{"update", "pkg", "--position", "-1"}, "--position"},
		{[]string{"update", "pkg", "--position", "32768"}, "--position"},
		{[]string{"attach", "pkg", "a", "--eligibility", "a"}, "product-id=criterion"},
		{[]string{"attach", "pkg", "a", "--eligibility", "a=invalid"}, "--eligibility"},
		{[]string{"attach", "pkg", "a", "--eligibility", "b=all"}, "missing"},
		{[]string{"attach", "pkg", "a", "--eligibility", "a=all", "--eligibility", "a=google_sdk_ge_6"}, "duplicate --eligibility"},
		{[]string{"attach", "pkg", "a", "a"}, "duplicate product ID"},
	} {
		_, _, err := runProjectSetupCommand(t, srv.URL, append([]string{"packages", "--no-input"}, tt.args...)...)
		if cli.ExitCodeFor(err) != 2 || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("packages %v got %v (exit %d), want usage error containing %q", tt.args, err, cli.ExitCodeFor(err), tt.want)
		}
	}
}

func TestPackagePositionSchema(t *testing.T) {
	for _, action := range []string{"create", "update"} {
		out, _, err := runAgentCmd(t, "schema", "packages", action, "--json", "--format", `.data.flags[] | select(.name == "position") | [.type, .default]`)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		if json.Unmarshal([]byte(out), &got) != nil || !reflect.DeepEqual(got, []string{"int", ""}) {
			t.Errorf("%s position type and default = %q", action, out)
		}
	}
}

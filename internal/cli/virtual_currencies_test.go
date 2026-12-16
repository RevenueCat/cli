package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
)

func TestVirtualCurrencyCommands(t *testing.T) {
	const base = "/projects/proj/virtual_currencies"
	const grants = `[{"product_ids":["prod_a","prod_b"],"amount":25,"trial_amount":0,"expire_at_cycle_end":false}]`
	for _, tc := range []struct {
		args, method, path, config string
	}{
		{"show GLD", "GET", "/GLD", ""},
		{"create", "POST", "", `{"name":"Gold","code":"GLD","product_grants":` + grants + `}`},
		{"update GLD", "POST", "/GLD", `{"name":"Coins"}`},
		{"update GLD", "POST", "/GLD", `{"description":"Reward points"}`},
		{"update GLD", "POST", "/GLD", `{"product_grants":` + grants + `}`},
		{"update GLD", "POST", "/GLD", `{"product_grants":[]}`},
		{"update GLD", "POST", "/GLD", `{"product_grants":null}`},
		{"archive GLD", "POST", "/GLD/actions/archive", ""},
		{"restore GLD", "POST", "/GLD/actions/unarchive", ""},
		{"delete GLD", "DELETE", "/GLD", ""},
	} {
		t.Run(tc.args, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != base+tc.path {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				if tc.config != "" {
					var want, got map[string]any
					if err := json.Unmarshal([]byte(tc.config), &want); err != nil {
						t.Error(err)
					}
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Error(err)
					}
					if !reflect.DeepEqual(got, want) {
						t.Errorf("body got %v want %v", got, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.method == "DELETE" {
					_, _ = io.WriteString(w, `{"id":"GLD","object":"virtual_currency","deleted_at":1234}`)
					return
				}
				_, _ = io.WriteString(w, `{"code":"GLD","name":"Gold","state":"active","product_grants":`+grants+`}`)
			}))
			defer srv.Close()
			args := append([]string{"virtual-currencies", "--no-input", "--yes"}, strings.Fields(tc.args)...)
			if tc.config != "" {
				path := filepath.Join(t.TempDir(), "currency.json")
				if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--config", path)
			}
			out, stderr, err := runProjectSetupCommand(t, srv.URL, append(args, "--json")...)
			if err != nil || stderr != "" || !json.Valid([]byte(out)) || !strings.Contains(out, "GLD") {
				t.Fatalf("out=%s stderr=%s err=%v", out, stderr, err)
			}
			if tc.method != "DELETE" {
				if !strings.Contains(out, `"product_grants"`) {
					t.Fatalf("missing grants: %s", out)
				}
				human, _, err := runProjectSetupCommand(t, srv.URL, args...)
				if err != nil || !strings.Contains(human, "prod_a") || !strings.Contains(human, "prod_b") || !strings.Contains(human, "25") || !strings.Contains(human, "false") {
					t.Fatalf("grant details: %s, %v", human, err)
				}
			}
		})
	}
}

func TestVirtualCurrencyInvalidConfig(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Errorf("unexpected request %s %s", r.Method, r.URL) }))
	defer srv.Close()
	for _, tc := range []struct{ args, config, want string }{
		{"create", `{"name":"Gold"}`, "code"},
		{"create", `{"code":"GLD","name":"Gold","product_grants":[{"product_ids":["prod_a"]}]}`, "amount"},
		{"update GLD", `{}`, "provide"},
		{"update GLD", `{"name":"  ","product_grants":[]}`, "name cannot be blank"},
		{"update GLD", `{"description":"\t","name":"New"}`, "description cannot be blank"},
		{"update GLD", `{"name":null,"product_grants":[]}`, "name cannot be null"},
		{"update GLD", `{"description":null}`, "cannot clear"},
		{"update GLD", `{"description":null,"name":"New"}`, "cannot clear"},
		{"update GLD", `{"code":"SIL"}`, "unknown field"},
		{"update GLD", `{"product_grants":[{"product_ids":["prod_a"]}]}`, "amount"},
	} {
		path := filepath.Join(t.TempDir(), "currency.json")
		if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
			t.Fatal(err)
		}
		args := append([]string{"virtual-currencies", "--no-input", "--yes"}, strings.Fields(tc.args)...)
		_, _, err := runProjectSetupCommand(t, srv.URL, append(args, "--config", path)...)
		if cli.ExitCodeFor(err) != 2 || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s %s: expected usage error containing %q, got %v", tc.args, tc.config, tc.want, err)
		}
	}
}

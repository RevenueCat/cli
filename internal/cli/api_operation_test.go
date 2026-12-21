package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestCommandRequestsAndResponses(t *testing.T) {
	const project = "/projects/proj"
	for _, tc := range []struct {
		command, method, path, body, response, want string
	}{
		{"entitlements create --lookup-key pro --display-name Pro", "POST", project + "/entitlements", `{"display_name":"Pro","lookup_key":"pro"}`, `{"id":"ent_new"}`, "ent_new"},
		{"entitlements show ent_1", "GET", project + "/entitlements/ent_1", "", `{"id":"ent_1"}`, "ent_1"},
		{"entitlements update ent_1 --display-name Premium", "POST", project + "/entitlements/ent_1", `{"display_name":"Premium"}`, `{"display_name":"Premium"}`, "Premium"},
		{"offerings delete ofr_1 --yes", "DELETE", project + "/offerings/ofr_1", "", `{"deleted":true}`, "ofr_1"},
		{"products delete prod_1 --yes", "DELETE", project + "/products/prod_1", "", `{"deleted":true}`, "prod_1"},
		{"webhooks delete wh_1 --yes", "DELETE", project + "/integrations/webhooks/wh_1", "", `{"deleted":true}`, "wh_1"},
		{"packages delete pkg_1 --yes", "DELETE", project + "/packages/pkg_1", "", `{"deleted":true}`, "pkg_1"},
		{"packages show pkg_1", "GET", project + "/packages/pkg_1?expand=product", "", `{"id":"pkg_1"}`, "pkg_1"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			wantURL, err := url.Parse(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != wantURL.EscapedPath() || !reflect.DeepEqual(r.URL.Query(), wantURL.Query()) {
					t.Errorf("got %s %s, want %s %s", r.Method, r.URL, tc.method, tc.path)
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || strings.TrimSpace(string(body)) != tc.body {
					t.Errorf("body %q, expected %q (%v)", body, tc.body, err)
				}
				_, _ = io.WriteString(w, tc.response)
			}))
			defer srv.Close()
			for _, jsonMode := range []bool{false, true} {
				args := append(strings.Fields(tc.command), "--no-input")
				if jsonMode {
					args = append(args, "--json")
				}
				out, stderr, err := runProjectSetupCommand(t, srv.URL, args...)
				if err != nil || !strings.Contains(out, tc.want) {
					t.Fatalf("%v: %s %s", err, out, stderr)
				}
				if jsonMode {
					var env struct {
						Data    json.RawMessage
						Version int `json:"schema_version"`
					}
					if err := json.Unmarshal([]byte(out), &env); err != nil || env.Version != 1 || env.Data == nil {
						t.Fatalf("bad envelope: %s", out)
					}
					if tc.method == "DELETE" {
						var result struct {
							ID string
							OK bool
						}
						if json.Unmarshal(env.Data, &result) != nil || result.ID != tc.want || !result.OK {
							t.Fatalf("bad deletion response %s", out)
						}
					}
				}
			}
		})
	}
}

func TestCommandInvalidInput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Errorf("unexpected request %s", r.URL) }))
	defer srv.Close()
	for line, want := range map[string]string{
		"charts annotations create --start-date 2026-01-01 --description=":                                 "--start-date and --description are required",
		"charts annotations create --start-date 2026-02-30 --description Demo":                             "--start-date must be YYYY-MM-DD",
		"charts annotations update ann_1 --start-date 2026-02-01 --end-date 2026-01-01 --description Demo": "--end-date must be on or after --start-date",
		"entitlements create --lookup-key pro":                                                             "display name",
		"entitlements update ent_1":                                                                        "--display-name is required",
		"packages show":                                                                                    "package ID is required",
		"offerings delete ofr_1":                                                                           "--yes",
		"charts annotations list --start-date 2026-02-01 --end-date 2026-01-01":                            "--end-date must be on or after --start-date",
	} {
		if _, _, err := runProjectSetupCommand(t, srv.URL, append(strings.Fields(line), "--no-input")...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", line, err, want)
		}
	}
}

package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const audienceJSON = `{
	"id":"aud_1","object":"audience","project_id":"proj","customer_list_id":"cl_1","name":"Pro in Germany",
	"rules":{"groups":[
		{"conditions":[{"field":"country","operator":"is","value":"DE"},{"field":"customAttribute:plan","operator":"is","value":"pro"}]},
		{"conditions":[{"field":"totalSpent","operator":"greaterThan","value":"100","currency":"EUR"}]}
	]},
	"created_at":1767225600000
}`

func audiencesServer(t *testing.T, gotExpand *[]string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/projects/proj/audiences":
			_, _ = io.WriteString(w, `{"object":"list","next_page":null,"url":"/v2/projects/proj/audiences","items":[`+audienceJSON+`]}`)
		case "/projects/proj/audiences/aud_1":
			if gotExpand != nil {
				*gotExpand = r.URL.Query()["expand"]
			}
			body := strings.TrimSuffix(strings.TrimSpace(audienceJSON), "}") +
				`,"used_by":{"object":"audience_used_by","targeting_rules":[{"object":"targeting_rule_reference","id":"rule_1","display_name":"Germany promo","state":"active"}],"experiments":[]}}`
			_, _ = io.WriteString(w, body)
		default:
			http.Error(w, "unexpected request: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestAudiencesList_SummarisesRules(t *testing.T) {
	server := audiencesServer(t, nil)

	out, _, err := runProjectSetupCommand(t, server.URL, "audiences", "list", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	want := "(country is DE and customAttribute:plan is pro) or (totalSpent greaterThan 100 EUR)"
	if !strings.Contains(out, "aud_1") || !strings.Contains(out, want) {
		t.Errorf("list output missing audience or rule summary:\n%s", out)
	}
}

func TestAudiencesShow_UsageFlagExpandsUsedBy(t *testing.T) {
	var gotExpand []string
	server := audiencesServer(t, &gotExpand)

	out, _, err := runProjectSetupCommand(t, server.URL, "audiences", "show", "aud_1", "--usage", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotExpand) != 1 || gotExpand[0] != "used_by" {
		t.Errorf("expand = %v, want [used_by]", gotExpand)
	}
	for _, want := range []string{"Pro in Germany", "Germany promo", "Targeting rule", "customer-lists/cl_1"} {
		if !strings.Contains(out, want) {
			t.Errorf("show output missing %q:\n%s", want, out)
		}
	}
}

func TestAudiencesShow_JSONReturnsRawAudience(t *testing.T) {
	server := audiencesServer(t, nil)

	out, _, err := runProjectSetupCommand(t, server.URL, "audiences", "show", "aud_1", "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"schema_version": 1`, `"customer_list_id": "cl_1"`, `"operator": "greaterThan"`} {
		if !strings.Contains(out, want) {
			t.Errorf("json output missing %s:\n%s", want, out)
		}
	}
}

func TestAudiencesShow_GroupWithoutConditionsMatchesEveryCustomer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/proj/audiences/aud_all" {
			http.Error(w, "unexpected request: "+r.URL.Path, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"aud_all","object":"audience","project_id":"proj","name":"All customers","rules":{"groups":[{"conditions":[]}]},"created_at":1767225600000}`)
	}))
	t.Cleanup(server.Close)

	out, _, err := runProjectSetupCommand(t, server.URL, "audiences", "show", "aud_all", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "matches every customer") || strings.Contains(out, "match:") {
		t.Errorf("show output should say the audience matches every customer:\n%s", out)
	}
}

func TestAudiencePreviewAndWrites(t *testing.T) {
	const rules = `{"rules":{"groups":[{"conditions":[{"field":"country","operator":"is","value":"DE"}]}]}}`
	config := `{"name":"Germany",` + rules[1:]
	for _, tc := range []struct {
		name, config, path, want string
		args                     []string
	}{
		{"preview", config, "/actions/preview", rules, []string{"preview"}},
		{"create", config, "", config, []string{"create"}},
		{"rename", `{"name":"New"}`, "/aud_1", `{"name":"New"}`, []string{"update", "aud_1", "--yes"}},
		{"replace rules", rules, "/aud_1", rules, []string{"update", "aud_1", "--yes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if r.Method != "POST" || r.URL.Path != "/projects/proj/audiences"+tc.path || strings.TrimSpace(string(body)) != tc.want {
					t.Errorf("request = %s %s %s", r.Method, r.URL, body)
				}
				if tc.name == "preview" {
					if r.URL.RawQuery != "" {
						t.Errorf("unexpected query: %s", r.URL.RawQuery)
					}
					io.WriteString(w, `{"stats":{"total_customers":42},"customer_sample":[{"app_user_id":"cus_1"}]}`)
				} else {
					io.WriteString(w, audienceJSON)
				}
			}))
			defer srv.Close()
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			args := append([]string{"audiences"}, tc.args...)
			args = append(args, "--config", path, "--json", "--no-input")
			if tc.name == "replace rules" {
				_, _, err := runProjectSetupCommand(t, srv.URL, "audiences", "update", "aud_1", "--config", path, "--no-input")
				if err == nil || !strings.Contains(err.Error(), "--yes") {
					t.Fatalf("expected confirmation requirement, got %v", err)
				}
			}
			out, _, err := runProjectSetupCommand(t, srv.URL, args...)
			want := "aud_1"
			if tc.name == "preview" {
				want = "cus_1"
			}
			if err != nil || !strings.Contains(out, want) {
				t.Fatalf("output=%s err=%v", out, err)
			}
		})
	}
}

func TestAudienceRejectsIncompleteConfig(t *testing.T) {
	for _, tc := range []struct{ cmd, config, want string }{
		{"preview", `{"name":"Only"}`, "requires rules"},
		{"create", `{"name":"Missing rules"}`, "missing"},
		{"update", `{}`, "requires name or rules"},
		{"update", `{"rules":{"groups":[{}]}}`, "conditions"},
		{"update", `{"name":"New","rulez":{}}`, "unknown field"},
	} {
		path := filepath.Join(t.TempDir(), "input.json")
		if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
			t.Fatal(err)
		}
		_, _, err := runProjectSetupCommand(t, "http://127.0.0.1:1", "audiences", tc.cmd, "--config", path, "--no-input")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s %s: %v", tc.cmd, tc.config, err)
		}
	}
}

func TestAudiencePreviewSorting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.json")
	if err := os.WriteFile(path, []byte(`{"rules":{"groups":[{"conditions":[]}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("sort_by") != "first_seen_at" || q.Get("sort_direction") != "desc" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		io.WriteString(w, `{"stats":{},"customer_sample":[{"app_user_id":"cus_1","first_seen_at":1767225600000,"latest_product_name":"Pro Monthly"}]}`)
	}))
	defer srv.Close()
	out, _, err := runProjectSetupCommand(t, srv.URL, "audiences", "preview", "--config", path, "--sort-by", "first_seen_at", "--sort-direction", "desc", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"FIRST SEEN", "2026-01-01", "LATEST PURCHASE", "Pro Monthly"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	for _, flag := range []string{"--sort-by", "--sort-direction"} {
		_, _, err := runProjectSetupCommand(t, srv.URL, "audiences", "preview", "--config", path, flag, "invalid", "--no-input")
		if err == nil || !strings.Contains(err.Error(), flag) {
			t.Errorf("%s: %v", flag, err)
		}
	}
}

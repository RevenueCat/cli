package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
)

func TestAPIDiscoveryOffline(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"describe", "get-product-store-state-operation"}, []string{"GET /projects/{project_id}/products/{product_id}/store_state/{operation_id}"}},
		{[]string{"describe", "list-customer-events", "--json", "--format", ".data.commands[]"}, []string{"rc customers events", "rc customers ads"}},
		{[]string{"example", "preview-audience", "--variant", "AudiencePreviewById"}, []string{"audience_uuid"}},
		{[]string{"example", "preview-audience", "--variant", "AudiencePreviewByRules"}, []string{"rules", "groups"}},
		{[]string{"list", "--tag", "customer", "--json", "--format", ".data[].operationId"}, []string{"list-customer-events"}},
		{[]string{"search", "Products store operation"}, []string{"get-product-store-state-operation", "rc products store operation"}},
		{[]string{"search", "offerings list", "--json", "--format", ".data[].commands[]"}, []string{"rc offerings list"}},
		{[]string{"search", "grant", "entitlements"}, []string{"grant-customer-entitlement"}},
		{[]string{"search", "GET events customer"}, []string{"list-customer-events"}},
		{[]string{"search", "CHART-ANNOTATION"}, []string{"list-chart-annotations", "delete-chart-annotation"}},
		{[]string{"describe", "list-customer-events"}, []string{"GET /projects/{project_id}/customers/{customer_id}/events", "customer_information:customers:read", "sandbox", "production", "ListCustomerEvents"}},
		{[]string{"describe", "preview-audience", "--json", "--format", `.data.requestBody.content["application/json"].schema["$ref"]`}, []string{"#/components/schemas/PreviewAudienceRequest"}},
		{[]string{"models", "--json", "--format", ".data[]"}, []string{"CustomerEvent", "PreviewAudienceRequest"}},
		{[]string{"model", "PreviewAudienceRequest", "--json", "--format", `.data.oneOf[]["$ref"]`}, []string{"AudiencePreviewById", "AudiencePreviewByRules"}},
		{[]string{"example", "create-audience", "--json", "--format", ".data.rules.groups[0].conditions[0].field"}, []string{"status"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, stderr, err := runCmd(t, append([]string{"api"}, tc.args...)...)
			if err != nil {
				t.Fatalf("%v: %s", err, stderr)
			}
			for _, s := range tc.want {
				if !strings.Contains(out, s) {
					t.Fatalf("missing %q in %s", s, out)
				}
			}
			if tc.args[0] == "list" && strings.Contains(out, "list-chart-annotations") {
				t.Fatal("unrelated tag included")
			}
		})
	}
}

func TestAPIExampleBody(t *testing.T) {
	out, _, err := runCmd(t, "api", "example", "create-offering")
	var body map[string]any
	if err != nil || json.Unmarshal([]byte(out), &body) != nil || body["lookup_key"] == nil || body["display_name"] == nil || body["data"] != nil {
		t.Fatalf("expected a bare request body, got %s (%v)", out, err)
	}
}

func TestAPIDocsErrors(t *testing.T) {
	for _, args := range [][]string{{"model", "MissingModel"}, {"describe", "not-an-operation"}, {"example", "list-customer-events"}, {"example", "preview-audience", "--variant", "Other"}} {
		out, _, err := runCmd(t, append([]string{"api"}, args...)...)
		if err == nil || out != "" {
			t.Errorf("api %v: got %q, %v", args, out, err)
		}
	}
}

func TestAPIRawWithDiscoverySubcommands(t *testing.T) {
	for _, method := range []string{"GET", "POST", "PATCH", "PUT", "DELETE", "get", "HEAD", "options"} {
		t.Run(method, func(t *testing.T) {
			const path = "/unlisted?limit=1"
			const response = `{"ok":true}`
			want := response + "\n"
			if method == "HEAD" {
				want = ""
			}
			var body string
			args := []string{"api", method, path}
			if method == "POST" {
				body = `{"name":"example"}`
				args = append(args, "--body", body)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got, _ := io.ReadAll(r.Body)
				if r.Method != strings.ToUpper(method) || r.URL.RequestURI() != path || string(got) != body || r.Header.Get("Authorization") != "Bearer sk_test" {
					t.Errorf("unexpected request %s %s %s", r.Method, r.URL, got)
				}
				_, _ = io.WriteString(w, response)
			}))
			defer srv.Close()
			out, _, err := runProjectSetupCommand(t, srv.URL, args...)
			if err != nil || out != want {
				t.Fatalf("raw request: %q, %v", out, err)
			}
		})
	}
}

func TestAPIUnmapped(t *testing.T) {
	out, _, err := runCmd(t, "api", "list", "--unmapped", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Data []struct {
			ID       string `json:"operationId"`
			Commands []string
		}
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, op := range result.Data {
		if op.ID == "set-product-store-state" {
			found = true
		}
		if len(op.Commands) > 0 || op.ID == "list-discounts" || op.ID == "list-customer-events" || op.ID == "preview-audience" {
			t.Errorf("unexpected unmapped operation %s", op.ID)
		}
	}
	if !found {
		t.Fatal("missing set-product-store-state")
	}
}

func TestAPISearchRequiresWords(t *testing.T) {
	for _, term := range []string{"", "   ", "/..."} {
		out, _, err := runCmd(t, "api", "search", term, "--json")
		if cli.ExitCodeFor(err) != 2 || out != "" || !strings.Contains(err.Error(), "letter or digit") {
			t.Errorf("search %q: exit error %v, stdout length %d", term, err, len(out))
		}
	}
}

func TestSearchWords(t *testing.T) {
	for _, term := range []string{"not-a-real-operation", "rc"} {
		out, _, err := runCmd(t, "api", "search", term, "--json", "--format", ".data | length")
		if err != nil || strings.TrimSpace(out) != "0" {
			t.Fatalf("%q: got %q (%v)", term, out, err)
		}
	}
	out, _, err := runCmd(t, "api", "search", "get", "--json", "--format", ".data[].operationId")
	if err != nil || strings.Contains(out, "create-targeting-rule") || !strings.Contains(out, "get-offering") {
		t.Fatalf("whole word search: %s (%v)", out, err)
	}
	out, _, err = runCmd(t, "api", "search", "customers", "events")
	full, _, fullErr := runCmd(t, "api", "search", "rc customers events")
	if fullErr != nil || full != out {
		t.Fatalf("pasted command: %q (%v)", full, fullErr)
	}
	quoted, _, err2 := runCmd(t, "api", "search", "customers events")
	if err != nil || err2 != nil || out != quoted || !strings.Contains(out, "list-customer-events") {
		t.Fatalf("multiword search: %q %v %v", out, err, err2)
	}
}

func TestAPISearchSchema(t *testing.T) {
	for _, args := range [][]string{
		{"schema", "api", "search", "--json", "--format", ".data.args"},
		{"commands", "--schemas", "--json", "--format", `.data.commands[] | select(.path=="rc api") | .commands[] | select(.path=="rc api search") | .args`},
	} {
		out, _, err := runCmd(t, args...)
		var params []struct {
			Name               string
			Required, Variadic bool
		}
		if err != nil || json.Unmarshal([]byte(out), &params) != nil || len(params) != 1 || params[0].Name != "term" || !params[0].Required || !params[0].Variadic {
			t.Fatalf("%v: %q (%v)", args, out, err)
		}
	}
}

func TestAPITypoNeverSendsRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { t.Errorf("unexpected %s", r.Method) }))
	defer srv.Close()
	for _, args := range [][]string{{"api", "serach"}, {"api", "serach", "customers", "--body", "@missing-file"}, {"api", "serach", "customers", "events"}} {
		_, _, err := runProjectSetupCommand(t, srv.URL, args...)
		if cli.ExitCodeFor(err) != 2 || !strings.Contains(err.Error(), `unknown command "serach" for "rc api"; did you mean "search"?`) {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

func TestAPIExampleMissingDefault(t *testing.T) {
	out, _, err := runCmd(t, "api", "example", "extend-subscription", "--json")
	if cli.ExitCodeFor(err) != 2 || out != "" || !strings.Contains(err.Error(), "--variant") ||
		!strings.Contains(err.Error(), "ExtendSubscriptionByDuration") || !strings.Contains(err.Error(), "ExtendSubscriptionUntilDate") {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestAPIExampleVariants(t *testing.T) {
	out, hint, err := runCmd(t, "api", "example", "create-app")
	if err != nil || !json.Valid([]byte(out)) || !strings.Contains(hint, "--variant") || !strings.Contains(hint, "Stripe") {
		t.Fatalf("body %q hint %q (%v)", out, hint, err)
	}
	out, _, err = runCmd(t, "api", "describe", "create-app", "--json", "--format", ".data.variants[]")
	if err != nil || !strings.Contains(out, "Stripe") || !strings.Contains(out, "Amazon") {
		t.Fatalf("variants %q %v", out, err)
	}
}

package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
		{[]string{"search", "GET events customer"}, []string{"list-customer-events"}},
		{[]string{"search", "CHART-ANNOTATION"}, []string{"list-chart-annotations", "delete-chart-annotation"}},
		{[]string{"search", "not-a-real-operation", "--json", "--format", ".data | length"}, []string{"0"}},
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
	for _, method := range []string{"GET", "POST"} {
		t.Run(method, func(t *testing.T) {
			const path = "/unlisted?limit=1"
			const response = `{"ok":true}`
			var body string
			args := []string{"api", method, path}
			if method == "POST" {
				body = `{"name":"example"}`
				args = append(args, "--body", body)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got, _ := io.ReadAll(r.Body)
				if r.Method != method || r.URL.RequestURI() != path || string(got) != body || r.Header.Get("Authorization") != "Bearer sk_test" {
					t.Errorf("unexpected request %s %s %s", r.Method, r.URL, got)
				}
				_, _ = io.WriteString(w, response)
			}))
			defer srv.Close()
			out, _, err := runProjectSetupCommand(t, srv.URL, args...)
			if err != nil || out != response+"\n" {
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
	for _, op := range result.Data {
		if len(op.Commands) > 0 || op.ID == "list-discounts" || op.ID == "list-customer-events" || op.ID == "preview-audience" {
			t.Errorf("unexpected unmapped operation %s", op.ID)
		}
	}
}

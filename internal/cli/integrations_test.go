package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const integrationFixture = `{"id":"intg","vendor":"adjust","name":"Mobile","status":"active","app_ids":["app1"],"settings":{"has_ios_app_token":true,"url":"https://hooks.example","events":{"trial":{"enabled":true,"name":"trial_started"},"renewal":{"name":"renewal_event"}}}}`

func TestIntegrationVendorSchemaIsExperimental(t *testing.T) {
	out, _, err := runProjectSetupCommand(t, "", "schema", "integrations", "vendors", "list", "--json", "--format", ".data.experimental")
	if err != nil || strings.TrimSpace(out) != "true" {
		t.Fatalf("expected experimental vendor command, got %q, %v", out, err)
	}
}

func TestIntegrationReadOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/projects/proj/integrations":
			io.WriteString(w, `{"items":[`+integrationFixture+`]}`)
		case "/projects/proj/integrations/intg":
			io.WriteString(w, integrationFixture)
		case "/projects/proj/integrations/vendors":
			io.WriteString(w, `{"items":[{"display_name":"Adjust","vendor":"adjust"}]}`)
		case "/projects/proj/integrations/vendors/adjust":
			io.WriteString(w, `{"vendor":"adjust","settings_schema":{"type":"object"}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer srv.Close()
	for _, tc := range []struct{ args, want string }{
		{"list --no-input", "Mobile"}, {"list --json", "has_ios_app_token"}, {"show intg --json", "trial"}, {"show intg --no-input", "active"},
		{"show intg --no-input", "has_ios_app_token"}, {"show intg --no-input", "events.trial.enabled"},
		{"show intg --json", "https://hooks.example"}, {"show intg --no-input", "renewal_event"}, {"list --json", "trial_started"},
		{"vendors list --no-input", "Adjust"}, {"vendors show adjust --json", "settings_schema"},
	} {
		out, stderr, err := runProjectSetupCommand(t, srv.URL, append([]string{"integrations"}, strings.Fields(tc.args)...)...)
		if err != nil || !strings.Contains(out, tc.want) || strings.Contains(out+stderr, "secret") {
			t.Errorf("%s: %s %s %v", tc.args, out, stderr, err)
		}
	}
}

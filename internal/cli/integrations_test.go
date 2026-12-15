package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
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

func TestIntegrationConfig(t *testing.T) {
	const config = `{"vendor":"webhooks","settings":{"authorization_header":"secret","should_send_paywall_events":false},"app_ids":[]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != config {
			t.Errorf("unexpected config %s", body)
		}
		if strings.HasSuffix(r.URL.Path, "/invalid") {
			w.WriteHeader(422)
			io.WriteString(w, `{"type":"parameter_error","message":"invalid authorization_header: secret"}`)
			return
		}
		io.WriteString(w, integrationFixture)
	}))
	defer srv.Close()
	for _, tc := range []struct {
		cmd, body string
		exit      int
	}{
		{"create", config, 0}, {"update intg", config, 0}, {"update invalid", config, 1},
		{"create", `{"vendor":"webhooks"}`, 2}, {"create", `{"vendor":"secret","settings":{}}`, 2},
		{"update intg", `{"vendor":"webhooks","secret":1}`, 2}, {"update intg", `{"vendor":"webhooks"}`, 2},
		{"update intg", `{"vendor":"webhooks","status":"other"}`, 2},
	} {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		args := append(strings.Fields("integrations "+tc.cmd), "--config", path, "--yes", "--json")
		out, stderr, err := runProjectSetupCommand(t, srv.URL, args...)
		if cli.ExitCodeFor(err) != tc.exit || strings.Contains(out+stderr, "secret") || (err != nil && strings.Contains(err.Error(), "secret")) {
			t.Errorf("%s: %v, %s %s", tc.cmd, err, out, stderr)
		}
		if tc.exit == 1 && (err == nil || !strings.Contains(err.Error(), "authorization_header")) {
			t.Errorf("missing field: %v", err)
		}
		if tc.exit == 0 && !strings.Contains(out, "intg") {
			t.Errorf("missing result: %s", out)
		}
	}
}

func TestIntegrationValidationMessage(t *testing.T) {
	const config = `{"vendor":"adjust","settings":{"ios_app_token":"app","android_app_token":"app-private","web_app_token":"a"}}`
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	for _, status := range []int{400, 422} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			io.WriteString(w, `{"type":"parameter_error","message":"invalid android_app_token: app-private, 'app', 'a'"}`)
		}))
		_, _, err := runProjectSetupCommand(t, srv.URL, "integrations", "create", "--config", path, "--yes", "--json")
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "invalid android_app_token: [redacted], '[redacted]', '[redacted]'") {
			t.Errorf("HTTP %d: %v", status, err)
		}
	}
}

func TestIntegrationDashboardLinks(t *testing.T) {
	for _, tc := range []struct{ vendor, status, settings, path string }{
		{"apple_search_ads", "not_connected", "{}", "connections"},
		{"admob", "connection_revoked", "{}", "connections"},
		{"intercom", "not_connected", `{"has_api_key":false}`, "connections"},
		{"adjust", "disabled", `{"has_ios_app_token":false,"has_android_app_token":false}`, "secrets"},
		{"adjust", "active", `{"has_ios_app_token":false,"has_android_app_token":true}`, ""},
		{"webhooks", "active", `{"has_authorization_header":false}`, ""},
		{"webhooks", "disabled", `{"has_authorization_header":false,"has_signing_secret":false}`, ""},
		{"adjust", "disabled", `{"has_ios_app_token":true,"has_android_app_token":false}`, ""},
		{"braze", "disabled", `{"has_extension_function_shared_secret":false}`, ""},
		{"adjust", "active", `{"has_ios_app_token":true,"enabled":false}`, ""},
	} {
		t.Run(tc.vendor+tc.status, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, `{"id":"intg","vendor":"`+tc.vendor+`","status":"`+tc.status+`","settings":`+tc.settings+`}`)
			}))
			defer srv.Close()
			path := filepath.Join(t.TempDir(), "input.json")
			if err := os.WriteFile(path, []byte(`{"vendor":"`+tc.vendor+`","settings":{}}`), 0600); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"integrations", "create", "--config", path, "--yes", "--json"}, {"integrations", "show", "intg", "--no-input"}} {
				out, _, err := runProjectSetupCommand(t, srv.URL, args...)
				if err != nil || (tc.path == "" && strings.Contains(out, "app.revenuecat.com")) || (tc.path != "" && !strings.Contains(out, "/"+tc.path+"/integrations/intg")) {
					t.Errorf("%v: %s %v", args, out, err)
				}
			}
		})
	}
}

func TestIntegrationDeliveryCommands(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/event_deliveries") {
			io.WriteString(w, `{"items":[{"template":"track","status":"failed"}]}`)
			return
		}
		io.WriteString(w, `{"items":[{"template":"track","status":"failed","attempts":[{"response_code":502,"response_body":"missing event","request_body":"secret","response_headers":{"token":"secret"}}]},{"template":"identify","status":"skipped","attempts":[{"skip_reasons":["missing_id"]}]}]}`)
	}))
	defer srv.Close()
	for _, tc := range []struct {
		args, want string
		exit       int
	}{
		{"list intg --no-input", "failed", 0}, {"list intg --json", "track", 0},
		{"show intg " + uuidItemID(1) + " --json", "missing_id", 0},
		{"show intg " + uuidItemID(1) + " --include-response-body --json", "missing event", 0},
		{"show intg invalid", "", 2}, {"list intg --event-id invalid", "", 2},
		{"list intg --status invalid", "", 2}, {"list intg --end-date yesterday", "", 2},
	} {
		args := append([]string{"integrations", "deliveries"}, strings.Fields(tc.args)...)
		out, stderr, err := runProjectSetupCommand(t, srv.URL, args...)
		if cli.ExitCodeFor(err) != tc.exit || !strings.Contains(out, tc.want) || strings.Contains(out+stderr, "secret") || (!strings.Contains(tc.args, "--include-response-body") && strings.Contains(out, "response_body")) {
			t.Errorf("%s: %s %s %v", tc.args, out, stderr, err)
		}
	}
}

func TestIntegrationDeliveryEventFilter(t *testing.T) {
	eventID := uuidItemID(1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Has("starting_after") || q.Has("start_date") || q.Has("end_date") {
			w.WriteHeader(400)
			io.WriteString(w, `{"type":"parameter_error","message":"event_id conflicts with date or cursor"}`)
			return
		}
		if q.Get("event_id") != eventID {
			t.Errorf("unexpected filters: %s", r.URL)
		}
		io.WriteString(w, `{"items":[]}`)
	}))
	defer srv.Close()
	args := []string{"integrations", "deliveries", "list", "intg", "--event-id", eventID}
	if _, _, err := runProjectSetupCommand(t, srv.URL, args...); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--start-date", "--end-date", "--cursor"} {
		_, _, err := runProjectSetupCommand(t, srv.URL, append(args, flag, "2026-09-01")...)
		if cli.ExitCodeFor(err) != 1 || !strings.Contains(err.Error(), "event_id conflicts") {
			t.Errorf("%s: got %v", flag, err)
		}
	}
}

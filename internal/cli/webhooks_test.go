package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
)

const webhookResponse = `{"id":"wh_1","name":"Backend","url":"https://example.com","environment":"sandbox","app_id":"app1","event_types":["renewal"],"status":"disabled"}`

func TestWebhookSettings(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"create defaults", []string{"create", "--name", "Backend", "--url", "https://example.com"}, `{"name":"Backend","url":"https://example.com"}`},
		{"create defaults", []string{"create", "--name", "Backend", "--url", "https://example.com", "--app-id", "all", "--environment", "all", "--event-type", "recommended", "--status", "disabled"}, `{"name":"Backend","url":"https://example.com","status":"disabled"}`},
		{"create filtered", []string{"create", "--name", "Backend", "--url", "https://example.com", "--app-id", "app1", "--environment", "sandbox", "--event-type", "initial_purchase", "--event-type", "renewal", "--status", "disabled"}, `{"name":"Backend","url":"https://example.com","app_id":"app1","environment":"sandbox","event_types":["initial_purchase","renewal"],"status":"disabled"}`},
		{"edit", []string{"update", "wh_1", "--app-id", "app1", "--environment", "production", "--event-type", "renewal,expiration"}, `{"app_id":"app1","environment":"production","event_types":["renewal","expiration"]}`},
		{"omit filters", []string{"update", "wh_1", "--name", "Renamed"}, `{"name":"Renamed"}`},
		{"experiment opt-in", []string{"update", "wh_1", "--event-type", "experiment_exposure"}, `{"event_types":["experiment_exposure"]}`},
		{"recommended events", []string{"update", "wh_1", "--event-type", "recommended"}, `{"event_types":null}`},
		{"clear all", []string{"update", "wh_1", "--app-id", "all", "--environment", "all", "--event-type", "recommended"}, `{"app_id":null,"environment":null,"event_types":null}`},
		{"pause", []string{"update", "wh_1", "--status", "disabled", "--yes"}, `{"status":"disabled"}`},
		{"resume", []string{"update", "wh_1", "--status", "active", "--yes"}, `{"status":"active"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := "/projects/proj/integrations/webhooks"
				if tc.args[0] == "update" {
					path += "/wh_1"
				}
				if r.Method != http.MethodPost || r.URL.Path != path {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
				var got, want map[string]any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
					t.Error(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("body = %v, want %v", got, want)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, webhookResponse)
			}))
			defer srv.Close()
			out, stderr, err := runProjectSetupCommand(t, srv.URL, append([]string{"webhooks", "--json", "--no-input"}, tc.args...)...)
			if err != nil || stderr != "" || !strings.Contains(out, "wh_1") {
				t.Fatalf("out=%s stderr=%s err=%v", out, stderr, err)
			}
		})
	}
}

func TestWebhookInvalidSettings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Errorf("unexpected request %s", r.URL.Path) }))
	defer srv.Close()
	for _, args := range [][]string{{"--status", "paused"}, {"--app-id", " "}, {"--environment", "<nil>"}, {"--environment", "test"}, {"--event-type", "not_an_event"}, {"--event-type", "all"}, {"--event-type", "recommended,renewal"}, {"--event-type", ""}} {
		_, _, err := runProjectSetupCommand(t, srv.URL, append([]string{"webhooks", "update", "wh_1", "--no-input"}, args...)...)
		if err == nil || cli.ExitCodeFor(err) != 2 || !strings.Contains(err.Error(), args[0]) {
			t.Errorf("%v: expected usage error, got %v", args, err)
		}
	}
}

func TestWebhookReadback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method %s", r.Method)
		}
		if strings.HasSuffix(r.URL.Path, "/wh_1") {
			_, _ = io.WriteString(w, webhookResponse)
			return
		}
		_, _ = io.WriteString(w, `{"items":[`+webhookResponse+`],"object":"list","next_page":null}`)
	}))
	defer srv.Close()
	for _, args := range [][]string{{"list", "--json"}, {"show", "wh_1", "--json"}, {"list", "--no-input"}} {
		out, _, err := runProjectSetupCommand(t, srv.URL, append([]string{"webhooks"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "disabled") || !strings.Contains(out, "sandbox") {
			t.Errorf("missing status or environment: %s", out)
		}
		if args[len(args)-1] == "--json" && (!strings.Contains(out, "app1") || !strings.Contains(out, "renewal")) {
			t.Errorf("missing app or event types: %s", out)
		}
	}
}

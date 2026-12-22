package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
)

// paywallResponseJSON is the v2 API paywall body for pw_new at a given
// offering and draft revision.
func paywallResponseJSON(offeringJSON string, revision int) string {
	return fmt.Sprintf(`{"id":"pw_new","offering_id":%s,"created_at":1720000000000,"published_at":null,"components":{"published":null,"draft":{"revision":%d,"components_config":{},"components_localizations":{},"default_locale":"en_US","automatically_scale_font_size":true}}}`, offeringJSON, revision)
}

// stubEditorServer serves one minimal completed design turn and counts the
// requests it received.
func stubEditorServer(t *testing.T) (*httptest.Server, *int) {
	t.Helper()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"type\":\"run.started\",\"session_id\":\"sess1\"}\n\n")
		io.WriteString(w, "data: {\"type\":\"run.completed\",\"session_id\":\"sess1\",\"trace_id\":\"tr1\",\"paywall\":{\"default_locale\":\"en_US\",\"offering_id\":null,\"components_config\":{\"stack\":true},\"components_localizations\":{\"en_US\":{}}},\"activity\":[],\"__unstable_session_items\":[{\"k\":3}]}\n\n")
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

// paywallAITestServers stubs both the v2 API (draft creation) and the AI Editor. offeringID == "" makes the v2 API stubs serve a standalone paywall.
// The editor stream echoes offering_id as null, as the live service does
// after a template load.
func paywallAITestServers(t *testing.T, offeringID string) (apiURL, paywallAIURL string, editorInputs, createInputs *[]map[string]any) {
	t.Helper()
	offeringJSON := "null"
	if offeringID != "" {
		offeringJSON = `"` + offeringID + `"`
	}
	var created []map[string]any
	var patched []map[string]any
	// The draft revision is stateful like the backend's: GET serves the current
	// one, a PATCH must carry it (the conflict guard) and bumps it.
	revision := 3
	paywallJSON := func() string { return paywallResponseJSON(offeringJSON, revision) }
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/paywalls"):
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			created = append(created, body)
			io.WriteString(w, `{"id":"pw_new","offering_id":`+offeringJSON+`,"created_at":1720000000000,"published_at":null}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/paywalls/pw_new"):
			io.WriteString(w, paywallJSON())
		case r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/paywalls/pw_new"):
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["revision"] != float64(revision) {
				t.Errorf("PATCH revision = %v, server draft is at %d", body["revision"], revision)
			}
			patched = append(patched, body)
			revision++
			io.WriteString(w, paywallJSON())
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/ui_config"):
			io.WriteString(w, `{"object":"ui_config","fonts":{"RCFM:1_font1:Inter-Bold":{"ios":{"family":"Inter","weight":700}}},"presets":{"saved_colors":["#1A2B3C"],"saved_gradients":[]}}`)
		default:
			t.Errorf("unexpected API request %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(func() {
		if len(patched) == 0 {
			t.Error("design was never PATCHed onto the RevenueCat draft")
			return
		}
		config, _ := patched[len(patched)-1]["components_config"].(map[string]any)
		if config["stack"] != true {
			t.Errorf("PATCH components_config = %v", patched[len(patched)-1]["components_config"])
		}
	})
	t.Cleanup(apiServer.Close)

	var inputs []map[string]any
	paywallAIServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/editor/v1/stream" {
			t.Errorf("paywall AI path = %s", r.URL.Path)
			return
		}
		var input map[string]any
		json.NewDecoder(r.Body).Decode(&input)
		inputs = append(inputs, input)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"type\":\"run.started\",\"session_id\":\"sess1\"}\n\n")
		io.WriteString(w, "data: {\"type\":\"turn.snapshot\",\"session_id\":\"sess1\",\"turn_index\":0,\"paywall\":{\"default_locale\":\"en_US\",\"offering_id\":null,\"components_config\":{\"stack\":true},\"components_localizations\":{\"en_US\":{}}},\"activity\":[{\"id\":\"a1\",\"type\":\"tool\",\"tool_name\":\"edit_components\",\"status\":\"success\",\"display\":{\"text\":\"Built hero section\"}}],\"__unstable_session_items\":[{\"k\":1}]}\n\n")
		io.WriteString(w, "data: {\"type\":\"run.completed\",\"session_id\":\"sess1\",\"trace_id\":\"tr1\",\"paywall\":{\"default_locale\":\"en_US\",\"offering_id\":null,\"components_config\":{\"stack\":true},\"components_localizations\":{\"en_US\":{}}},\"activity\":[{\"id\":\"a1\",\"type\":\"tool\",\"tool_name\":\"edit_components\",\"status\":\"success\",\"display\":{\"text\":\"Built hero section\"}},{\"id\":\"a2\",\"type\":\"assistant_message\",\"content\":\"Done — calm annual-first layout.\"}],\"__unstable_session_items\":[{\"k\":2}],\"result_screenshots\":[{\"color_scheme\":\"light\",\"mime_type\":\"image/png\",\"data_base64\":\"UE5H\"}]}\n\n")
	}))
	t.Cleanup(paywallAIServer.Close)
	return apiServer.URL, paywallAIServer.URL, &inputs, &created
}

// runAgentCmd is runCmd without the env reset, so RC_BASE_URL /
// RC_PAYWALL_AI_BASE_URL stubs set by the test survive.
func runAgentCmd(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	t.Setenv("RC_CONFIG_DIR", t.TempDir())
	var out, errb bytes.Buffer
	root := cli.NewRootCmd("test")
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return out.String(), errb.String(), err
}

// staleTestSession is a session file whose stored revision the tests pit
// against the API stub's current draft revision.
const staleTestSession = `{
  "version": 1,
  "project_id": "proj1",
  "paywall_id": "pw_new",
  "session_id": "sess1",
  "revision": 3,
  "paywall": {"default_locale": "en_US", "offering_id": null, "components_config": {"stack": true}, "components_localizations": {"en_US": {}}},
  "ui_config": {"fonts": {}, "presets": {"saved_colors": []}},
  "product_variables": {},
  "__unstable_session_items": [{"k": 2}]
}`

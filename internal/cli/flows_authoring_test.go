package cli_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
)

func TestFlowExportUpdateRoundTrip(t *testing.T) {
	var update map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/proj/flows/wf_1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		switch r.Method {
		case http.MethodGet:
			if r.URL.Query().Get("expand") != "steps" {
				t.Errorf("expand = %q, want steps", r.URL.Query().Get("expand"))
			}
			_, _ = io.WriteString(w, `{"id":"wf_1","object":"flow","revision":4,"type":"web-funnel","display_name":"Checkout","initial_step_id":"screen","single_step_fallback_id":null,"app_id":null,"metadata":{"large":9007199254740993},"custom_parameters":null,"content_max_width":null,"steps":{"screen":{"type":"screen","screen":{"components_config":{"large":9007199254740993},"components_localizations":{"en_US":{"title":"Hello"}},"haptics_enabled":false}}}}`)
		case http.MethodPatch:
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Error(err)
			}
			_, _ = io.WriteString(w, `{"id":"wf_1","revision":5}`)
		default:
			t.Errorf("method = %s", r.Method)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "flow.json")
	out, _, err := runProjectSetupCommand(t, server.URL, "flows", "export", "wf_1", "--output", path, "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"schema_version"`) {
		t.Fatalf("missing envelope: %s", out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "schema_version") {
		t.Fatal("export contains CLI envelope")
	}
	_, _, err = runProjectSetupCommand(t, server.URL, "flows", "update", "wf_1", "--config", path, "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	if string(update["revision"]) != "4" || string(update["app_id"]) != "null" {
		t.Fatalf("revision/null changed: %s", update)
	}
	if !strings.Contains(string(update["updated_steps"]), "9007199254740993") || !strings.Contains(string(update["metadata"]), "9007199254740993") {
		t.Fatal("large integer lost precision")
	}
	if !strings.Contains(string(update["updated_steps"]), `"haptics_enabled":false`) || !strings.Contains(string(update["updated_steps"]), `"en_US"`) {
		t.Fatalf("screen fields lost: %s", update["updated_steps"])
	}
	if _, exists := update["deleted_step_ids"]; exists {
		t.Fatal("export inferred step deletions")
	}
}

func TestFlowValidationInvalidRendersIssuesAndFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/proj/flows/wf_1/actions/validate" || r.Method != "POST" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"object":"flow_validation","id":"wf_1","revision":4,"valid":false,"step_issues":{},"flow_issues":[{"key":"no_initial_step","message":"Choose a start step","severity":"error"}]}`)
	}))
	defer server.Close()
	out, _, err := runProjectSetupCommand(t, server.URL, "flows", "validate", "wf_1", "--revision", "4", "--json", "--no-input")
	if cli.ExitCodeFor(err) != 1 {
		t.Fatalf("exit = %d, error = %v", cli.ExitCodeFor(err), err)
	}
	if !strings.Contains(out, "Choose a start step") || !strings.Contains(out, `"valid": false`) {
		t.Fatalf("validation output = %s", out)
	}
}

func TestFlowValidationInvalidRendersIssueTableInHumanMode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"object":"flow_validation","id":"wf_1","revision":4,"valid":false,"step_issues":{"step_b":[{"key":"k","message":"Missing title","severity":"warning","component_id":"cmp_1"}],"step_a":[{"key":"k","message":"Bad link","severity":"error"}]},"flow_issues":[{"key":"no_initial_step","message":"Choose a start step","severity":"error"}]}`)
	}))
	defer server.Close()
	out, _, err := runProjectSetupCommand(t, server.URL, "flows", "validate", "wf_1", "--no-input")
	if cli.ExitCodeFor(err) != 1 {
		t.Fatalf("exit = %d, error = %v", cli.ExitCodeFor(err), err)
	}
	want := []string{"SEVERITY", "STEP", "COMPONENT", "MESSAGE", "Choose a start step", "step_a", "Bad link", "step_b", "cmp_1", "Missing title"}
	last := -1
	for _, w := range want {
		i := strings.Index(out, w)
		if i < last {
			t.Fatalf("%q missing or out of order in:\n%s", w, out)
		}
		last = i
	}
}

func TestFlowValidationWarningsOnlyRendersTableAndSucceeds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Prefer"); got != "include-flow-warnings" {
			t.Errorf("Prefer = %q", got)
		}
		_, _ = io.WriteString(w, `{"object":"flow_validation","id":"wf_1","revision":4,"valid":true,"step_issues":{"step_a":[{"key":"k","message":"Missing title","severity":"warning"}]},"flow_issues":[]}`)
	}))
	defer server.Close()
	out, _, err := runProjectSetupCommand(t, server.URL, "flows", "validate", "wf_1", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"SEVERITY", "warning", "step_a", "Missing title"} {
		if !strings.Contains(out, w) {
			t.Fatalf("%q missing in:\n%s", w, out)
		}
	}
}

func TestFlowGetIsAliasOfShow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/proj/flows/wf_1" || r.Method != "GET" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":"wf_1","revision":2,"published_at":null}`)
	}))
	defer server.Close()
	out, _, err := runProjectSetupCommand(t, server.URL, "flows", "get", "wf_1", "--json", "--no-input")
	if err != nil || !strings.Contains(out, `"id": "wf_1"`) {
		t.Fatalf("out = %s, err = %v", out, err)
	}
}

func TestFlowUpdateRejectsInvalidConfigsBeforeRequest(t *testing.T) {
	for _, data := range []string{`{"revision":1,"unknown":true}`, `{"revision":1} {"revision":2}`, `{"display_name":"x"}`} {
		path := filepath.Join(t.TempDir(), "flow.json")
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := runProjectSetupCommand(t, "http://127.0.0.1:0", "flows", "update", "wf_1", "--config", path, "--no-input")
		if err == nil || strings.Contains(err.Error(), "connection refused") {
			t.Fatalf("config %s was not rejected before HTTP: %v", data, err)
		}
	}
}

func TestFlowCreateAndDuplicateRemainUnpublished(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Method != "POST" {
			t.Errorf("method = %s", r.Method)
		}
		var body map[string]json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path == "/projects/proj/flows" {
			if string(body["type"]) != `"web-funnel"` || !strings.Contains(string(body["steps"]), `"screen"`) {
				t.Errorf("create body = %s", body)
			}
		} else if r.URL.Path == "/projects/proj/flows/wf_1/actions/duplicate" {
			if string(body["display_name"]) != `"Copy"` {
				t.Errorf("duplicate body = %s", body)
			}
		} else {
			t.Errorf("unexpected mutation: %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":"wf_copy","revision":1,"published_at":null}`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "flow.json")
	if err := os.WriteFile(path, []byte(`{"display_name":"Original","type":"web-funnel","steps":{"screen":{"type":"screen"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"flows", "create", "--config", path, "--json", "--no-input"},
		{"flows", "duplicate", "wf_1", "--name", "Copy", "--json", "--no-input"},
	} {
		if _, _, err := runProjectSetupCommand(t, server.URL, args...); err != nil {
			t.Fatal(err)
		}
	}
	if len(paths) != 2 {
		t.Fatalf("requests = %v", paths)
	}
}

func TestFlowCreateRequiresType(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()
	dir := t.TempDir()
	for name, config := range map[string]string{
		"missing": `{"display_name":"x"}`,
		"unknown": `{"display_name":"x","type":"funnel"}`,
	} {
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := runProjectSetupCommand(t, server.URL, "flows", "create", "--config", path, "--no-input")
		if err == nil || !strings.Contains(err.Error(), "type is required") {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

func TestFlowWritesPrintOnlyIDAndRevisionInHumanMode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"wf_copy","name":"Verbose name","revision":3,"published_at":null}`)
	}))
	defer server.Close()
	dir := t.TempDir()
	updatePath, createPath := filepath.Join(dir, "update.json"), filepath.Join(dir, "create.json")
	if err := os.WriteFile(updatePath, []byte(`{"revision":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(createPath, []byte(`{"display_name":"x","type":"general","steps":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"flows", "update", "wf_1", "--config", updatePath},
		{"flows", "create", "--config", createPath},
		{"flows", "duplicate", "wf_1"},
	} {
		out, _, err := runProjectSetupCommand(t, server.URL, append(args, "--no-input")...)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "wf_copy") || !strings.Contains(out, "3") || strings.Contains(out, "Verbose name") {
			t.Fatalf("%v output = %q", args, out)
		}
		jsonOut, _, err := runProjectSetupCommand(t, server.URL, append(args, "--json", "--no-input")...)
		if err != nil || !strings.Contains(jsonOut, "Verbose name") {
			t.Fatalf("%v json output = %q, err = %v", args, jsonOut, err)
		}
	}
}

func TestFlowPublishSendsRevision(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/proj/flows/wf_1/actions/publish" || r.Method != "POST" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		_, _ = io.WriteString(w, `{"id":"wf_1","revision":4,"published_at":1764590400000}`)
	}))
	defer server.Close()
	out, _, err := runProjectSetupCommand(t, server.URL, "flows", "publish", "wf_1", "--revision", "4", "--yes", "--no-input", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 1 || bodies[0] != `{"revision":4}` {
		t.Fatalf("bodies = %v", bodies)
	}
	if !strings.Contains(out, `"published_at"`) {
		t.Fatalf("output = %s", out)
	}
}

func TestFlowPublishSurfacesIgnoredExperimentEdits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Prefer"); got != "include-flow-warnings" {
			t.Errorf("Prefer = %q", got)
		}
		if r.URL.Path != "/projects/proj/flows/wf_1/actions/publish" || r.Method != "POST" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":"wf_1","revision":5,"step_warnings":{"split":[{"key":"Experiment_EditIgnored","severity":"warning","path":"param_values.primary_metric","message":"The experiment will keep its primary metric."}]}}`)
	}))
	defer server.Close()
	args := []string{"flows", "publish", "wf_1", "--yes", "--no-input"}
	_, stderr, err := runProjectSetupCommand(t, server.URL, args...)
	if err != nil || !strings.Contains(stderr, "Step split: The experiment will keep its primary metric.") {
		t.Fatalf("stderr = %s, err = %v", stderr, err)
	}
	out, stderr, err := runProjectSetupCommand(t, server.URL, append(args, "--json")...)
	if err != nil || !json.Valid([]byte(out)) || !strings.Contains(out, `"step_warnings"`) || !strings.Contains(out, "Experiment_EditIgnored") || strings.Contains(stderr, "Step split") {
		t.Fatalf("out = %s, stderr = %s, err = %v", out, stderr, err)
	}
}

func TestFlowPublishStaleRevisionPointsToCurrentDraft(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"object":"error","type":"resource_already_exists","message":"The Flow draft has changed since revision 3."}`)
	}))
	defer server.Close()
	_, _, err := runProjectSetupCommand(t, server.URL, "flows", "publish", "wf_1", "--revision", "3", "--yes", "--no-input")
	var hinted interface{ Hint() string }
	if !errors.As(err, &hinted) || !strings.Contains(hinted.Hint(), "rc flows show wf_1") {
		t.Fatalf("err = %v, want a hint to rc flows show", err)
	}
}

func TestFlowsUnpublish(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantErr  bool
		wantHint string
	}{
		{"unpublishes", http.StatusOK, `{"id":"wf_1","object":"flow","type":"paywall","display_name":"Live","published_at":null,"has_unpublished_changes":false}`, false, ""},
		{"hints when a rule or experiment uses the flow", http.StatusUnprocessableEntity, `{"type":"unprocessable_entity_error","message":"Cannot unpublish flow wf_1 because it's used by an active or scheduled checkpoint rule","retryable":false}`, true, "Checkpoint rules or experiments"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/projects/proj/flows/wf_1/actions/unpublish" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				posts++
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()

			_, _, err := runProjectSetupCommand(t, server.URL, "flows", "unpublish", "wf_1", "--yes", "--no-input", "--json")
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if posts != 1 {
				t.Fatalf("posts = %d, want 1", posts)
			}
			if tc.wantHint == "" {
				return
			}
			var hinted interface{ Hint() string }
			if !errors.As(err, &hinted) || !strings.Contains(hinted.Hint(), tc.wantHint) {
				t.Fatalf("err = %v, want a hint containing %q", err, tc.wantHint)
			}
		})
	}
}

func TestFlowsDelete(t *testing.T) {
	const published = `{"id":"wf_1","object":"flow","revision":2,"type":"paywall","display_name":"Live","published_at":1700000000000,"has_unpublished_changes":false}`
	const draft = `{"id":"wf_1","object":"flow","revision":1,"type":"general","display_name":"Draft","published_at":null,"has_unpublished_changes":true}`
	const inUse = `{"type":"unprocessable_entity_error","message":"Cannot delete flow wf_1 because it's used by an active or scheduled checkpoint rule","retryable":false}`
	for _, tc := range []struct {
		name        string
		flow        string
		deleteCode  int
		deleteBody  string
		args        []string
		wantDeletes int
		wantErr     string
		wantHint    string
	}{
		{"draft deletes without --force", draft, http.StatusOK, `{"object":"flow","id":"wf_1","deleted_at":1700000000001}`, nil, 1, "", ""},
		{"published refuses without --force", published, http.StatusOK, "", nil, 0, "published", "--force"},
		{"published deletes with --force", published, http.StatusOK, `{"object":"flow","id":"wf_1","deleted_at":1700000000001}`, []string{"--force"}, 1, "", ""},
		{"hints when a rule or experiment uses the flow", draft, http.StatusUnprocessableEntity, inUse, nil, 1, "checkpoint rule", "Checkpoint rules or experiments"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deletes int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/projects/proj/flows/wf_1" {
					t.Errorf("path = %s", r.URL.Path)
				}
				switch r.Method {
				case http.MethodGet:
					_, _ = io.WriteString(w, tc.flow)
				case http.MethodDelete:
					deletes++
					w.WriteHeader(tc.deleteCode)
					_, _ = io.WriteString(w, tc.deleteBody)
				default:
					t.Errorf("method = %s", r.Method)
				}
			}))
			defer server.Close()

			args := append([]string{"flows", "delete", "wf_1", "--yes", "--no-input", "--json"}, tc.args...)
			_, _, err := runProjectSetupCommand(t, server.URL, args...)
			if deletes != tc.wantDeletes {
				t.Fatalf("deletes = %d, want %d", deletes, tc.wantDeletes)
			}
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
			}
			var hinted interface{ Hint() string }
			if !errors.As(err, &hinted) || !strings.Contains(hinted.Hint(), tc.wantHint) {
				t.Fatalf("err = %v, want a hint containing %q", err, tc.wantHint)
			}
		})
	}
}

const publishedFlowResponse = `{"id":"wf_1","object":"flow","revision":7,"type":"web-funnel","published_at":1734100000000,"has_unpublished_changes":true,"initial_step_id":"welcome","single_step_fallback_id":null,"app_id":null,"metadata":{"dark_mode_enabled":true,"large":9007199254740993},"content_max_width":480,"steps":{"welcome":{"type":"screen","screen":{"components_config":{},"haptics_enabled":false}}}}`

func publishedFlowServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/proj/flows/wf_1" || r.Method != http.MethodGet {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("expand") != "steps" || query.Get("version") != "published" {
			t.Errorf("query = %q, want expand=steps&version=published", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, publishedFlowResponse)
	}))
}

func TestFlowShowPublishedRequestsThePublishedVersion(t *testing.T) {
	server := publishedFlowServer(t)
	defer server.Close()
	out, _, err := runProjectSetupCommand(t, server.URL, "flows", "show", "wf_1", "--published", "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"initial_step_id": "welcome"`) || !strings.Contains(out, `"content_max_width": 480`) {
		t.Fatalf("expected the published settings in output: %s", out)
	}
}

func TestFlowShowPublishedNeverPublishedFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"object":"error","type":"resource_missing","message":"Flow 'wf_1' has no published version"}`)
	}))
	defer server.Close()
	_, _, err := runProjectSetupCommand(t, server.URL, "flows", "show", "wf_1", "--published", "--json", "--no-input")
	if err == nil || !strings.Contains(err.Error(), "no published version") {
		t.Fatalf("expected the API's 'no published version' error, got: %v", err)
	}
}

func TestFlowExportPublishedWritesAnUpdateWithTheDraftRevision(t *testing.T) {
	server := publishedFlowServer(t)
	defer server.Close()
	path := filepath.Join(t.TempDir(), "live.json")
	out, _, err := runProjectSetupCommand(t, server.URL, "flows", "export", "wf_1", "--output", path, "--published", "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"revision": 7`) {
		t.Fatalf("expected the draft revision in the envelope: %s", out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var exported map[string]json.RawMessage
	if err := json.Unmarshal(data, &exported); err != nil {
		t.Fatal(err)
	}
	if string(exported["revision"]) != "7" {
		t.Fatalf("exported revision = %s, want 7", exported["revision"])
	}
	if _, ok := exported["custom_parameters"]; ok {
		t.Fatal("custom_parameters has no published copy and must stay omitted")
	}
	content := string(data)
	for _, want := range []string{`"welcome"`, `"haptics_enabled": false`, `9007199254740993`, `"content_max_width": 480`} {
		if !strings.Contains(content, want) {
			t.Fatalf("export lost %s:\n%s", want, content)
		}
	}
}

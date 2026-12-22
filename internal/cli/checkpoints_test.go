package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestCheckpointsList_ShowsIdentifiersAndPaginates(t *testing.T) {
	var gotLimit, gotCursor string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/proj/checkpoints" {
			http.Error(w, "unexpected request: "+r.URL.Path, http.StatusNotFound)
			return
		}
		gotLimit = r.URL.Query().Get("limit")
		gotCursor = r.URL.Query().Get("starting_after")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","next_page":"/v2/projects/proj/checkpoints?starting_after=chkpt_2","items":[
			{"id":"chkpt_1","object":"checkpoint","project_id":"proj","identifier":"app_open","created_via":"api","created_at":1767225600000},
			{"id":"chkpt_2","object":"checkpoint","project_id":"proj","identifier":"after_onboarding","created_via":"dashboard","created_at":1767225600000}
		]}`)
	}))
	t.Cleanup(server.Close)

	out, stderr, err := runProjectSetupCommand(t, server.URL, "checkpoints", "list", "--limit", "2", "--cursor", "chkpt_0", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	if gotLimit != "2" || gotCursor != "chkpt_0" {
		t.Errorf("limit=%q starting_after=%q, want 2 and chkpt_0", gotLimit, gotCursor)
	}
	for _, want := range []string{"chkpt_1", "app_open", "after_onboarding", "dashboard"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(stderr, "--cursor chkpt_2") {
		t.Errorf("expected next-page hint on stderr, got:\n%s", stderr)
	}
}

func TestCheckpointsList_JSONReturnsRawPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","next_page":null,"items":[{"id":"chkpt_1","object":"checkpoint","identifier":"app_open","created_at":1}]}`)
	}))
	t.Cleanup(server.Close)

	out, _, err := runProjectSetupCommand(t, server.URL, "checkpoints", "list", "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"schema_version": 1`, `"identifier": "app_open"`} {
		if !strings.Contains(out, want) {
			t.Errorf("json output missing %s:\n%s", want, out)
		}
	}
}

func TestCheckpointsCreate(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/projects/proj/checkpoints" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"chkpt1","object":"checkpoint","identifier":"after_onboarding","created_via":"api"}`)
	}))
	t.Cleanup(server.Close)
	out, _, err := runProjectSetupCommand(t, server.URL, "checkpoints", "create", "--identifier", "after_onboarding", "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != 1 || body["identifier"] != "after_onboarding" {
		t.Errorf("unexpected body: %v", body)
	}
	for _, want := range []string{`"schema_version": 1`, `"id": "chkpt1"`} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q: %s", want, out)
		}
	}
}

func TestCheckpointsCreateRequiresIdentifierBeforeRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	t.Cleanup(server.Close)
	_, _, err := runProjectSetupCommand(t, server.URL, "checkpoints", "create", "--identifier", "   ", "--no-input")
	if err == nil || !strings.Contains(err.Error(), "--identifier is required") {
		t.Fatalf("err=%v", err)
	}
}

// checkpointRulesServer lists rules over two pages, grouped by state as the
// API does, so list order differs from evaluation order (a, b, c).
func checkpointRulesServer(t *testing.T, reordered *[]string) *httptest.Server {
	t.Helper()
	rule := func(id, state, position string) string {
		return `{"id":"` + id + `","rule_type":"checkpoint","state":"` + state + `","display_name":"Rule ` + id + `","checkpoints":[
			{"checkpoint_id":"chkpt_other","position":0},
			{"checkpoint_id":"chkpt1","position":` + position + `,"checkpoint":{"id":"chkpt1","identifier":"app_open"}}]}`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /projects/proj/targeting_rules":
			q := r.URL.Query()
			if q.Get("checkpoint_id") != "chkpt1" || q.Get("expand") != "items.checkpoint" {
				t.Errorf("unexpected query: %s", r.URL.RawQuery)
			}
			if q.Get("starting_after") == "" {
				_, _ = io.WriteString(w, `{"next_page":"/v2/projects/proj/targeting_rules?starting_after=c","items":[`+rule("b", "active", "1")+`,`+rule("c", "active", "2")+`]}`)
				return
			}
			_, _ = io.WriteString(w, `{"next_page":null,"items":[`+rule("a", "inactive", "0")+`]}`)
		case "PUT /projects/proj/checkpoints/chkpt1/rules/order":
			var body struct {
				RuleIDs []string `json:"rule_ids"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			*reordered = body.RuleIDs
			_, _ = io.WriteString(w, `{"object":"checkpoint_rule_order","checkpoint_id":"chkpt1","rule_ids":["c","a","b"]}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestCheckpointsReorder(t *testing.T) {
	var sent []string
	server := checkpointRulesServer(t, &sent)
	args := []string{"checkpoints", "reorder", "chkpt1", "--rule-ids", "c, a,b", "--yes", "--no-input"}

	out, stderr, err := runProjectSetupCommand(t, server.URL, args...)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"c", "a", "b"}; !slices.Equal(sent, want) {
		t.Errorf("sent %v, want %v", sent, want)
	}
	plan := strings.Join(strings.Fields(stderr), " ")
	for _, want := range []string{
		"app_open",
		"Current 1 a · Rule a (inactive) Current 2 b · Rule b (active) Current 3 c · Rule c (active)",
		"New 1 c · Rule c (active) New 2 a · Rule a (inactive) New 3 b · Rule b (active)",
	} {
		if !strings.Contains(plan, want) {
			t.Errorf("plan missing %q:\n%s", want, stderr)
		}
	}
	if !strings.Contains(out, "chkpt1") {
		t.Errorf("unexpected output: %s", out)
	}

	out, _, err = runProjectSetupCommand(t, server.URL, append(args, "--json")...)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Data struct {
			RuleIDs []string `json:"rule_ids"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || !slices.Equal(envelope.Data.RuleIDs, []string{"c", "a", "b"}) {
		t.Errorf("err=%v json=%s", err, out)
	}
}

func TestCheckpointsReorderNamesMismatchedRulesBeforeRequest(t *testing.T) {
	var sent []string
	server := checkpointRulesServer(t, &sent)
	_, _, err := runProjectSetupCommand(t, server.URL, "checkpoints", "reorder", "chkpt1", "--rule-ids", "c,x,c", "--yes", "--no-input")
	if err == nil || !strings.Contains(err.Error(), "missing: a, b; not assigned: x; repeated: c") {
		t.Errorf("err=%v", err)
	}
	if sent != nil {
		t.Errorf("reorder was sent: %v", sent)
	}
}

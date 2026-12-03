package cli_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTargetingListShowsSavedFrequencyCaps(t *testing.T) {
	const capJSON = `[{"max":3,"mode":"period","window_seconds":86400}]`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/projects/proj/targeting_rules" ||
			r.URL.Query().Get("starting_after") != "previous" || r.URL.Query().Get("limit") != "3" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"next_page":"/projects/proj/targeting_rules?starting_after=legacy","items":[`+
			`{"id":"capped","rule_type":"checkpoint","display_name":"Capped","frequency_cap":`+capJSON+`},`+
			`{"id":"uncapped","rule_type":"checkpoint","display_name":"Uncapped","frequency_cap":null},`+
			`{"id":"legacy","rule_type":"legacy","display_name":"Legacy"}]}`)
	}))
	t.Cleanup(server.Close)
	t.Setenv("RC_BASE_URL", server.URL)
	args := []string{"targeting", "list", "--limit", "3", "--cursor", "previous", "--project-id", "proj", "--api-key", "sk_test", "--no-input"}
	out, _, err := runAgentCmd(t, args...)
	if err != nil || !strings.Contains(out, "FREQUENCY CAP") || !strings.Contains(out, "3 per rolling 24h") {
		t.Fatalf("unexpected terminal output: err=%v output=%s", err, out)
	}
	out, _, err = runAgentCmd(t, append(args, "--json")...)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Data struct {
			Items    []map[string]json.RawMessage
			NextPage string `json:"next_page"`
		}
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatal(err)
	}
	items := envelope.Data.Items
	if len(items) != 3 || string(items[0]["id"]) != `"capped"` || string(items[1]["id"]) != `"uncapped"` ||
		string(items[2]["id"]) != `"legacy"` || envelope.Data.NextPage == "" {
		t.Fatalf("lost order or pagination: %s", out)
	}
	var cap bytes.Buffer
	if json.Compact(&cap, items[0]["frequency_cap"]) != nil || cap.String() != capJSON ||
		string(items[1]["frequency_cap"]) != "null" || items[2]["frequency_cap"] != nil {
		t.Fatalf("lost saved, explicit null, or omitted cap: %s", out)
	}
}

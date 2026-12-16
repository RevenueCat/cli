package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExperimentDuplicateAudience(t *testing.T) {
	const (
		base            = `"id":"exp1","display_name":"Original","status":"running","enrollment_percentage":40,"primary_metric":"initial_conversion_rate","variants":[{"key":"a","is_control":true,"offering":{"id":"ofrng_a"}},{"key":"b","is_control":false,"offering":{"id":"ofrng_b"}}]`
		deletedAudience = `"audience_id":null,"pinned_audience":{"object":"pinned_audience","name":"US users","pinned_at":1785000000000,"rules":{"groups":[]}}`
		conditions      = `"audience_id":null,"targeting_conditions":[{"field":"platform","operator":"in","value":["ios"]}]`
		customRules     = `"audience_id":"aud_hidden","audience_rules":{"groups":[]}`
		pinnedRules     = `"audience_rules":{"groups":[]},"pinned_audience":{"object":"pinned_audience","name":null,"pinned_at":1785000000000,"rules":{"groups":[]}}`
	)
	for name, tc := range map[string]struct {
		source  string
		flag    []string
		want    any
		wantErr string
	}{
		"deleted audience stops the copy":     {source: deletedAudience, wantErr: "no longer exists"},
		"custom rules stop the copy":          {source: customRules, wantErr: "custom rules"},
		"started custom rules stop the copy":  {source: `"audience_id":"aud_hidden",` + pinnedRules, wantErr: "custom rules"},
		"deleted custom rules stop the copy":  {source: `"audience_id":null,` + pinnedRules, wantErr: "custom rules"},
		"null rules are not custom rules":     {source: `"audience_id":"aud_source","audience_rules":null`, want: "aud_source"},
		"flag replaces custom rules":          {source: customRules, flag: []string{"--audience-id", "aud_new"}, want: "aud_new"},
		"flag replaces a saved audience":      {source: `"audience_id":"aud_source"`, flag: []string{"--audience-id", "aud_new"}, want: "aud_new"},
		"flag gives an audience to a source":  {source: `"audience_id":null`, flag: []string{"--audience-id", "aud_new"}, want: "aud_new"},
		"flag replaces a deleted audience":    {source: deletedAudience, flag: []string{"--audience-id", "aud_new"}, want: "aud_new"},
		"flag replaces legacy conditions":     {source: conditions, flag: []string{"--audience-id", "aud_new"}, want: "aud_new"},
		"flag value loses its outside spaces": {source: `"audience_id":null`, flag: []string{"--audience-id", " aud_new "}, want: "aud_new"},
	} {
		t.Run(name, func(t *testing.T) {
			var posted map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet {
					_, _ = io.WriteString(w, "{"+base+","+tc.source+"}")
					return
				}
				if err := json.NewDecoder(r.Body).Decode(&posted); err != nil {
					t.Error(err)
				}
				_, _ = io.WriteString(w, `{"id":"exp2","display_name":"Copy of Original","status":"draft"}`)
			}))
			t.Cleanup(srv.Close)
			t.Setenv("RC_BASE_URL", srv.URL)
			args := append([]string{"experiments", "duplicate", "exp1", "--project-id", "proj", "--api-key", "sk_test", "--json", "--no-input"}, tc.flag...)
			_, _, err := runAgentCmd(t, args...)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || posted != nil {
					t.Fatalf("err=%v posted=%#v", err, posted)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if posted["audience_id"] != tc.want {
				t.Fatalf("want audience_id %v: %#v", tc.want, posted)
			}
		})
	}
}

// No project and no credentials: the flag check runs before both.
func TestExperimentDuplicateRejectsBlankAudienceIDFirst(t *testing.T) {
	for _, value := range []string{"", "  "} {
		_, _, err := runAgentCmd(t, "experiments", "duplicate", "exp1", "--audience-id", value, "--json", "--no-input")
		if err == nil || !strings.Contains(err.Error(), "--audience-id cannot be empty") {
			t.Fatalf("value %q: err=%v", value, err)
		}
	}
}

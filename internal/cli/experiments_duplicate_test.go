package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExperimentDuplicateAudienceIDFlagSetsTheCopyAudience(t *testing.T) {
	const base = `"id":"exp1","display_name":"Original","status":"running","enrollment_percentage":40,"primary_metric":"initial_conversion_rate","variants":[{"key":"a","is_control":true,"offering":{"id":"ofrng_a"}},{"key":"b","is_control":false,"offering":{"id":"ofrng_b"}}]`
	for name, audience := range map[string]string{
		"saved audience":                  `"audience_id":"aud_source"`,
		"no audience":                     `"audience_id":null`,
		"legacy conditions":               `"audience_id":null,"targeting_conditions":[{"field":"platform","operator":"in","value":["ios"]}]`,
		"pinned audience that is deleted": `"audience_id":null,"pinned_audience":{"object":"pinned_audience","name":"US users","pinned_at":1785000000000,"rules":{"groups":[]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			var posted map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet {
					_, _ = io.WriteString(w, "{"+base+","+audience+"}")
					return
				}
				if err := json.NewDecoder(r.Body).Decode(&posted); err != nil {
					t.Error(err)
				}
				_, _ = io.WriteString(w, `{"id":"exp2","display_name":"Copy of Original","status":"draft"}`)
			}))
			t.Cleanup(srv.Close)
			t.Setenv("RC_BASE_URL", srv.URL)
			if _, _, err := runAgentCmd(t, "experiments", "duplicate", "exp1", "--audience-id", "aud_new", "--project-id", "proj", "--api-key", "sk_test", "--json", "--no-input"); err != nil {
				t.Fatal(err)
			}
			if posted["audience_id"] != "aud_new" {
				t.Fatalf("want audience_id aud_new: %#v", posted)
			}
		})
	}
}

func TestExperimentDuplicateRejectsEmptyAudienceIDBeforeAnyRequest(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests++
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RC_BASE_URL", srv.URL)
	_, _, err := runAgentCmd(t, "experiments", "duplicate", "exp1", "--audience-id", "", "--project-id", "proj", "--api-key", "sk_test", "--json", "--no-input")
	if err == nil || !strings.Contains(err.Error(), "--audience-id cannot be empty") || requests != 0 {
		t.Fatalf("err=%v requests=%d", err, requests)
	}
}

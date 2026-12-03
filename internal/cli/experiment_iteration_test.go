package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExperimentJSONKeepsIteration(t *testing.T) {
	iteration := `{"object":"experiment_iteration","id":"expiter2","iteration_number":2,"started_at":1785000000000,"ended_at":null,"is_current":true}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/projects/proj/experiments/exp1":
			_, _ = io.WriteString(w, `{"object":"experiment","id":"exp1","display_name":"Test","status":"running","iteration":`+iteration+`,"variants":[]}`)
		case "/projects/proj/experiments/exp1/results":
			_, _ = io.WriteString(w, `{"object":"experiment_results","currency":"USD","sections":[],"statistics":[],"predicted_ltv":null,"iteration":`+iteration+`}`)
		case "/projects/proj/experiments/draft1":
			_, _ = io.WriteString(w, `{"object":"experiment","id":"draft1","display_name":"Draft","status":"draft","iteration":null,"variants":[]}`)
		default:
			t.Errorf("unexpected route: %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RC_BASE_URL", srv.URL)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"experiments", "show", "exp1"}, iteration},
		{[]string{"experiments", "results", "exp1"}, iteration},
		{[]string{"experiments", "show", "draft1"}, "null"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, _, err := runAgentCmd(t, append(tc.args, "--project-id", "proj", "--api-key", "sk_test", "--json", "--no-input")...)
			if err != nil {
				t.Fatal(err)
			}
			var envelope struct {
				Data struct {
					Iteration json.RawMessage `json:"iteration"`
				} `json:"data"`
			}
			if err := json.Unmarshal([]byte(out), &envelope); err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := json.Unmarshal(envelope.Data.Iteration, &got); err != nil {
				t.Fatalf("iteration %q: %v", envelope.Data.Iteration, err)
			}
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatal(err)
			}
			assertExperimentResultJSON(t, want, got)
		})
	}
}

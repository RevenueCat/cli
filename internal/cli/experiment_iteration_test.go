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

func TestExperimentIterationFlagSelectsIteration(t *testing.T) {
	requests := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("expand") != "" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"object":"error","type":"authorization_error","message":"forbidden"}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/results") {
			_, _ = io.WriteString(w, `{"object":"experiment_results","currency":"USD","sections":[],"statistics":[],"predicted_ltv":null}`)
			return
		}
		_, _ = io.WriteString(w, `{"object":"experiment","id":"exp1","display_name":"Test","status":"running","variants":[]}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RC_BASE_URL", srv.URL)

	for _, command := range []string{"show", "results"} {
		if _, _, err := runAgentCmd(t, "experiments", command, "exp1", "--iteration", " expiter1 ", "--project-id", "proj", "--api-key", "sk_test", "--json", "--no-input"); err != nil {
			t.Fatalf("%s: %v", command, err)
		}
	}
	want := []string{
		"/projects/proj/experiments/exp1?expand=offering.paywall&iteration_id=expiter1",
		"/projects/proj/experiments/exp1?iteration_id=expiter1",
		"/projects/proj/experiments/exp1/results?iteration_id=expiter1",
	}
	if strings.Join(requests, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests = %v, want %v", requests, want)
	}
}

func TestExperimentIterationFlagRejectsEmptyValue(t *testing.T) {
	for _, command := range []string{"show", "results"} {
		_, _, err := runCmd(t, "experiments", command, "exp1", "--iteration", " ")
		if err == nil || !strings.Contains(err.Error(), "--iteration cannot be empty") {
			t.Fatalf("%s: expected empty-value error, got %v", command, err)
		}
	}
}

func TestExperimentsListIterationColumn(t *testing.T) {
	variants := `[{"key":"a","is_control":true,"offering":{"id":"ofrng_a"}}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[`+
			`{"id":"exp_draft","display_name":"Draft","status":"draft","iteration":null,"variants":`+variants+`},`+
			`{"id":"exp_new","display_name":"New","status":"running","iteration":{"id":"expiter3","iteration_number":3,"started_at":1785000000000,"ended_at":null,"is_current":true},"variants":`+variants+`},`+
			`{"id":"exp_old","display_name":"Old","status":"stopped","iteration":null,"variants":`+variants+`}],"next_page":null}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RC_BASE_URL", srv.URL)

	out, _, err := runAgentCmd(t, "experiments", "list", "--project-id", "proj", "--api-key", "sk_test", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"exp_draft": {"exp_draft", "Draft", "draft", "ofrng_a"},
		"exp_new":   {"exp_new", "New", "running", "3", "ofrng_a"},
		"exp_old":   {"exp_old", "Old", "stopped", "—", "ofrng_a"},
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || want[fields[0]] == nil {
			continue
		}
		if got := strings.Join(fields, " "); got != strings.Join(want[fields[0]], " ") {
			t.Errorf("row %s = %q, want %q", fields[0], got, strings.Join(want[fields[0]], " "))
		}
		delete(want, fields[0])
	}
	if len(want) > 0 {
		t.Errorf("missing rows %v in:\n%s", want, out)
	}
}

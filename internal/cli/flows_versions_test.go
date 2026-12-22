package cli_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFlowUndoCommandsSendTheirRequest(t *testing.T) {
	for _, tc := range []struct {
		args       []string
		path, body string
	}{
		{[]string{"discard-draft", "wf_1", "--revision", "0", "--yes"}, "/actions/discard_draft", `{"revision":0}`},
		{[]string{"discard-draft", "wf_1", "--yes"}, "/actions/discard_draft", `{}`},
		{[]string{"versions", "restore", "wf_1", "wfv_1", "--revision", "4", "--yes"}, "/versions/wfv_1/actions/restore", `{"revision":4}`},
		{[]string{"versions", "save", "wf_1", "--name", "Before"}, "/versions", `{"name":"Before"}`},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var got string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				got = r.Method + " " + r.URL.Path + " " + string(body)
				_, _ = io.WriteString(w, `{"id":"wf_1","revision":4}`)
			}))
			defer server.Close()
			args := append([]string{"flows"}, tc.args...)
			if _, _, err := runProjectSetupCommand(t, server.URL, append(args, "--no-input", "--json")...); err != nil {
				t.Fatal(err)
			}
			if want := "POST /projects/proj/flows/wf_1" + tc.path + " " + tc.body; got != want {
				t.Fatalf("request = %s, want %s", got, want)
			}
		})
	}
}

func TestFlowUndoStaleRevisionPointsToCurrentDraft(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"object":"error","type":"resource_already_exists","message":"The Flow draft has changed."}`)
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"flows", "discard-draft", "wf_1"},
		{"flows", "versions", "restore", "wf_1", "wfv_1"},
	} {
		_, _, err := runProjectSetupCommand(t, server.URL, append(args, "--revision", "3", "--yes", "--no-input")...)
		var hinted interface{ Hint() string }
		if !errors.As(err, &hinted) || !strings.Contains(hinted.Hint(), "rc flows show wf_1") {
			t.Fatalf("%v: err = %v, want a hint to rc flows show", args, err)
		}
	}
}

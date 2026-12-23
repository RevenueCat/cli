package cli_test

import (
	"errors"
	"fmt"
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

func TestFlowVersionsListType(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		query string
	}{
		{nil, ""},
		{[]string{"--type", "autosave"}, "autosave"},
	} {
		var got []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.Query()["type"]
			_, _ = io.WriteString(w, `{"object":"list","items":[]}`)
		}))
		defer server.Close()
		args := append([]string{"flows", "versions", "list", "wf_1", "--no-input", "--json"}, tc.args...)
		if _, _, err := runProjectSetupCommand(t, server.URL, args...); err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, ",") != tc.query {
			t.Fatalf("%v: type = %q, want %q", tc.args, got, tc.query)
		}
	}
}

func TestFlowVersionsListTable(t *testing.T) {
	// 1797242370000 is 2026-12-14 09:59 UTC.
	autosave := func(id, name, restoredFrom string) string {
		return fmt.Sprintf(`{"id":%q,"type":"autosave","name":%q,"created_at":1797242370000,"saved_by":"Jane","edit_source":"api","saves_count":7,"restored_from":%s}`, id, name, restoredFrom)
	}
	from := func(kind, name string) string {
		return fmt.Sprintf(`{"type":%q,"name":%q,"created_at":1797156000000}`, kind, name)
	}
	for _, tc := range []struct {
		name  string
		item  string
		cells []string
	}{
		{"edit", autosave("wfds1", "Edit", "null"), []string{"wfds1", "Edit", "2026-12-14 09:59 UTC", "Jane", "api"}},
		{"named", autosave("wfds1", "Restored", from("saved", "Before the redesign")), []string{`Restored "Before the redesign"`}},
		{"published", autosave("wfds1", "Restored", from("saved", "Published")), []string{`Restored "Published" from 2026-12-13 10:00 UTC`}},
		{"draft", autosave("wfds1", "Restored", from("autosave", "Edit")), []string{"Restored draft from 2026-12-13 10:00 UTC"}},
		{"unknown", autosave("wfds1", "Restored", "null"), []string{"wfds1", "Restored", "2026-12-14 09:59 UTC"}},
		{"discard", autosave("wfds1", "Discarded changes", "null"), []string{"wfds1", "Discarded changes", "2026-12-14 09:59 UTC"}},
		{"saved", `{"id":"wfv1","type":"saved","name":"Published","created_at":1797242370000,"restored_from":null}`, []string{"wfv1", "Published", "2026-12-14 09:59 UTC"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"object":"list","items":[`+tc.item+`]}`)
			}))
			defer server.Close()
			out, _, err := runProjectSetupCommand(t, server.URL, "flows", "versions", "list", "wf_1", "--no-input")
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.cells {
				if !strings.Contains(out, want) {
					t.Fatalf("missing %q:\n%s", want, out)
				}
			}
			if strings.Contains(out, "SAVES") || (tc.name == "saved" && strings.Contains(out, "SOURCE")) {
				t.Fatalf("unexpected column:\n%s", out)
			}
		})
	}
}

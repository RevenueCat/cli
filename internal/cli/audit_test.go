package cli_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuditFiltersAndResume(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/projects/proj/audit_logs" || q.Get("start_date") != "2026-12-01" || q.Get("end_date") != "2026-12-16" || len(q) > 4 {
			t.Errorf("unexpected request %s", r.URL)
		}
		switch q.Get("starting_after") {
		case "":
			io.WriteString(w, `{"items":[{"id":"a","actor_type":"system","action_type":"project_updated"},{"id":"b","actor_type":"user","action_type":"api_key_created"}],"next_page":"/projects/proj/audit_logs?starting_after=b"}`)
		case "b":
			io.WriteString(w, `{"url":"/projects/proj/audit_logs","items":[{"id":"c","actor_type":"user","action_type":"project_updated"},{"id":"d","actor_type":"api_key","action_type":"project_created"}]}`)
		case "c":
			io.WriteString(w, `{"items":[{"id":"d","actor_type":"api_key","action_type":"project_created"}]}`)
		default:
			t.Errorf("unexpected cursor %s", q.Get("starting_after"))
		}
	}))
	defer srv.Close()
	args := []string{"audit", "--actor", "user", "--actor", "api_key", "--action", "project_updated", "--action", "project_created", "--start-date", "2026-12-01", "--end-date", "2026-12-16", "--limit", "1"}
	out, _, err := runProjectSetupCommand(t, srv.URL, append(args, "--json")...)
	var page struct {
		Data       struct{ Items []struct{ ID string } }
		Pagination struct {
			Next string `json:"next_cursor"`
		}
	}
	if err != nil || json.Unmarshal([]byte(out), &page) != nil || len(page.Data.Items) != 1 || page.Data.Items[0].ID != "c" || page.Pagination.Next != "c" {
		t.Fatalf("first match: %s, %v", out, err)
	}
	out, _, err = runProjectSetupCommand(t, srv.URL, append(args, "--cursor", page.Pagination.Next)...)
	if err != nil || !strings.Contains(out, "project_created") || strings.Contains(out, "project_updated") {
		t.Fatalf("resume: %s, %v", out, err)
	}
}

func TestAuditFilterBoundsSparseSearch(t *testing.T) {
	items := strings.TrimSuffix(strings.Repeat(`{"actor_type":"system"},`, 100), ",")
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls > 10 {
			t.Error("exceeded scan budget")
			w.WriteHeader(400)
			return
		}
		fmt.Fprintf(w, `{"items":[%s],"next_page":"/audit_logs?starting_after=log%d"}`, items, calls)
	}))
	defer srv.Close()
	out, _, err := runProjectSetupCommand(t, srv.URL, "audit", "--actor", "user", "--json")
	if err != nil || calls != 10 || !strings.Contains(out, "log10") || strings.Contains(out, "system") {
		t.Fatalf("sparse results: %s, %v", out, err)
	}
}

func TestAuditInvalidFilter(t *testing.T) {
	for _, args := range [][]string{{"--actor", "typo"}, {"--action", " "}} {
		_, _, err := runProjectSetupCommand(t, "http://127.0.0.1:1", "audit", args[0], args[1])
		if err == nil || !strings.Contains(err.Error(), args[0]) {
			t.Fatalf("expected validation for %v, got %v", args, err)
		}
	}
}

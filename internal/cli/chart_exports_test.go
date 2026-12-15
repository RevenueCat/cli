package cli_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
)

const chartExportID = "318d3ff3-a327-4ecf-ad3e-ae331383bf68"

func TestChartsExport(t *testing.T) {
	const config = `{"filters":[{"name":"store","values":["app_store"]}],"start_date":"2026-01-01"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != config || r.URL.Path != "/projects/proj/charts/ad_revenue/subscriber_list_exports" {
			t.Errorf("unexpected request %s %s", r.URL, body)
		}
		fmt.Fprintf(w, `{"id":"%s","status":"pending","download_url":"private-link"}`, chartExportID)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "export.json")
	for _, body := range []string{`null`, `{"filters":[{"name":"store"}]}`, `{"typo":true}`, config} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		out, stderr, err := runProjectSetupCommand(t, srv.URL, "charts", "export", "ad_revenue", "--config", path, "--yes", "--json")
		if body != config {
			if cli.ExitCodeFor(err) != 2 {
				t.Errorf("want usage error for %s, got %v", body, err)
			}
			continue
		}
		if err != nil || stderr != "" || !strings.Contains(out, chartExportID) || strings.Contains(out, "private-link") {
			t.Errorf("export: %s %s %v", out, stderr, err)
		}
	}
}

func TestChartsExportStatus(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		status string
		show   bool
	}{
		{"human", nil, "succeeded", false},
		{"json", []string{"--json"}, "succeeded", false},
		{"explicit link", []string{"--show-url", "--json"}, "succeeded", true},
		{"running", nil, "running", false},
		{"failed", []string{"--wait", "5s"}, "failed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"id":"%s","status":"%s","download_url":"private-link"}`, chartExportID, tc.status)
			}))
			defer srv.Close()
			out, stderr, err := runProjectSetupCommand(t, srv.URL, append([]string{"charts", "export-status", "revenue", chartExportID}, tc.args...)...)
			if err != nil || !strings.Contains(out, tc.status) || strings.Contains(out+stderr, "private-link") != tc.show {
				t.Fatalf("status: %s %s %v", out, stderr, err)
			}
		})
	}
}

func TestChartsExportWait(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			fmt.Fprint(w, `{"status":"running"}`)
			return
		}
		fmt.Fprint(w, `{"status":"succeeded"}`)
	}))
	defer srv.Close()
	status := func(wait string) (string, error) {
		out, _, err := runProjectSetupCommand(t, srv.URL, "charts", "export-status", "revenue", chartExportID, "--wait", wait)
		return out, err
	}
	if _, err := status("100ms"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait: %v", err)
	}
	for _, wait := range []string{"1s", "15s"} {
		calls.Store(1)
		if out, err := status(wait); err != nil || !strings.Contains(out, "succeeded") || calls.Load() != 3 {
			t.Fatalf("poll %s: %s %v", wait, out, err)
		}
	}
}

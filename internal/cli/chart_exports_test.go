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
	"time"

	"github.com/revenuecat/cli/internal/cli"
)

const chartExportID = "318d3ff3-a327-4ecf-ad3e-ae331383bf68"

func TestChartExportProjectKeyRecipient(t *testing.T) {
	_, _, err := runProjectSetupCommand(t, "http://127.0.0.1:1", "charts", "export", "revenue", "--no-input")
	if err == nil || strings.Contains(err.Error(), "authenticated developer") || !strings.Contains(err.Error(), "project owner") {
		t.Fatalf("missing email recipient in confirmation: %v", err)
	}
}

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
	for _, tc := range []struct {
		wait        string
		latency     time.Duration
		status      string
		wantTimeout bool
	}{
		{"100ms", 0, "running", true},
		{"200ms", 400 * time.Millisecond, "succeeded", true},
		{"1s", 350 * time.Millisecond, "succeeded", false},
		{"15s", 0, "succeeded", false},
	} {
		t.Run(tc.wait, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					fmt.Fprint(w, `{"status":"running"}`)
					return
				}
				select {
				case <-r.Context().Done():
					return
				case <-time.After(tc.latency):
					fmt.Fprintf(w, `{"status":%q}`, tc.status)
				}
			}))
			defer srv.Close()
			out, _, err := runProjectSetupCommand(t, srv.URL, "charts", "export-status", "revenue", chartExportID, "--wait", tc.wait)
			if tc.wantTimeout {
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("wait: %v", err)
				}
				return
			}
			if err != nil || !strings.Contains(out, "succeeded") || calls.Load() != 2 {
				t.Fatalf("poll: %s %v (%d calls)", out, err, calls.Load())
			}
		})
	}
}

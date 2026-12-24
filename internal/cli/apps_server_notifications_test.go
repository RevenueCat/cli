package cli_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsServerNotifications(t *testing.T) {
	const path = "/projects/proj/apps/app_1/actions/configure_app_store_server_notifications"
	for _, tc := range []struct {
		name, flags string
		conflict    bool
		body        string
		wantErr     string
	}{
		{"set", "--environment sandbox", false, `{"environment":"sandbox","overwrite":false}`, ""},
		{"overwrite", "--environment production --overwrite --yes", false, `{"environment":"production","overwrite":true}`, ""},
		{"conflict", "--environment production", true, `{"environment":"production","overwrite":false}`, "another URL"},
		{"no environment", "", false, "", `required flag(s) "environment" not set`},
		{"bad environment", "--environment staging", false, "", "--environment must be sandbox or production"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != path {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
				b, _ := io.ReadAll(r.Body)
				sent += strings.TrimSpace(string(b))
				w.Header().Set("Content-Type", "application/json")
				if tc.conflict {
					w.WriteHeader(http.StatusConflict)
					_, _ = io.WriteString(w, `{"object":"error","type":"invalid_request","param":"overwrite","message":"another URL"}`)
					return
				}
				_, _ = io.WriteString(w, `{"object":"app_store_server_notifications_configuration","app_id":"app_1","environment":"sandbox","status":"updated"}`)
			}))
			defer srv.Close()
			out, _, err := runProjectSetupCommand(t, srv.URL, strings.Fields("apps server-notifications app_1 --no-input --json "+tc.flags)...)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("got %v, want %q", err, tc.wantErr)
			}
			var hinted interface{ Hint() string }
			if tc.conflict && (!errors.As(err, &hinted) || !strings.Contains(hinted.Hint(), "--overwrite")) {
				t.Fatalf("got %v, want a hint to --overwrite", err)
			}
			if sent != tc.body {
				t.Fatalf("sent %s, want %s", sent, tc.body)
			}
			if tc.wantErr == "" && !strings.Contains(out, `"status": "updated"`) {
				t.Fatalf("output %s", out)
			}
		})
	}
}

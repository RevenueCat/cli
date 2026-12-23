package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestAppsServerNotifications(t *testing.T) {
	const path = "/projects/proj/apps/app_1/actions/configure_app_store_server_notifications"
	for _, tc := range []struct {
		name, flags string
		conflict    string
		bodies      []string
		wantErr     string
	}{
		{"both by default", "", "", []string{`{"environment":"production","overwrite":false}`, `{"environment":"sandbox","overwrite":false}`}, ""},
		{"one environment", "--environment sandbox", "", []string{`{"environment":"sandbox","overwrite":false}`}, ""},
		{"overwrite", "--environment production --overwrite --yes", "", []string{`{"environment":"production","overwrite":true}`}, ""},
		{"stops at a conflict", "", "production", []string{`{"environment":"production","overwrite":false}`}, "another URL"},
		{"bad environment", "--environment staging", "", nil, "--environment must be sandbox or production"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bodies []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != path {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
				b, _ := io.ReadAll(r.Body)
				bodies = append(bodies, strings.TrimSpace(string(b)))
				var in struct{ Environment string }
				_ = json.Unmarshal(b, &in)
				w.Header().Set("Content-Type", "application/json")
				if in.Environment == tc.conflict {
					w.WriteHeader(http.StatusConflict)
					_, _ = io.WriteString(w, `{"object":"error","type":"resource_already_exists","message":"another URL"}`)
					return
				}
				_, _ = io.WriteString(w, `{"object":"app_store_server_notifications_configuration","app_id":"app_1","environment":"`+in.Environment+`","status":"updated"}`)
			}))
			defer srv.Close()
			out, _, err := runProjectSetupCommand(t, srv.URL, strings.Fields("apps server-notifications app_1 --no-input --json "+tc.flags)...)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("got %v, want %q", err, tc.wantErr)
			}
			if !reflect.DeepEqual(bodies, tc.bodies) {
				t.Fatalf("sent %v, want %v", bodies, tc.bodies)
			}
			if tc.wantErr == "" && strings.Count(out, `"status": "updated"`) != len(tc.bodies) {
				t.Fatalf("output %s", out)
			}
		})
	}
}

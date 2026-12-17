package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebhookActions(t *testing.T) {
	const event = "1d075904-4656-4f45-a733-f3563c583841"
	const base = "/projects/proj/integrations/wh_1"
	for _, tc := range []struct {
		name       string
		args       []string
		path       string
		code       int
		body, want string
		failed     bool
	}{
		{"test", []string{"test", "wh_1"}, "/actions/test", 200, `{"successful":true,"response_code":204}`, "204", false},
		{"rejected", []string{"test", "wh_1"}, "/actions/test", 200, `{"successful":false,"response_code":503}`, "503", true},
		{"timeout", []string{"test", "wh_1"}, "/actions/test", 200, `{"successful":false,"response_code":null,"connection_error":"Check the configured URL."}`, "Check the configured URL.", true},
		{"retry", []string{"retry", "wh_1", event}, "/event_deliveries/" + event + "/actions/retry", 202, `{"event_id":"` + event + `"}`, event, false},
		{"invalid", []string{"retry", "wh_1", "bad"}, "", 0, "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.path == "" || r.Method != "POST" || r.URL.Path != base+tc.path {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
					return
				}
				w.WriteHeader(tc.code)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			args := append([]string{"webhooks", "--yes", "--no-input"}, tc.args...)
			out, stderr, err := runProjectSetupCommand(t, srv.URL, args...)
			if (err != nil) != tc.failed || !strings.Contains(out, tc.want) {
				t.Fatalf("out=%q stderr=%q err=%v", out, stderr, err)
			}
		})
	}
}

func TestWebhookDiagnostics(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"successful":false,"response_code":400,"request_body":{"event":{"type":"TEST","id":"1d075904-4656-4f45-a733-f3563c583841"}},"response_headers":{"X-Request-ID":"trace-123","Content-Type":"application/json"},"response_body":"Missing product ID"}`)
	}))
	defer srv.Close()
	for _, flags := range [][]string{nil, {"--json"}} {
		args := append([]string{"webhooks", "test", "wh_1", "--yes", "--no-input"}, flags...)
		out, stderr, err := runProjectSetupCommand(t, srv.URL, args...)
		if err == nil {
			t.Fatal("expected failed delivery")
		}
		for _, want := range []string{"TEST", "trace-123", "Missing product ID", "400"} {
			if !strings.Contains(out, want) {
				t.Fatalf("missing %q in %s, stderr=%q", want, out, stderr)
			}
		}
	}
}

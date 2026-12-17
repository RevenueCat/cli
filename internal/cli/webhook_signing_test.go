package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWebhookSigning(t *testing.T) {
	const secret = "one-time-secret"
	const endpoint = "/projects/proj/integrations/wh_1/secrets/signing_secret"
	mutations := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutations++
		switch r.Method + " " + r.URL.Path {
		case "POST " + endpoint + "/actions/rotate":
			io.WriteString(w, `{"value":"`+secret+`"}`)
		case "DELETE " + endpoint:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "secret")
	run := func(action string, args ...string) (string, error) {
		t.Helper()
		out, stderr, err := runProjectSetupCommand(t, srv.URL, append([]string{"webhooks", "signing", action, "wh_1", "--no-input"}, args...)...)
		if strings.Contains(out+stderr, secret) || (err != nil && strings.Contains(err.Error(), secret)) {
			t.Fatal("secret in command output")
		}
		return out, err
	}
	for _, args := range [][]string{{"--secret-out", path}, {"--yes"}, {"--secret-out", "-", "--yes"}} {
		if _, err := run("rotate", args...); err == nil || mutations != 0 {
			t.Fatalf("expected refusal before rotation: %v", err)
		}
	}
	out, err := run("rotate", "--secret-out", path, "--json", "--yes")
	if runtime.GOOS == "windows" {
		if err == nil || mutations != 0 {
			t.Fatal("rotation must fail before sending when file privacy cannot be verified")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("reserved file was not removed")
		}
		return
	}
	if err != nil || !strings.Contains(out, "secret_file") || mutations != 1 {
		t.Fatalf("rotate: %v %s", err, out)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("expected private file: %v", err)
	}
	if _, err := run("rotate", "--secret-out", path, "--yes"); err == nil || mutations != 1 {
		t.Fatal("existing destination must prevent rotation")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != secret {
		t.Fatal("unexpected secret file contents")
	}
	if _, err := run("disable", "--yes"); err != nil || mutations != 2 {
		t.Fatalf("disable: %v", err)
	}
}

func TestWebhookRotationFailureRemovesReservedFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "secret")
	_, _, err := runProjectSetupCommand(t, srv.URL, "webhooks", "signing", "rotate", "wh_1", "--secret-out", path, "--yes")
	if err == nil {
		t.Fatal("expected rotation to fail")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("unexpected reserved file: %v", err)
	}
}

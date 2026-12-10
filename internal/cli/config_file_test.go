package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestReadJSONConfigForRequest(t *testing.T) {
	write := func(t *testing.T, body string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	t.Run("valid config decodes", func(t *testing.T) {
		var body api.UpdateProjectCustomerCenterRequest
		if err := readJSONConfigForRequest(write(t, `{"support":{"email":""}}`), &body, 1<<20); err != nil {
			t.Fatal(err)
		}
		if body.Support == nil || body.Support.Email != "" {
			t.Fatalf("support not decoded: %+v", body.Support)
		}
	})

	// Without the check, this decodes to Support{Email: ""} and sends "email": "".
	t.Run("missing required key fails before decoding", func(t *testing.T) {
		var body api.UpdateProjectCustomerCenterRequest
		err := readJSONConfigForRequest(write(t, `{"support":{"should_warn_customer_to_update":true}}`), &body, 1<<20)
		if err == nil || !strings.Contains(err.Error(), "/support: missing property 'email'") {
			t.Fatalf("want missing email error, got %v", err)
		}
		if body.Support != nil {
			t.Fatalf("body was decoded despite the error: %+v", body.Support)
		}
	})

	t.Run("unknown key is still rejected", func(t *testing.T) {
		var body api.UpdateProjectCustomerCenterRequest
		err := readJSONConfigForRequest(write(t, `{"suport":{"email":"a@b.c"}}`), &body, 1<<20)
		if err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Fatalf("want unknown field error, got %v", err)
		}
	})
}

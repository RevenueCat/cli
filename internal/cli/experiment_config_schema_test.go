package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestReadJSONConfigForSchema(t *testing.T) {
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
		path := write(t, `{"support":{"email":"help@example.com"}}`)
		if err := readJSONConfigForSchema(path, &body, 1<<20, "UpdateProjectCustomerCenterRequest"); err != nil {
			t.Fatal(err)
		}
		if body.Support == nil || body.Support.Email != "help@example.com" {
			t.Fatalf("support not decoded: %+v", body.Support)
		}
	})

	// Without the check, this decodes to Support{Email: ""} and sends "email": "".
	t.Run("missing required key fails before decoding", func(t *testing.T) {
		var body api.UpdateProjectCustomerCenterRequest
		path := write(t, `{"support":{"should_warn_customer_to_update":true}}`)
		err := readJSONConfigForSchema(path, &body, 1<<20, "UpdateProjectCustomerCenterRequest")
		if err == nil || !strings.Contains(err.Error(), "/support: missing property 'email'") {
			t.Fatalf("want missing email error, got %v", err)
		}
		if body.Support != nil {
			t.Fatalf("body was decoded despite the error: %+v", body.Support)
		}
	})
}

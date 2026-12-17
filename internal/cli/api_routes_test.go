package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// A read and a write can have the same Go signature. Verify what the service
// actually sends against the synced contract, independently of the generator.
func TestBoundCommandRoutes(t *testing.T) {
	data, err := os.ReadFile("../../docs/specs/openapi-cli.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			ID string `yaml:"operationId"`
		}
	}
	if err := yaml.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	routes := map[string]string{}
	for path, methods := range spec.Paths {
		for verb, op := range methods {
			routes[op.ID] = strings.ToUpper(verb) + " " + path
		}
	}
	bound := boundOperationIDs(t)
	var visit func(*cobra.Command)
	visit = func(c *cobra.Command) {
		for _, child := range c.Commands() {
			visit(child)
		}
		id := c.Annotations[operationAnnotation]
		if !bound[id] {
			return
		}
		t.Run(id, func(t *testing.T) {
			args := strings.Fields(strings.TrimPrefix(c.CommandPath(), "rc "))
			want := strings.ReplaceAll(routes[id], "{project_id}", "proj")
			for _, part := range strings.Split(want, "/") {
				if !strings.HasPrefix(part, "{") {
					continue
				}
				value := strings.Trim(part, "{}")
				if value == "operation_id" {
					value = "00000000-0000-4000-8000-000000000001"
				}
				args = append(args, value)
				want = strings.ReplaceAll(want, part, value)
			}
			if c.Flags().Lookup("start-date") != nil && c.Flags().Lookup("description") != nil {
				args = append(args, "--start-date", "2026-01-02", "--description", "Launch")
			}
			var requests []string
			var mu sync.Mutex
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				requests = append(requests, r.Method+" "+r.URL.Path)
				mu.Unlock()
				_, _ = io.WriteString(w, `{"items":[],"id":"item"}`)
			}))
			defer srv.Close()
			t.Setenv("RC_BASE_URL", srv.URL)
			t.Setenv("RC_CONFIG_DIR", t.TempDir())
			root := NewRootCmd("test")
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			root.SetArgs(append(args, "--api-key", "sk_test", "--project-id", "proj", "--json", "--no-input", "--yes"))
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			expected := []string{want}
			// The entitlement confirmation checks for ad rewards before deleting.
			if id == "delete-entitlement" {
				preflight := strings.ReplaceAll(routes["list-entitlement-ad-rewards"], "{project_id}", "proj")
				expected = []string{preflight, want}
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(requests, expected) {
				t.Errorf("got %v, want %v", requests, expected)
			}
		})
	}
	visit(NewRootCmd("test"))
}

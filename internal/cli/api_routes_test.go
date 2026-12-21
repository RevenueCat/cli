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
	"github.com/spf13/pflag"
	"gopkg.in/yaml.v3"
)

type routeBody struct {
	Required   []string
	Properties map[string]struct {
		Format string
		Enum   []string
		Items  struct{ Enum []string }
	}
}

// Supply only the inputs needed to reach the HTTP boundary. The route test
// should also work for a newly bound write with no command-specific fixture.
func (body routeBody) flags(cmd *cobra.Command) []string {
	renamed := map[string]string{}
	cmd.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) {
		if field := f.Annotations[apiFieldAnnotation]; len(field) > 0 {
			renamed[field[0]] = f.Name
		}
	})
	var args []string
	for _, name := range body.Required {
		field := body.Properties[name]
		value := "1" // accepted by string, numeric and boolean flags
		switch {
		case field.Format == "date":
			value = "2026-01-02"
		case len(field.Enum) > 0:
			value = field.Enum[0]
		case len(field.Items.Enum) > 0:
			value = field.Items.Enum[0]
		}
		key := flagName(name)
		if override := renamed[name]; override != "" {
			key = override
		}
		args = append(args, "--"+key+"="+value)
	}
	return args
}

type routeParameter struct {
	Ref      string `yaml:"$ref"`
	In, Name string
	Schema   struct{ Format string }
}

func pathValues(params []routeParameter, components map[string]routeParameter) map[string]string {
	values := make(map[string]string)
	for _, p := range params {
		for depth := 0; p.Ref != "" && depth < len(components); depth++ {
			p = components[strings.TrimPrefix(p.Ref, "#/components/parameters/")]
		}
		if p.In != "path" {
			continue
		}
		value := p.Name
		if p.Schema.Format == "uuid" {
			value = "00000000-0000-4000-8000-000000000001"
		}
		values[p.Name] = value
	}
	return values
}

func TestRouteParameterFormats(t *testing.T) {
	plan := routeParameter{In: "path", Name: "plan_id"}
	plan.Schema.Format = "uuid"
	got := pathValues([]routeParameter{
		{Ref: "#/components/parameters/Plan"},
		{In: "path", Name: "operation_id"},
	}, map[string]routeParameter{"Plan": plan})
	if got["operation_id"] != "operation_id" || got["plan_id"] != "00000000-0000-4000-8000-000000000001" {
		t.Fatal(got)
	}
}

// A read and a write can have the same Go signature. Verify what the service
// actually sends against the synced contract, independently of the generator.
func TestBoundCommandRoutes(t *testing.T) {
	data, err := os.ReadFile("../../docs/specs/openapi-cli.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			ID         string `yaml:"operationId"`
			Parameters []routeParameter
			Body       struct {
				Content map[string]struct {
					Schema struct {
						Ref string `yaml:"$ref"`
					}
				}
			} `yaml:"requestBody"`
		}
		Components struct {
			Schemas    map[string]routeBody
			Parameters map[string]routeParameter
		}
	}
	if err := yaml.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	routes := map[string]string{}
	bodies := map[string]routeBody{}
	values := map[string]map[string]string{}
	for path, methods := range spec.Paths {
		for verb, op := range methods {
			values[op.ID] = pathValues(op.Parameters, spec.Components.Parameters)
			routes[op.ID] = strings.ToUpper(verb) + " " + path
			ref := op.Body.Content["application/json"].Schema.Ref
			bodies[op.ID] = spec.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")]
		}
	}
	var visit func(*cobra.Command)
	visit = func(c *cobra.Command) {
		for _, child := range c.Commands() {
			visit(child)
		}
		id := c.Annotations[operationAnnotation]
		if id == "" {
			return
		}
		t.Run(id, func(t *testing.T) {
			args := strings.Fields(strings.TrimPrefix(c.CommandPath(), "rc "))
			want := strings.ReplaceAll(routes[id], "{project_id}", "proj")
			for _, part := range strings.Split(want, "/") {
				if !strings.HasPrefix(part, "{") {
					continue
				}
				value := values[id][strings.Trim(part, "{}")]
				if value == "" {
					t.Fatalf("missing path parameter %s for %s", part, id)
				}
				args = append(args, value)
				want = strings.ReplaceAll(want, part, value)
			}
			args = append(args, bodies[id].flags(c)...)
			var requests []string
			var mu sync.Mutex
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				requests = append(requests, r.Method+" "+r.URL.Path)
				mu.Unlock()
				// Check routing independently of the response type (object, array, etc.).
				w.WriteHeader(http.StatusNoContent)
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

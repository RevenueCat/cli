package api_test

import (
	"os"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/revenuecat/cli/internal/api"
)

func TestValidChartNamesMatchSpec(t *testing.T) {
	raw, err := os.ReadFile("../../docs/specs/openapi-cli.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name   string
				Schema struct{ Enum []string }
			}
		}
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, p := range spec.Paths["/projects/{project_id}/charts/{chart_name}"]["get"].Parameters {
		if p.Name == "chart_name" {
			want = p.Schema.Enum
		}
	}
	slices.Sort(want)
	if !slices.Equal(api.ValidChartNames, want) {
		t.Errorf("api.ValidChartNames is out of date with the spec. Want:\n%q", want)
	}
}

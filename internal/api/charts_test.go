package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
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

func TestChartAnnotations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/projects/proj/annotations" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"items":[{"id":"ann_x","start_date":"2026-01-01","end_date":null},{"id":"ann_y","start_date":"2026-01-02","end_date":"2026-01-03"}]}`)
	}))
	defer srv.Close()
	c := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	page, err := c.Charts.Annotations(t.Context(), "proj", api.ListOptions{}, api.ListChartAnnotationsParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].EndDate != nil || page.Items[1].EndDate == nil || page.Items[1].EndDate.String() != "2026-01-03" {
		t.Fatalf("annotations = %+v", page.Items)
	}
}

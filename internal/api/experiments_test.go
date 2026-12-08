package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestExperimentLifecycleRoutes(t *testing.T) {
	requests := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/projects/proj/experiments" {
			var body struct {
				api.CreateExperimentRequest
				PrimaryMetric json.RawMessage `json:"primary_metric"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.OfferingAId != "ofrng_a" || body.OfferingBId != "ofrng_b" || body.EnrollmentPercentage != 50 {
				t.Fatalf("unexpected create request: %+v", body)
			}
			if body.PrimaryMetric != nil || string(body.Placements) != "null" || body.ExperimentDurationSettings != nil {
				t.Errorf("unexpected optional create fields: primary_metric=%s placements=%s experiment_duration_settings=%s", body.PrimaryMetric, body.Placements, body.ExperimentDurationSettings)
			}
		}
		if r.Method == http.MethodDelete {
			fmt.Fprint(w, `{"object":"deleted_object","id":"exp1"}`)
			return
		}
		fmt.Fprint(w, `{"object":"experiment","id":"exp1","display_name":"Test","status":"draft","created_at":1,"updated_at":2}`)
	}))
	t.Cleanup(srv.Close)
	client := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	ctx := context.Background()
	_, err := client.Experiments.Create(ctx, "proj", api.CreateExperimentRequest{
		DisplayName: "Test", OfferingAId: "ofrng_a", OfferingBId: "ofrng_b", EnrollmentPercentage: 50,
		Placements: json.RawMessage(`null`),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Experiments.Update(ctx, "proj", "exp1", api.ExperimentUpdate{"notes": json.RawMessage(`"reviewed"`)})
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []func(context.Context, string, string) (*api.Experiment, error){client.Experiments.Start, client.Experiments.Pause, client.Experiments.Resume, client.Experiments.Stop} {
		if _, err := action(ctx, "proj", "exp1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.Experiments.Delete(ctx, "proj", "exp1"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"POST /projects/proj/experiments",
		"POST /projects/proj/experiments/exp1",
		"POST /projects/proj/experiments/exp1/actions/start",
		"POST /projects/proj/experiments/exp1/actions/pause",
		"POST /projects/proj/experiments/exp1/actions/resume",
		"POST /projects/proj/experiments/exp1/actions/stop",
		"DELETE /projects/proj/experiments/exp1",
	}
	if fmt.Sprint(requests) != fmt.Sprint(want) {
		t.Fatalf("requests = %v, want %v", requests, want)
	}
}

func TestExperimentsReadRoutesAndFilters(t *testing.T) {
	requests := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/projects/proj/experiments":
			fmt.Fprint(w, `{"object":"list","items":[{"object":"experiment","id":"exp1","display_name":"Onboarding","status":"running","created_at":1,"updated_at":2,"variants":[{"key":"a","is_control":true,"offering":{"id":"ofrng_a"}},{"key":"b","is_control":false,"offering":{"id":"ofrng_b"}}]}],"next_page":null,"url":"/projects/proj/experiments"}`)
		case "/projects/proj/experiments/exp1":
			fmt.Fprint(w, `{"object":"experiment","id":"exp1","display_name":"Onboarding","status":"running","created_at":1,"updated_at":2}`)
		case "/projects/proj/experiments/exp1/results":
			fmt.Fprint(w, `{"object":"experiment_results","currency":"EUR","sections":[],"statistics":[],"predicted_ltv":null}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	client := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	ctx := context.Background()
	page, err := client.Experiments.List(ctx, "proj", api.ListExperimentsOptions{Status: "running", ListOptions: api.ListOptions{Limit: 5, StartingAfter: "exp0"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || len(page.Items[0].Variants) != 2 || page.Items[0].Variants[1].Offering.ID != "ofrng_b" {
		t.Fatalf("unexpected page: %+v", page)
	}
	if _, err := client.Experiments.Get(ctx, "proj", "exp1", api.ExperimentGetOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Experiments.Get(ctx, "proj", "exp1", api.ExperimentGetOptions{ExpandPaywalls: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Experiments.Get(ctx, "proj", "exp1", api.ExperimentGetOptions{IterationID: "expiter1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Experiments.Get(ctx, "proj", "exp1", api.ExperimentGetOptions{IterationID: "expiter1", ExpandPaywalls: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Experiments.Results(ctx, "proj", "exp1", api.ExperimentResultsOptions{IterationID: "expiter1"}); err != nil {
		t.Fatal(err)
	}
	results, err := client.Experiments.Results(ctx, "proj", "exp1", api.ExperimentResultsOptions{Platform: "ios", Country: "US", ExposureStatus: "exposed", Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	if results.Currency != "EUR" {
		t.Fatalf("currency = %q", results.Currency)
	}
	want := []string{
		"GET /projects/proj/experiments?limit=5&starting_after=exp0&status=running",
		"GET /projects/proj/experiments/exp1",
		"GET /projects/proj/experiments/exp1?expand=offering.paywall",
		"GET /projects/proj/experiments/exp1?iteration_id=expiter1",
		"GET /projects/proj/experiments/exp1?expand=offering.paywall&iteration_id=expiter1",
		"GET /projects/proj/experiments/exp1/results?iteration_id=expiter1",
		"GET /projects/proj/experiments/exp1/results?country=US&currency=EUR&exposure_status=exposed&platform=ios",
	}
	if fmt.Sprint(requests) != fmt.Sprint(want) {
		t.Fatalf("requests = %v, want %v", requests, want)
	}
}

func TestExperimentResultsPreservesControlVariant(t *testing.T) {
	for _, control := range []string{"", "a", "b", "c", "d", "e", "F"} {
		t.Run("control="+control, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if control == "" {
					fmt.Fprint(w, `{"currency":"USD"}`)
					return
				}
				fmt.Fprintf(w, `{"currency":"USD","control_variant":%q}`, control)
			}))
			t.Cleanup(srv.Close)
			client := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
			results, err := client.Experiments.Results(context.Background(), "proj", "exp1", api.ExperimentResultsOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if results.ControlVariant != control {
				t.Fatalf("control_variant = %q, want %q", results.ControlVariant, control)
			}
		})
	}
}

func TestExperimentResultsKeepsPrecisionAndRawStatistics(t *testing.T) {
	const interval = `{"lower":0.123456789012345,"future_field":[true,null]}`
	const statistic = `{"variant":"a","chance_to_win":null,"future_field":{"sample_size":42}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"sections":[{"values":[{"value":0.123456789012345,"change":null,"credible_interval":%s}]}],"statistics":[{"variants":[%s]}]}`, interval, statistic)
	}))
	t.Cleanup(srv.Close)
	client := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	results, err := client.Experiments.Results(context.Background(), "proj", "exp1", api.ExperimentResultsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	value := results.Sections[0].Values[0]
	if value.Value == nil || *value.Value != 0.123456789012345 || value.Change != nil || string(value.CredibleInterval) != interval {
		t.Errorf("unexpected result value: %+v", value)
	}
	if got := string(results.Statistics[0].Variants[0]); got != statistic {
		t.Errorf("statistic = %s, want %s", got, statistic)
	}
}

func TestPinnedAudienceParsedRules(t *testing.T) {
	for _, tc := range []struct {
		rules  string
		groups int
		ok     bool
	}{
		{`{"groups":[{"conditions":[{"field":"country","operator":"isAnyOf","value":"US"}]}]}`, 1, true},
		{`{"groups":[]}`, 0, true},
		{`{"groups":[{"conditions":[]}]}`, 1, true},
		{`{"groups":[{}]}`, 0, false},
		{`{"groups":[{"conditions":null}]}`, 0, false},
		{`{}`, 0, false},
		{`null`, 0, false},
		{`"not rules"`, 0, false},
		{``, 0, false},
	} {
		audience := api.PinnedAudience{Rules: json.RawMessage(tc.rules)}
		rules, ok := audience.ParsedRules()
		if ok != tc.ok || len(rules.Groups) != tc.groups {
			t.Errorf("ParsedRules(%s) = %d groups, %v; want %d groups, %v", tc.rules, len(rules.Groups), ok, tc.groups, tc.ok)
		}
	}
}

package cli

import (
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestExperimentAudienceChangeLabel(t *testing.T) {
	named := func(name string) *api.ExperimentPinnedAudience { return &api.ExperimentPinnedAudience{Name: &name} }
	for _, tc := range []struct {
		change api.ExperimentIterationAudienceChange
		want   string
	}{
		{api.ExperimentIterationAudienceChange{Previous: nil, Current: named("US users")}, "All eligible customers → US users"},
		{api.ExperimentIterationAudienceChange{Previous: named("US users"), Current: named("EU users")}, "US users → EU users"},
		{api.ExperimentIterationAudienceChange{Previous: named("US users"), Current: named("US users")}, "US users (rules changed)"},
		{api.ExperimentIterationAudienceChange{Previous: &api.ExperimentPinnedAudience{}, Current: &api.ExperimentPinnedAudience{}}, "custom rules (rules changed)"},
		{api.ExperimentIterationAudienceChange{Previous: nil, Current: named(" ")}, "All eligible customers → unnamed saved audience"},
	} {
		if got := experimentAudienceChangeLabel(&tc.change); got != tc.want {
			t.Errorf("experimentAudienceChangeLabel(%+v) = %q, want %q", tc.change, got, tc.want)
		}
	}
}

func TestExperimentIterationChangesLabelWithoutChanges(t *testing.T) {
	for _, tc := range []struct {
		number int
		want   string
	}{
		{1, "—"},
		{2, "unknown"},
	} {
		iteration := api.ExperimentIterationSummary{ExperimentIteration: api.ExperimentIteration{IterationNumber: tc.number}}
		if got := experimentIterationChangesLabel(iteration); got != tc.want {
			t.Errorf("experimentIterationChangesLabel(iteration %d) = %q, want %q", tc.number, got, tc.want)
		}
	}
}

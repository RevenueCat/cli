package cli

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func TestExperimentAudienceLines(t *testing.T) {
	pinned := func(name, rules string) *api.ExperimentPinnedAudience {
		return &api.ExperimentPinnedAudience{Name: &name, PinnedAt: 1785000000000, Rules: json.RawMessage(rules)}
	}
	pinnedLine := output.CardLine{Key: "Pinned", Value: "2026-07-25"}
	for _, tc := range []struct {
		label      string
		experiment api.Experiment
		want       []output.CardLine
	}{
		{"named pinned audience", api.Experiment{PinnedAudience: pinned("US users", `{"groups":[{"conditions":[{"field":"country","operator":"isAnyOf","value":"US"}]}]}`)},
			[]output.CardLine{{Key: "Audience", Value: "US users"}, {Key: "Rules", Value: "country isAnyOf US"}, pinnedLine}},
		{"one line per group", api.Experiment{PinnedAudience: pinned("EU or iOS", `{"groups":[{"conditions":[{"field":"country","operator":"isAnyOf","value":"DE,FR"}]},{"conditions":[{"field":"platform","operator":"is","value":"iOS"},{"field":"email","operator":"is","value":"a@b.c"}]}]}`)},
			[]output.CardLine{{Key: "Audience", Value: "EU or iOS"}, {Key: "Rules", Value: "country isAnyOf DE,FR"}, {Value: "or platform is iOS and email is a@b.c"}, pinnedLine}},
		{"unreadable rules", api.Experiment{PinnedAudience: pinned("US users", `"not rules"`)},
			[]output.CardLine{{Key: "Audience", Value: "US users"}, pinnedLine}},
		{"all customers", api.Experiment{PinnedAudience: pinned("All customers", `{"groups":[{"conditions":[]}]}`)},
			[]output.CardLine{{Key: "Audience", Value: "All customers"}, {Key: "Rules", Value: "everyone"}, pinnedLine}},
		{"no audience", api.Experiment{},
			[]output.CardLine{{Key: "Audience", Value: "All eligible customers"}}},
	} {
		if got := experimentAudienceLines(&tc.experiment); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.label, got, tc.want)
		}
	}
}

func TestAudienceRulesSummaryGroupWithoutConditionsMatchesEveryone(t *testing.T) {
	rules := api.AudienceRules{Groups: []api.AudienceRuleGroup{
		{Conditions: []api.AudienceRuleCondition{{Field: "country", Operator: "isAnyOf", Value: "US"}}},
		{Conditions: []api.AudienceRuleCondition{}},
	}}
	if got := audienceRulesSummary(rules); got != "everyone" {
		t.Fatalf("audienceRulesSummary = %q, want everyone", got)
	}
}

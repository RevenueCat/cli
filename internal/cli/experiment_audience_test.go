package cli

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func TestExperimentAudienceLines(t *testing.T) {
	rawPtr := func(rules string) *json.RawMessage {
		raw := json.RawMessage(rules)
		return &raw
	}
	pinned := func(name, rules string) *api.ExperimentPinnedAudience {
		return &api.ExperimentPinnedAudience{Name: &name, PinnedAt: 1785000000000, Rules: json.RawMessage(rules)}
	}
	versionLine := output.CardLine{Key: "Version", Value: "2026-07-25"}
	for _, tc := range []struct {
		label      string
		experiment api.Experiment
		want       []output.CardLine
	}{
		{"named pinned audience", api.Experiment{PinnedAudience: pinned("US users", `{"groups":[{"conditions":[{"field":"country","operator":"isAnyOf","value":"US"}]}]}`)},
			[]output.CardLine{{Key: "Audience", Value: "US users"}, {Key: "Rules", Value: "country isAnyOf US"}, versionLine}},
		{"one line per group", api.Experiment{PinnedAudience: pinned("EU or iOS", `{"groups":[{"conditions":[{"field":"country","operator":"isAnyOf","value":"DE,FR"}]},{"conditions":[{"field":"platform","operator":"is","value":"iOS"},{"field":"email","operator":"is","value":"a@b.c"}]}]}`)},
			[]output.CardLine{{Key: "Audience", Value: "EU or iOS"}, {Key: "Rules", Value: "country isAnyOf DE,FR"}, {Value: "or platform is iOS and email is a@b.c"}, versionLine}},
		{"unreadable rules", api.Experiment{PinnedAudience: pinned("US users", `"not rules"`)},
			[]output.CardLine{{Key: "Audience", Value: "US users"}, versionLine}},
		{"all customers", api.Experiment{PinnedAudience: pinned("All customers", `{"groups":[{"conditions":[]}]}`)},
			[]output.CardLine{{Key: "Audience", Value: "All customers"}, {Key: "Rules", Value: "everyone"}, versionLine}},
		{"saved audience", api.Experiment{AudienceID: strPtr("aud_123"), PinnedAudience: pinned("US users", `{"groups":[{"conditions":[{"field":"country","operator":"isAnyOf","value":"US"}]}]}`)},
			[]output.CardLine{{Key: "Audience", Value: "US users"}, {Key: "Rules", Value: "country isAnyOf US"}, versionLine, {Key: "Saved audience", Value: "aud_123"}}},
		{"custom rules hide the hidden audience ID", api.Experiment{AudienceID: strPtr("aud_hidden"), PinnedAudience: &api.ExperimentPinnedAudience{PinnedAt: 1785000000000, Rules: json.RawMessage(`{"groups":[{"conditions":[{"field":"country","operator":"isAnyOf","value":"US"}]}]}`)}},
			[]output.CardLine{{Key: "Audience", Value: "custom rules"}, {Key: "Rules", Value: "country isAnyOf US"}, versionLine}},
		{"saved audience with a blank name", api.Experiment{AudienceID: strPtr("aud_legacy"), PinnedAudience: pinned(" ", `{"groups":[{"conditions":[{"field":"country","operator":"isAnyOf","value":"US"}]}]}`)},
			[]output.CardLine{{Key: "Audience", Value: "unnamed saved audience"}, {Key: "Rules", Value: "country isAnyOf US"}, versionLine, {Key: "Saved audience", Value: "aud_legacy"}}},
		{"custom rules of a draft hide the hidden audience ID", api.Experiment{AudienceID: strPtr("aud_hidden"), AudienceRules: rawPtr(`{"groups":[{"conditions":[{"field":"country","operator":"isAnyOf","value":"US"}]}]}`)},
			[]output.CardLine{{Key: "Audience", Value: "custom rules"}, {Key: "Rules", Value: "country isAnyOf US"}}},
		{"unreadable custom rules of a draft", api.Experiment{AudienceID: strPtr("aud_hidden"), AudienceRules: rawPtr(`"not rules"`)},
			[]output.CardLine{{Key: "Audience", Value: "custom rules"}}},
		{"no audience", api.Experiment{},
			[]output.CardLine{{Key: "Audience", Value: "All eligible customers"}}},
	} {
		if got := experimentAudienceLines(&tc.experiment); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.label, got, tc.want)
		}
	}
}

func TestAudienceRulesSkipGroupsWithoutConditions(t *testing.T) {
	us := api.AudienceRuleGroup{Conditions: []api.AudienceRuleCondition{{Field: "country", Operator: "isAnyOf", Value: new("US")}}}
	empty := api.AudienceRuleGroup{Conditions: []api.AudienceRuleCondition{}}
	for _, tc := range []struct {
		label  string
		groups []api.AudienceRuleGroup
		want   string
	}{
		{"no groups", nil, "everyone"},
		{"only empty groups", []api.AudienceRuleGroup{empty, empty}, "everyone"},
		{"empty group beside a condition", []api.AudienceRuleGroup{us, empty}, "country isAnyOf US"},
	} {
		if got := audienceRulesSummary(api.AudienceRules{Groups: tc.groups}); got != tc.want {
			t.Errorf("%s: audienceRulesSummary = %q, want %q", tc.label, got, tc.want)
		}
	}
}

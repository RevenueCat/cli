package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestTargetingConfigSummaryFormatsActivationPreview(t *testing.T) {
	conditions := json.RawMessage(`[{"context":null,"field":"country","operator":"in","value":["US"]}]`)
	got, err := targetingConfigSummary("conditions", conditions)
	if err != nil || got != "country in US" {
		t.Fatalf("conditions: got %q, err %v", got, err)
	}
	var responseConditions []any
	if err := json.Unmarshal(conditions, &responseConditions); err != nil {
		t.Fatal(err)
	}
	got, err = targetingConditionsSummary(responseConditions)
	if err != nil || got != "country in US" {
		t.Fatalf("response conditions: got %q, err %v", got, err)
	}
	placements := json.RawMessage(`{"fallback_offering_id":"ofrng_default","placement_offerings":[{"placement_identifier":"onboarding","offering_id":"ofrng_us"}]}`)
	got, err = targetingConfigSummary("placements", placements)
	if err != nil || !strings.Contains(got, "onboarding") || !strings.Contains(got, "ofrng_us") || strings.ContainsAny(got, "{}[]\"") {
		t.Fatalf("placements: got %q, err %v", got, err)
	}
	schedule := json.RawMessage(`{"start_date":"2030-12-01T00:00:00Z","end_date":"2030-12-31T23:59:59Z"}`)
	got, err = targetingConfigSummary("schedule", schedule)
	if err != nil || got != "start: 2030-12-01T00:00:00Z · end: 2030-12-31T23:59:59Z" {
		t.Fatalf("schedule: got %q, err %v", got, err)
	}
}

func TestTargetingCheckpointPreviewIncludesExplicitPositions(t *testing.T) {
	got, err := targetingConfigSummary("checkpoints", json.RawMessage(`[{"checkpoint_id":"chkpt_first","position":0},{"checkpoint_id":"chkpt_later","position":3},{"checkpoint_id":"chkpt_append"}]`))
	if err != nil || got != "chkpt_first (position 0), chkpt_later (position 3), chkpt_append" {
		t.Fatalf("checkpoint preview: got %q, err %v", got, err)
	}
}

func TestTargetingAudienceAfterUpdateRequiresClearingOtherField(t *testing.T) {
	audience := "aud_us"
	conditions := []any{map[string]any{"field": "country", "operator": "in", "value": []any{"US"}}}
	for _, tc := range []struct {
		name    string
		current *api.TargetingRule
		body    api.TargetingRuleUpdate
		want    string
		fail    bool
	}{
		{"conditions with existing audience", &api.TargetingRule{AudienceID: &audience}, api.TargetingRuleUpdate{"conditions": json.RawMessage(`[ {"field":"country","operator":"in","value":["US"]} ]`)}, "use audience_rules", true},
		{"audience with existing conditions", &api.TargetingRule{Conditions: conditions}, api.TargetingRuleUpdate{"audience_id": json.RawMessage(`"aud_us"`)}, "set conditions to []", true},
		{"clear audience before conditions", &api.TargetingRule{AudienceID: &audience}, api.TargetingRuleUpdate{"audience_id": json.RawMessage(`null`), "conditions": json.RawMessage(`[ {"field":"country","operator":"in","value":["US"]} ]`)}, "country in US", false},
		{"clear conditions before audience", &api.TargetingRule{Conditions: conditions}, api.TargetingRuleUpdate{"audience_id": json.RawMessage(`"aud_us"`), "conditions": json.RawMessage(`[]`)}, "aud_us", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := targetingAudienceAfterUpdate(tc.current, tc.body)
			if (err != nil) != tc.fail || (!tc.fail && got != tc.want) || (tc.fail && !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("audience=%q err=%v, want %q fail=%v", got, err, tc.want, tc.fail)
			}
		})
	}
}

func TestTargetingAudienceAfterUpdateWithCustomRules(t *testing.T) {
	hidden := "aud_hidden"
	germany := json.RawMessage(`{"groups":[{"conditions":[{"field":"country","operator":"is","value":"DE"}]}]}`)
	everyone := json.RawMessage(`{"groups":[]}`)
	custom := &api.TargetingRule{AudienceID: &hidden, AudienceRules: germany}
	for name, tc := range map[string]struct {
		current  *api.TargetingRule
		body     string
		want     string
		everyone bool
	}{
		"unrelated update keeps custom rules":  {custom, `{"position":1}`, "custom rules: country is DE", false},
		"unrelated update keeps everyone":      {&api.TargetingRule{AudienceID: &hidden, AudienceRules: everyone}, `{"position":1}`, "Everyone", true},
		"hidden audience sent back":            {custom, `{"audience_id":"aud_hidden"}`, "custom rules: country is DE", false},
		"saved audience replaces custom rules": {custom, `{"audience_id":"aud_saved"}`, "aud_saved", false},
		"null audience clears custom rules":    {custom, `{"audience_id":null}`, "Everyone", true},
		"empty groups replace custom rules":    {custom, `{"audience_rules":{"groups":[]}}`, "Everyone", true},
		"custom rules replace conditions":      {&api.TargetingRule{Conditions: []any{map[string]any{"field": "country"}}}, `{"audience_rules":` + string(germany) + `}`, "custom rules: country is DE", false},
	} {
		t.Run(name, func(t *testing.T) {
			var body api.TargetingRuleUpdate
			if err := json.Unmarshal([]byte(tc.body), &body); err != nil {
				t.Fatal(err)
			}
			got, matchesEveryone, err := targetingAudienceAfterUpdate(tc.current, body)
			if err != nil || got != tc.want || matchesEveryone != tc.everyone {
				t.Fatalf("audience=%q everyone=%v err=%v", got, matchesEveryone, err)
			}
		})
	}
}

func TestTargetingAudiencePreviewPreservesCurrentConditions(t *testing.T) {
	current := &api.TargetingRule{Conditions: []any{map[string]any{"field": "country", "operator": "in", "value": []any{"US"}}}}
	got, _, err := targetingAudienceAfterUpdate(current, api.TargetingRuleUpdate{"conditions": json.RawMessage(`[{"field":"country","operator":"in","value":["CA"]}]`)})
	if err != nil || got != "country in CA" {
		t.Fatalf("result=%q err=%v", got, err)
	}
	original, err := targetingConditionsSummary(current.Conditions)
	if err != nil || original != "country in US" {
		t.Fatalf("current conditions changed: %q err=%v", original, err)
	}
}

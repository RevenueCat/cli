package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func TestSchemaRequiredFlags(t *testing.T) {
	root := NewRootCmd("test")
	for path, want := range map[string][]string{
		"metrics revenue":           {"end-date", "start-date"},
		"charts annotations create": {"description", "start-date"},
		"charts annotations list":   nil,
		"subscriptions search":      {"store-subscription-identifier"},
	} {
		var required []string
		for _, f := range commandSchema(findCommand(t, root, path))["flags"].([]map[string]any) {
			if f["required"] == true {
				required = append(required, f["name"].(string))
			}
		}
		if !slices.Equal(required, want) {
			t.Errorf("%s required flags %v, want %v", path, required, want)
		}
	}
}

func TestExperimentConfigSchemaExplainsNestedFields(t *testing.T) {
	root := NewRootCmd("test")
	for _, path := range []string{"experiments create", "experiments update"} {
		data, err := json.Marshal(commandSchema(findCommand(t, root, path))["config_fields"])
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"primary_metric", "new_and_existing", "experiment_duration_settings", "placement_offerings", "audience_id"} {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s schema missing %q", path, want)
			}
		}
		if strings.Contains(string(data), "\"targeting_conditions\":") {
			t.Errorf("%s schema still offers targeting_conditions", path)
		}
	}
}

func TestExperimentPrimaryMetricsMatchAPISpec(t *testing.T) {
	for _, metric := range experimentPrimaryMetrics {
		if !api.CreateExperimentRequestPrimaryMetric(metric).Valid() {
			t.Errorf("primary metric %q is not in the API spec", metric)
		}
	}
}

func TestTargetingConfigSchemaExplainsConditionsAndRuleTypes(t *testing.T) {
	root := NewRootCmd("test")
	for _, path := range []string{"targeting create", "targeting update"} {
		config := commandSchema(findCommand(t, root, path))["config_fields"].(map[string]any)
		data, err := json.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"conditions", "app_version", "context", "placement_offerings", "fallback_offering_id", "required_for_legacy", "start_date", "schedule", "position"} {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s schema missing %q", path, want)
			}
		}
		audience := config["properties"].(map[string]any)["audience_id"].(map[string]any)
		if !contains(audience["type"].([]string), "null") || !strings.Contains(audience["description"].(string), "conditions to []") {
			t.Errorf("%s schema must explain how to switch between audiences and conditions", path)
		}
	}
}

func TestTargetingUpdateSchemaIncludesCheckpointFieldsAndLimits(t *testing.T) {
	root := NewRootCmd("test")
	config := commandSchema(findCommand(t, root, "targeting update"))["config_fields"].(map[string]any)
	fields := config["properties"].(map[string]any)
	if fields["flow_id"] == nil {
		t.Fatal("checkpoint Flow field is missing")
	}
	cap := fields["frequency_cap"].(map[string]any)
	if !slices.Equal(cap["type"].([]string), []string{"array", "null"}) || cap["minItems"] != 1 || cap["maxItems"] != 1 || !strings.Contains(cap["description"].(string), "Omit") {
		t.Fatalf("update cap constraints missing: %v", cap)
	}
	checkpoints := fields["checkpoints"].(map[string]any)
	if checkpoints["minItems"] != 1 || checkpoints["maxItems"] != 1 || !strings.Contains(config["description"].(string), "audience_id (non-null)") {
		t.Fatalf("checkpoint update constraints are missing: %v", config)
	}
}

func TestTargetingCreateSchemaRequiresExactlyOneCheckpoint(t *testing.T) {
	fields := targetingConfigFields(true)["properties"].(map[string]any)
	checkpoints := fields["checkpoints"].(map[string]any)
	if checkpoints["minItems"] != 1 || checkpoints["maxItems"] != 1 {
		t.Fatalf("checkpoint create constraints are missing: %v", checkpoints)
	}
}

func TestTargetingCreateSchemaConstrainsRollingCaps(t *testing.T) {
	root := NewRootCmd("test")
	config := commandSchema(findCommand(t, root, "targeting create"))["config_fields"].(map[string]any)
	trigger, ok := config["if"].(map[string]any)
	if !ok || !slices.Equal(trigger["required"].([]string), []string{"frequency_cap"}) {
		t.Fatalf("cap constraints must apply only when frequency_cap is present: %v", trigger)
	}
	rules := config["then"].(map[string]any)
	if !slices.Equal(rules["required"].([]string), []string{"rule_type"}) {
		t.Fatal("capped config must require the rule type and allow state to be omitted")
	}
	fields := rules["properties"].(map[string]any)
	state := fields["state"].(map[string]any)
	if fields["rule_type"].(map[string]any)["const"] != "checkpoint" || state["default"] != "inactive" {
		t.Fatalf("expected a Checkpoint rule, inactive by default: %v", fields)
	}
	scheduled := rules["if"].(map[string]any)
	if !slices.Equal(scheduled["required"].([]string), []string{"state"}) ||
		scheduled["properties"].(map[string]any)["state"].(map[string]any)["const"] != "scheduled" {
		t.Fatalf("schedule constraints must apply only to an explicit scheduled state: %v", scheduled)
	}
	scheduledRules := rules["then"].(map[string]any)
	schedule := scheduledRules["properties"].(map[string]any)["schedule"].(map[string]any)
	start := schedule["properties"].(map[string]any)["start_date"].(map[string]any)
	if !slices.Equal(scheduledRules["required"].([]string), []string{"schedule"}) ||
		!slices.Equal(schedule["required"].([]string), []string{"start_date"}) ||
		schedule["type"] != "object" || start["type"] != "string" || start["minLength"] != 1 {
		t.Fatalf("scheduled capped creates must require a nonempty start date: %v", scheduledRules)
	}
	properties := config["properties"].(map[string]any)
	if !slices.Equal(properties["state"].(map[string]any)["enum"].([]string), []string{"active", "inactive", "scheduled"}) ||
		!slices.Equal(properties["schedule"].(map[string]any)["type"].([]string), []string{"object", "null"}) {
		t.Fatal("expected all Checkpoint states and optional schedule bounds")
	}
	cap := properties["frequency_cap"].(map[string]any)
	if !strings.Contains(cap["description"].(string), "--state") {
		t.Fatal("schema must explain how to supply state outside the config")
	}
}

func TestFlowConfigSchemaDescribesCreateAndUpdateFields(t *testing.T) {
	root := NewRootCmd("test")
	for path, wants := range map[string][]string{
		"flows create": {"display_name", "paywall", "web-funnel", "steps", "initial_step_id"},
		"flows update": {"revision", "updated_steps", "deleted_step_ids", "initial_step_id"},
	} {
		data, err := json.Marshal(commandSchema(findCommand(t, root, path))["config_fields"])
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s schema missing %q", path, want)
			}
		}
	}
}

func findCommand(t *testing.T, root *cobra.Command, path string) *cobra.Command {
	t.Helper()
	cur := root
	if path == "" {
		return cur
	}
	for _, name := range strings.Fields(path) {
		var next *cobra.Command
		for _, sc := range cur.Commands() {
			if sc.Name() == name {
				next = sc
				break
			}
		}
		if next == nil {
			t.Fatalf("command %q not found (stuck at %q)", path, cur.Name())
		}
		cur = next
	}
	return cur
}

func capsOf(t *testing.T, root *cobra.Command, path string) []string {
	t.Helper()
	return inferCapabilities(findCommand(t, root, path))
}

func contains(caps []string, want string) bool {
	for _, c := range caps {
		if c == want {
			return true
		}
	}
	return false
}

func TestInferCapabilities_NestedPriceWriteSurfaces(t *testing.T) {
	root := NewRootCmd("test")

	priceCaps := capsOf(t, root, "products prices")
	if !contains(priceCaps, "set") {
		t.Errorf("products prices should expose a `set` capability, got %v", priceCaps)
	}

	productCaps := capsOf(t, root, "products")
	if !contains(productCaps, "prices:set") {
		t.Errorf("products should aggregate the nested `prices:set` capability, got %v", productCaps)
	}
}

func TestInferCapabilities_NoActionableGroupIsBlank(t *testing.T) {
	root := NewRootCmd("test")

	cases := []struct {
		path string
		want string
	}{
		{"auth", "login"},
		{"apps apple", "setup"},
		{"apps apple", "check"},
	}
	for _, tc := range cases {
		caps := capsOf(t, root, tc.path)
		if len(caps) == 0 {
			t.Errorf("%q reported no capabilities; a command with actions must not be blank", tc.path)
			continue
		}
		if !contains(caps, tc.want) {
			t.Errorf("%q capabilities %v missing expected %q", tc.path, caps, tc.want)
		}
	}
}

func TestCanonicalVerb_FoldsGetToShow(t *testing.T) {
	if got := canonicalVerb("get"); got != "show" {
		t.Errorf("canonicalVerb(get) = %q, want show", got)
	}
	if got := canonicalVerb("sync"); got != "sync" {
		t.Errorf("canonicalVerb(sync) = %q, want sync", got)
	}
}

func TestInferCapabilities_DriftGuard(t *testing.T) {
	root := NewRootCmd("test")

	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if isExperimental(c) {
			return
		}

		if hasRunnableDescendant(c) && len(inferCapabilities(c)) == 0 {
			t.Errorf("%q has actionable subcommands but reports no capabilities", commandPath(c))
		}

		if len(c.Commands()) > 0 {
			caps := inferCapabilities(c)
			for _, sc := range c.Commands() {
				if isExperimental(sc) || !isDiscoverableRunnable(sc) {
					continue
				}
				want := canonicalVerb(sc.Name())
				if !contains(caps, want) {
					t.Errorf("runnable command %q not represented in %q capabilities %v (want %q)",
						commandPath(sc), commandPath(c), caps, want)
				}
			}
		}

		for _, sc := range c.Commands() {
			walk(sc)
		}
	}
	walk(root)
}

func hasRunnableDescendant(c *cobra.Command) bool {
	for _, sc := range c.Commands() {
		if isExperimental(sc) {
			continue
		}
		if sc.Runnable() || hasRunnableDescendant(sc) {
			return true
		}
	}
	return false
}

func TestTargetingConditionSchemaUsesStandardValueTypes(t *testing.T) {
	value := targetingConditionsSchema()["items"].(map[string]any)["properties"].(map[string]any)["value"].(map[string]any)
	types, ok := value["type"].([]string)
	if !ok || len(types) != 3 || !contains(types, "string") || !contains(types, "integer") || !contains(types, "array") {
		t.Fatalf("invalid value types: %v", value)
	}
	items := value["items"].(map[string]any)["type"].([]string)
	if len(items) != 2 || !contains(items, "string") || !contains(items, "integer") {
		t.Fatalf("invalid array item types: %v", items)
	}
}

func TestExperimentPlacementSchemaRequiresOverridesForFallbacks(t *testing.T) {
	for _, create := range []bool{true, false} {
		placements := experimentConfigFields(create)["properties"].(map[string]any)["placements"].(map[string]any)
		cases := placements["if"].(map[string]any)["anyOf"].([]map[string]any)
		if len(cases) != 4 {
			t.Fatalf("missing fallback variants: %v", cases)
		}
		then := placements["then"].(map[string]any)
		required := then["required"].([]string)
		list := then["properties"].(map[string]any)["placement_offerings"].(map[string]any)
		if !contains(required, "placement_offerings") || list["minItems"] != 1 {
			t.Fatalf("missing nonempty placement requirement: %v", then)
		}
	}
}

func assertSchemaNullable(t *testing.T, name string, field any) {
	t.Helper()
	types, ok := field.(map[string]any)["type"].([]string)
	if !ok || !contains(types, "null") {
		t.Errorf("%s does not expose null: %v", name, field)
	}
}

func assertDescriptionStartsWith(t *testing.T, name string, field any, prefix string) {
	t.Helper()
	if description := field.(map[string]any)["description"].(string); !strings.HasPrefix(description, prefix+" ") {
		t.Errorf("%s description %q does not start with %q", name, description, prefix)
	}
}

func assertDescriptionEndsWith(t *testing.T, name string, field any, suffix string) {
	t.Helper()
	if description := field.(map[string]any)["description"].(string); !strings.HasSuffix(description, suffix) {
		t.Errorf("%s description %q does not end with %q", name, description, suffix)
	}
}

// Create and update share the placements schema.
func TestExperimentOfferingSchemaFieldsUseOutputLabelsAndAllowNullPlacements(t *testing.T) {
	fields := experimentConfigFields(true)["properties"].(map[string]any)
	placementFields := fields["placements"].(map[string]any)["properties"].(map[string]any)
	itemFields := placementFields["placement_offerings"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
	for key, label := range map[string]string{"a": "Control (a)", "b": "Variant b", "c": "Variant c", "d": "Variant d"} {
		fallback, offering, placementOffering := placementFields["fallback_offering_"+key+"_id"], fields["offering_"+key+"_id"], itemFields["offering_"+key+"_id"]
		assertSchemaNullable(t, "fallback_offering_"+key+"_id", fallback)
		assertSchemaNullable(t, "placement offering_"+key+"_id", placementOffering)
		assertDescriptionStartsWith(t, "offering_"+key+"_id", offering, label)
		assertDescriptionStartsWith(t, "fallback_offering_"+key+"_id", fallback, label)
		assertDescriptionStartsWith(t, "placement offering_"+key+"_id", placementOffering, label)
	}
}

func TestExperimentSchemaDescribesVariantRules(t *testing.T) {
	for _, create := range []bool{true, false} {
		fields := experimentConfigFields(create)["properties"].(map[string]any)
		placementFields := fields["placements"].(map[string]any)["properties"].(map[string]any)
		for _, key := range []string{"a", "b", "c", "d"} {
			assertDescriptionEndsWith(t, "fallback_offering_"+key+"_id", placementFields["fallback_offering_"+key+"_id"], "the same Offering as offering_"+key+"_id.")
		}
		variantDRule := "Requires offering_c_id."
		if !create {
			variantDRule = "Requires offering_c_id or a saved variant c."
		}
		assertDescriptionEndsWith(t, "offering_d_id", fields["offering_d_id"], variantDRule)
	}
}

func TestTargetingSchemaDocumentsNullableFields(t *testing.T) {
	fields := targetingConfigFields(false)["properties"].(map[string]any)
	schedule := fields["schedule"].(map[string]any)["properties"].(map[string]any)
	placements := fields["placements"].(map[string]any)
	placementFields := placements["properties"].(map[string]any)
	itemFields := placementFields["placement_offerings"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
	for name, value := range map[string]any{"audience_id": fields["audience_id"], "schedule": fields["schedule"], "start_date": schedule["start_date"], "end_date": schedule["end_date"], "placements": placements, "fallback_offering_id": placementFields["fallback_offering_id"], "placement offering_id": itemFields["offering_id"]} {
		assertSchemaNullable(t, name, value)
	}
}

package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

func newTargetingCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "targeting",
		Short: "Manage targeting rules for Offerings and Flows",
		Long:  "List, inspect, and manage targeting rules. Active rules are evaluated in priority order; the first match wins.",
	}
	cmd.AddCommand(newTargetingListCmd(), newTargetingShowCmd(), newTargetingCreateCmd(), newTargetingDuplicateCmd(), newTargetingUpdateCmd(), newTargetingDeleteCmd())
	return cmd
}

func newTargetingListCmd() *cobra.Command {
	var state string
	var opts api.ListOptions
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "list-targeting-rules"),
		Use:         "list",
		Short:       "List targeting rules",
		Long:        "Returns rules in API order. Active Offering rules are listed in evaluation order; the first match wins. The API does not return absolute rule positions. Use --state active and --cursor to inspect subsequent pages before reordering.",
		Example:     "  rc targeting list --state active\n  rc targeting list --json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			page, err := client.TargetingRules.List(cmd.Context(), projectID, api.ListTargetingRulesOptions{State: state, ListOptions: opts})
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, rule := range page.Items {
				serves := rule.OfferingID
				if rule.RuleType == "checkpoint" {
					serves = rule.FlowID
				}
				rows = append(rows, []string{rule.ID, rule.DisplayName, rule.RuleType, rule.State, serves})
			}
			if err := renderList(rt, page, output.Table{Columns: []string{"ID", "NAME", "TYPE", "STATE", "SERVES"}, Rows: rows}); err != nil {
				return err
			}
			if state == "" || state == "active" {
				rt.Out.Info("Active Offering rules are listed in evaluation order; the first match wins.")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&state, "state", "", "filter by active, scheduled (checkpoint only), or inactive; future-scheduled Offering rules are active")
	addListFlags(cmd, &opts)
	return cmd
}

func targetingPickerItems(cmd *cobra.Command, client *api.Client, projectID string) ([]PickerItem, error) {
	page, err := pickerPage(client.TargetingRules.List(cmd.Context(), projectID, api.ListTargetingRulesOptions{ListOptions: pickerListOptions}))
	if err != nil {
		return nil, err
	}
	var items []PickerItem
	for _, rule := range page.Items {
		items = append(items, PickerItem{ID: rule.ID, Label: fmt.Sprintf("%s  (%s)", rule.DisplayName, rule.State)})
	}
	return items, nil
}

func newTargetingShowCmd() *cobra.Command {
	cmd := apiShow(GetTargetingRuleBinding).WithPicker(func(c *cobra.Command, rt *Runtime, client *api.Client, project, id string) (string, error) {
		return requireID(rt, id, "targeting rule", func() ([]PickerItem, error) { return targetingPickerItems(c, client, project) })
	})
	cmd.Command.Short = "Show a targeting rule"
	cmd.Command.Example = "  rc targeting show trle123 --json"
	cmd.Render = func(t operationTarget, rule *api.TargetingRule) error { return renderTargetingShow(t.Runtime, rule) }
	return cmd.Command
}

func newTargetingCreateCmd() *cobra.Command {
	var name, offering, state, config string
	cmd := &cobra.Command{
		Use:         "create",
		Annotations: withOperations(requiresConfirmationWhen("Only when the rule is created active or scheduled."), "create-targeting-rule"),
		Short:       "Create a targeting rule",
		Long:        "Creates an inactive Offering rule by default. Without audience_id, audience_rules, or conditions, a legacy rule matches everyone. Use --config for one of these, schedule, placements, position, or a checkpoint rule with flow_id, 1 to 50 checkpoints, and either audience_id or audience_rules. Send audience_rules {\"groups\":[]} to target every customer; a checkpoint rule can also filter on custom variables, as customVariable:<key>. To limit how often a Checkpoint rule delivers its Flow, set frequency_cap to one cap: per rolling window (period), per app session (session), or since install (ever). To schedule an Offering rule, set state to active and schedule.start_date to a future UTC time; it will not match customers before then. The scheduled state is only for checkpoint rules and requires schedule.start_date. Run rc schema targeting create for config fields and accepted values. Active or scheduled rules require confirmation.",
		Example: `  rc targeting create --name "Default paywall" --offering ofrng_default
  echo '{"rule_type":"legacy","display_name":"US paywall","offering_id":"ofrng_us","conditions":[{"field":"country","operator":"in","value":["US"]}]}' | rc targeting create --config - --no-input
  echo '{"display_name":"Loyal customers","offering_id":"ofrng_loyal","audience_rules":{"groups":[{"conditions":[{"field":"totalRenewals","operator":"greaterThan","value":"3"}]}]}}' | rc targeting create --config - --no-input
  echo '{"display_name":"Holiday paywall","offering_id":"ofrng_holiday","state":"active","schedule":{"start_date":"2030-12-01T00:00:00Z","end_date":"2030-12-31T23:59:59Z"}}' | rc targeting create --config - --yes --no-input
  echo '{"rule_type":"checkpoint","display_name":"After onboarding","audience_id":"aud_123","flow_id":"wf_123","checkpoints":[{"checkpoint_id":"chkpt_123"}]}' | rc targeting create --config - --no-input
  echo '{"rule_type":"checkpoint","display_name":"US onboarding","audience_rules":{"groups":[{"conditions":[{"field":"country","operator":"is","value":"US"}]}]},"flow_id":"wf_123","checkpoints":[{"checkpoint_id":"chkpt_123"}]}' | rc targeting create --config - --no-input`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			body := api.TargetingRuleCreate{}
			if config != "" {
				if err := readJSONConfig(config, &body); err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("name") {
				body.DisplayName = name
			}
			if cmd.Flags().Changed("offering") {
				body.OfferingID = offering
			}
			if cmd.Flags().Changed("state") {
				body.State = state
			}
			if body.RuleType == "" {
				body.RuleType = "legacy"
			}
			if body.State == "" {
				body.State = "inactive"
			}
			if len(body.FrequencyCap) > 0 {
				if err := validateTargetingCreateCap(body); err != nil {
					return err
				}
			}
			if len(body.AudienceRules) > 0 {
				if err := validateTargetingAudienceRules(body.AudienceRules, body.AudienceID != "", hasTargetingConditions(body.Conditions)); err != nil {
					return err
				}
			}
			if err := gatherTargetingCreateInput(cmd, rt, projectID, &body); err != nil {
				return err
			}
			if err := validateTargetingCreate(body); err != nil {
				return err
			}
			if body.State != "inactive" {
				schedule, err := targetingScheduleSummary(body.Schedule)
				if err != nil {
					return err
				}
				if err := showTargetingCreatePlan(rt, body, schedule); err != nil {
					return err
				}
				prompt := "Activate targeting rule now?"
				if body.State == "scheduled" {
					prompt = "Schedule targeting rule now?"
				} else if schedule != "" {
					prompt = "Create targeting rule with schedule now?"
				}
				if err := confirmOrAbort(rt, prompt); err != nil {
					return err
				}
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			rule, err := client.TargetingRules.Create(cmd.Context(), projectID, body)
			if err != nil {
				return err
			}
			rt.Out.Success("Created targeting rule " + rule.ID)
			return renderTargetingShow(rt, rule)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "rule display name")
	cmd.Flags().StringVar(&offering, "offering", "", "Offering ID served by a legacy rule")
	cmd.Flags().StringVar(&state, "state", "", "inactive (default), active, or scheduled (checkpoint only)")
	cmd.Flags().StringVar(&config, "config", "", "JSON config file; use - for stdin")
	return cmd
}

func gatherTargetingCreateInput(cmd *cobra.Command, rt *Runtime, projectID string, body *api.TargetingRuleCreate) error {
	if body.RuleType == "checkpoint" {
		var missing []string
		if body.DisplayName == "" {
			missing = append(missing, "display_name")
		}
		if body.AudienceID == "" && !hasAudienceRules(body.AudienceRules) {
			missing = append(missing, "audience_id or audience_rules")
		}
		if body.FlowID == "" {
			missing = append(missing, "flow_id")
		}
		var checkpoints []struct {
			ID string `json:"checkpoint_id"`
		}
		if len(body.Checkpoints) > 0 {
			if err := json.Unmarshal(body.Checkpoints, &checkpoints); err != nil {
				return fmt.Errorf("checkpoints must be an array of objects with a checkpoint_id")
			}
		}
		if len(checkpoints) == 0 {
			missing = append(missing, "checkpoints")
		}
		for _, checkpoint := range checkpoints {
			if checkpoint.ID == "" {
				return fmt.Errorf("every checkpoint needs a nonempty checkpoint_id")
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("checkpoint rule requires %s in --config", strings.Join(missing, ", "))
		}
		return nil
	}
	if !rt.CanPrompt() {
		var missing []string
		if body.DisplayName == "" {
			missing = append(missing, "--name")
		}
		if body.OfferingID == "" {
			missing = append(missing, "--offering")
		}
		if len(missing) > 0 {
			return fmt.Errorf("targeting input required: pass %s or --config <file>", strings.Join(missing, ", "))
		}
		return nil
	}
	form := tui.Form(false)
	if body.DisplayName == "" {
		form.Field(huh.NewInput().Title("Rule name").Value(&body.DisplayName).Validate(tui.Required("rule name")))
	}
	if err := form.Run(); err != nil {
		return err
	}
	if body.OfferingID == "" {
		client, err := rt.API()
		if err != nil {
			return err
		}
		body.OfferingID, err = requireID(rt, "", "offering", func() ([]PickerItem, error) {
			return offeringPickerItems(cmd.Context(), client, projectID)
		})
		return err
	}
	return nil
}

func showTargetingCreatePlan(rt *Runtime, body api.TargetingRuleCreate, schedule string) error {
	rt.Out.Title("Targeting rule — " + body.DisplayName)
	if schedule != "" {
		rt.Out.Lead("Match customers during the scheduled window, in priority order.")
	} else {
		rt.Out.Lead("Apply this rule in priority order when it becomes active.")
	}
	rt.Out.Field("Type", body.RuleType)
	rt.Out.Field("State", body.State)
	if body.RuleType == "legacy" {
		rt.Out.Field("Offering", body.OfferingID)
		rules, rulesMatchEveryone := targetingAudienceRulesSummary(body.AudienceRules)
		if body.AudienceID != "" {
			rt.Out.Field("Audience", body.AudienceID)
		} else if hasAudienceRules(body.AudienceRules) && !rulesMatchEveryone {
			rt.Out.Field("Audience", rules)
		} else if hasTargetingConditions(body.Conditions) {
			conditions, err := targetingConfigSummary("conditions", body.Conditions)
			if err != nil {
				return err
			}
			rt.Out.Field("Conditions", conditions)
		} else {
			if schedule != "" {
				rt.Out.Notice("During its scheduled window, this rule matches everyone. Active rules use the first match.")
			} else {
				rt.Out.Notice("This rule matches everyone. Active rules use the first match.")
			}
		}
		if body.Position != nil {
			rt.Out.Field("Position", fmt.Sprint(*body.Position))
		} else {
			rt.Out.Field("Position", "Append to the end")
		}
		if len(body.Placements) > 0 {
			placements, err := targetingConfigSummary("placements", body.Placements)
			if err != nil {
				return err
			}
			rt.Out.Field("Placements", placements)
		}
	} else {
		rt.Out.Field("Flow", body.FlowID)
		audience := body.AudienceID
		if audience == "" {
			audience, _ = targetingAudienceRulesSummary(body.AudienceRules)
		}
		rt.Out.Field("Audience", audience)
		checkpoints, err := targetingConfigSummary("checkpoints", body.Checkpoints)
		if err != nil {
			return err
		}
		rt.Out.Field("Checkpoints", checkpoints)
		if len(body.FrequencyCap) > 0 {
			rt.Out.Field("Frequency cap", targetingFrequencyCapSummary(body.FrequencyCap))
		}
	}
	if schedule != "" {
		rt.Out.Field("Schedule", schedule)
	}
	step := "Create the rule and apply it to matching customers"
	if schedule != "" {
		step = "Create the rule and match customers during its scheduled window"
	}
	rt.Out.Plan([]string{step})
	return nil
}

func validateTargetingCreate(body api.TargetingRuleCreate) error {
	if body.RuleType != "legacy" && body.RuleType != "checkpoint" {
		return fmt.Errorf("rule_type must be legacy or checkpoint")
	}
	if body.State != "inactive" && body.State != "active" && !(body.RuleType == "checkpoint" && body.State == "scheduled") {
		return fmt.Errorf("state must be inactive or active (checkpoint rules also support scheduled)")
	}
	if body.RuleType == "legacy" && body.AudienceID != "" && hasTargetingConditions(body.Conditions) {
		return fmt.Errorf("audience_id and conditions cannot both be set")
	}
	return nil
}

func validateTargetingAudienceRules(raw json.RawMessage, hasAudienceID, hasConditions bool) error {
	if hasAudienceID {
		return fmt.Errorf("audience_rules and audience_id cannot both be set")
	}
	if hasConditions {
		return fmt.Errorf("audience_rules and conditions cannot both be set")
	}
	var rules api.AudienceRules
	if err := json.Unmarshal(raw, &rules); err != nil {
		return fmt.Errorf("invalid audience_rules: %w", err)
	}
	if _, ok := api.ParseAudienceRules(raw); !ok {
		return fmt.Errorf(`audience_rules must have a groups list, and each group a conditions list; {"groups": []} means every customer`)
	}
	return nil
}

func validateTargetingCreateCap(body api.TargetingRuleCreate) error {
	if body.RuleType != "checkpoint" {
		return fmt.Errorf("frequency_cap can only be set on checkpoint rules")
	}
	if body.State == "scheduled" {
		var schedule struct {
			StartDate string `json:"start_date"`
		}
		if err := json.Unmarshal(body.Schedule, &schedule); err != nil || schedule.StartDate == "" {
			return fmt.Errorf("a scheduled rule requires schedule.start_date")
		}
	}
	return validateTargetingFrequencyCap(body.FrequencyCap)
}

func validateTargetingFrequencyCap(raw json.RawMessage) error {
	var caps []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &caps); err != nil || len(caps) != 1 || caps[0] == nil {
		return fmt.Errorf("frequency_cap must contain exactly one cap")
	}
	cap := caps[0]
	for key := range cap {
		switch key {
		case "max", "mode", "window_seconds":
		default:
			return fmt.Errorf("unknown frequency_cap field %q", key)
		}
	}
	var mode string
	if err := json.Unmarshal(cap["mode"], &mode); err != nil || (mode != "period" && mode != "session" && mode != "ever") {
		return fmt.Errorf("frequency_cap mode must be period, session, or ever")
	}
	var max int64
	if err := json.Unmarshal(cap["max"], &max); err != nil || max < 1 {
		return fmt.Errorf("frequency_cap max must be a positive integer")
	}
	if mode != "period" {
		if _, ok := cap["window_seconds"]; ok {
			return fmt.Errorf("frequency_cap window_seconds can only be set with mode period")
		}
		return nil
	}
	var windowSeconds int64
	if err := json.Unmarshal(cap["window_seconds"], &windowSeconds); err != nil || windowSeconds < 60 || windowSeconds%60 != 0 {
		return fmt.Errorf("frequency_cap window_seconds must be a positive multiple of 60")
	}
	return nil
}

func newTargetingUpdateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Use:         "update [id]",
		Annotations: withOperations(requiresConfirmationWhen("Only when the rule is active or scheduled, the update makes it so, or discard_draft is true."), "update-targeting-rule"),
		Short:       "Update a targeting rule",
		Long:        "Partially updates a targeting rule. Offering rules accept position, state, display_name, offering_id, audience_id, audience_rules, conditions, schedule, or placements. audience_rules replaces the rule's current audience or conditions. To schedule an Offering rule, set state to active and schedule.start_date to a future UTC time; it will not match customers before then. Run rc schema targeting update for config fields and accepted values. Active or scheduled rules, and transitions into those states, require confirmation, and so does discard_draft. Checkpoint targeting rules accept state, display_name, audience_id, audience_rules, flow_id, checkpoints, schedule, frequency_cap, and discard_draft. If the rule has a Dashboard draft that conflicts with the update, the API refuses it; set discard_draft to true to discard that whole draft, including changes that do not conflict. Omit frequency_cap to keep it, set null to clear it, or provide one cap (period, session, or ever) to replace it.",
		Example: `  echo '{"state":"active","position":1}' | rc targeting update trle_123 --config - --yes --no-input
  echo '{"state":"active","schedule":{"start_date":"2030-12-01T00:00:00Z","end_date":"2030-12-31T23:59:59Z"}}' | rc targeting update trle_123 --config - --yes --no-input
  echo '{"audience_rules":{"groups":[]}}' | rc targeting update trle_123 --config - --yes --no-input
  echo '{"flow_id":"wf_new","checkpoints":[{"checkpoint_id":"chkpt_new"}]}' | rc targeting update chkptrule_123 --config - --yes --no-input`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if config == "" {
				return fmt.Errorf("pass --config <file> or --config - for stdin")
			}
			body := api.TargetingRuleUpdate{}
			if err := readJSONConfig(config, &body); err != nil {
				return err
			}
			if err := validTargetingUpdate(body); err != nil {
				return err
			}
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			id, err := requireID(rt, argAt(args, 0), "targeting rule", func() ([]PickerItem, error) {
				return targetingPickerItems(cmd, client, projectID)
			})
			if err != nil {
				return err
			}
			current, err := client.TargetingRules.Get(cmd.Context(), projectID, id)
			if err != nil {
				return err
			}
			if err := validTargetingUpdateForRule(current.RuleType, body); err != nil {
				return err
			}
			var newState string
			if value, ok := body["state"]; ok {
				if err := json.Unmarshal(value, &newState); err != nil || (newState != "active" && newState != "inactive" && !(current.RuleType == "checkpoint" && newState == "scheduled")) {
					return fmt.Errorf("state must be active or inactive (checkpoint rules also support scheduled)")
				}
			}
			resultingAudience, everyone, err := targetingAudienceAfterUpdate(current, body)
			if err != nil {
				return err
			}
			if current.State != "inactive" || newState == "active" || newState == "scheduled" || string(body["discard_draft"]) == "true" {
				rt.Out.Title("Targeting rule — " + current.DisplayName)
				if current.RuleType == "checkpoint" {
					rt.Out.Lead("Change the rule used to choose a Flow at a checkpoint.")
					rt.Out.Field("Current flow", current.FlowID)
				} else {
					rt.Out.Lead("Change the rule used to choose an Offering for matching customers.")
					rt.Out.Field("Current offering", current.OfferingID)
				}
				rt.Out.Field("ID", current.ID)
				rt.Out.Field("Current state", current.State)
				if hasAudienceRules(current.AudienceRules) {
					rules, _ := targetingAudienceRulesSummary(current.AudienceRules)
					rt.Out.Field("Current audience", rules)
				} else if current.AudienceID != nil {
					rt.Out.Field("Current audience", *current.AudienceID)
				} else if len(current.Conditions) > 0 {
					conditions, err := targetingConditionsSummary(current.Conditions)
					if err != nil {
						return err
					}
					rt.Out.Field("Current conditions", conditions)
				} else {
					rt.Out.Field("Current audience", "Everyone")
				}
				if err := showTargetingUpdateChanges(rt, body); err != nil {
					return err
				}
				rt.Out.Field("Resulting audience", resultingAudience)
				if everyone {
					rt.Out.Notice("Resulting rule matches everyone. Active rules use the first match.")
				}
				rt.Out.Plan([]string{"Update the targeting rule"})
				if err := confirmOrAbort(rt, "Update targeting rule now?"); err != nil {
					return err
				}
			}
			rule, err := client.TargetingRules.Update(cmd.Context(), projectID, id, body)
			if err != nil {
				return err
			}
			rt.Out.Success("Updated targeting rule " + rule.ID)
			return renderTargetingShow(rt, rule)
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "JSON object of fields to update; use - for stdin")
	return cmd
}

func validTargetingUpdate(body api.TargetingRuleUpdate) error {
	if len(body) == 0 {
		return fmt.Errorf("config must contain at least one field")
	}
	allowed := map[string]bool{"position": true, "state": true, "display_name": true, "offering_id": true, "audience_id": true, "audience_rules": true, "conditions": true, "schedule": true, "placements": true, "flow_id": true, "checkpoints": true, "frequency_cap": true, "discard_draft": true}
	for key := range body {
		if !allowed[key] {
			return fmt.Errorf("unknown targeting rule field %q", key)
		}
	}
	if rules, ok := body["audience_rules"]; ok {
		audienceID, hasAudienceID := body["audience_id"]
		return validateTargetingAudienceRules(rules, hasAudienceID && string(audienceID) != "null", hasTargetingConditions(body["conditions"]))
	}
	return nil
}

func validTargetingUpdateForRule(ruleType string, body api.TargetingRuleUpdate) error {
	if ruleType != "checkpoint" {
		for _, field := range []string{"flow_id", "checkpoints", "frequency_cap", "discard_draft"} {
			if _, ok := body[field]; ok {
				return fmt.Errorf("%s can only be set on checkpoint rules", field)
			}
		}
		return nil
	}
	for _, field := range []string{"position", "offering_id", "conditions", "placements"} {
		if _, ok := body[field]; ok {
			return fmt.Errorf("%s cannot be set on checkpoint rules", field)
		}
	}
	if cap, ok := body["frequency_cap"]; ok && string(cap) != "null" {
		if err := validateTargetingFrequencyCap(cap); err != nil {
			return err
		}
	}
	if value, ok := body["audience_id"]; ok {
		var audience string
		if err := json.Unmarshal(value, &audience); err != nil || audience == "" {
			return fmt.Errorf("checkpoint audience_id must be a nonempty string")
		}
	}
	return nil
}

func targetingAudienceAfterUpdate(current *api.TargetingRule, body api.TargetingRuleUpdate) (string, bool, error) {
	if rules, ok := body["audience_rules"]; ok {
		summary, everyone := targetingAudienceRulesSummary(rules)
		return summary, everyone, nil
	}
	rules := current.AudienceRules
	audienceID := ""
	if current.AudienceID != nil {
		audienceID = *current.AudienceID
	}
	conditions := current.Conditions
	if value, ok := body["audience_id"]; ok {
		audienceID = ""
		if err := json.Unmarshal(value, &audienceID); err != nil {
			return "", false, fmt.Errorf("audience_id must be a string or null")
		}
		// The custom rules belong to the hidden audience that audience_id names,
		// so they stay only when the update sends that same ID back.
		if audienceID == "" || audienceID != derefStr(current.AudienceID) {
			rules = nil
		}
	}
	if value, ok := body["conditions"]; ok {
		conditions = nil
		if err := json.Unmarshal(value, &conditions); err != nil {
			return "", false, fmt.Errorf("conditions must be an array")
		}
	}
	if audienceID != "" && len(conditions) > 0 {
		if _, ok := body["conditions"]; ok {
			return "", false, fmt.Errorf("conditions cannot be set on a rule that has an audience; use audience_rules to replace its audience")
		}
		return "", false, fmt.Errorf("audience_id and conditions cannot both be set; set conditions to [] in the same update")
	}
	if hasAudienceRules(rules) {
		summary, everyone := targetingAudienceRulesSummary(rules)
		return summary, everyone, nil
	}
	if audienceID != "" {
		return audienceID, false, nil
	}
	if len(conditions) > 0 {
		formatted, err := targetingConditionsSummary(conditions)
		return formatted, false, err
	}
	return "Everyone", true, nil
}

func newTargetingDeleteCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:         "delete [id]",
		Annotations: withOperations(requiresConfirmation(), "delete-targeting-rule"),
		Short:       "Delete a targeting rule",
		Long:        "Permanently deletes a targeting rule. Active or scheduled rules require --force in addition to confirmation or --yes because deleting them may change which Offering customers see.",
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			id, err := requireID(rt, argAt(args, 0), "targeting rule", func() ([]PickerItem, error) {
				return targetingPickerItems(cmd, client, projectID)
			})
			if err != nil {
				return err
			}
			current, err := client.TargetingRules.Get(cmd.Context(), projectID, id)
			if err != nil {
				return err
			}
			if current.State != "inactive" && !force {
				return WithHint(
					fmt.Errorf("targeting rule %s is %s and may be serving customers; pass --force to delete it", id, current.State),
					"Deactivate it first, or pass --force after confirming this rule should be deleted.",
				)
			}
			if current.State != "inactive" {
				rt.Out.Warn("Deleting this rule may change which Offering customers see.")
			}
			if err := confirmOrAbort(rt, "Delete targeting rule "+id+"?"); err != nil {
				return err
			}
			if err := client.TargetingRules.Delete(cmd.Context(), projectID, id); err != nil {
				return err
			}
			rt.Out.Success("Deleted targeting rule " + id)
			return rt.Out.Render(map[string]any{"id": id, "deleted": true})
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "delete an active or scheduled targeting rule")
	return cmd
}

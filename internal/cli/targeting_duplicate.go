package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newTargetingDuplicateCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "get-targeting-rule", "create-targeting-rule"),
		Use:         "duplicate [id]",
		Short:       "Copy a targeting rule into a new inactive rule",
		Long:        "Copies a targeting rule into a new rule: its audience (saved audience, custom rules, or conditions), plus the Offering, placements, and schedule of an Offering rule, or the Flow, checkpoints, and frequency cap of a checkpoint rule. A checkpoint copy serves the same Flow, not a copy of it, and goes last at each checkpoint. It keeps the schedule only if the source is scheduled to start later. A checkpoint rule without a Flow, or with an experiment between Flows, cannot be copied. The copy is always inactive, also when the source is active, so it does not change what customers see.",
		Example:     "  rc targeting duplicate trle123\n  rc targeting duplicate trle123 --name 'US paywall, annual first'",
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("name") && name == "" {
				return fmt.Errorf("--name cannot be empty")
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
			source, err := client.TargetingRules.Get(cmd.Context(), projectID, id)
			if err != nil {
				return err
			}
			body, err := duplicateTargetingConfig(source)
			if err != nil {
				return err
			}
			if name != "" {
				body.DisplayName = name
			}
			copy, err := client.TargetingRules.Create(cmd.Context(), projectID, body)
			// Checkpoint rule names are unique in a project, so number further copies.
			for n := 2; name == "" && n <= maxDefaultCopyNames && isNameTaken(err); n++ {
				body.DisplayName = fmt.Sprintf("Copy of %s (%d)", source.DisplayName, n)
				copy, err = client.TargetingRules.Create(cmd.Context(), projectID, body)
			}
			if name == "" && isNameTaken(err) {
				return fmt.Errorf("%w. Pass --name to choose another name", err)
			}
			var apiErr *api.APIError
			if source.RuleType == "checkpoint" && api.IsParameterError(err) && errors.As(err, &apiErr) && apiErr.Param == "flow_id" {
				return WithHint(err, "The copy would serve the same Flow as the source. A rule with an experiment between Flows cannot be duplicated, because that Flow can belong to one rule only.")
			}
			if err != nil {
				return err
			}
			rt.Out.Success("Created inactive targeting rule " + copy.ID)
			rt.Out.Hint(`echo '{"state":"active"}' | rc targeting update ` + copy.ID + " --config - --yes")
			return renderTargetingShow(rt, copy)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name for the new rule (default: Copy of <source name>, numbered if that is taken)")
	return cmd
}

const maxDefaultCopyNames = 10

// startsLater reports whether a checkpoint rule still waits for its start date.
// Any other schedule is dropped from a copy, as the Dashboard does: an ended one
// would stop the copy from ever serving, also after it is made active.
func startsLater(source *api.TargetingRule) bool {
	schedule, _ := source.Schedule.(map[string]any)
	startDate, _ := schedule["start_date"].(string)
	start, err := time.Parse(time.RFC3339, startDate)
	return err == nil && source.State == "scheduled" && start.After(time.Now())
}

func isNameTaken(err error) bool {
	var apiErr *api.APIError
	return api.IsAlreadyExists(err) && errors.As(err, &apiErr) && apiErr.Param == "display_name"
}

func duplicateTargetingConfig(source *api.TargetingRule) (api.TargetingRuleCreate, error) {
	if source.RuleType == "checkpoint" {
		if source.FlowID == "" {
			return api.TargetingRuleCreate{}, fmt.Errorf("targeting rule %s has no Flow, so it cannot be duplicated; add a Flow to it first", source.ID)
		}
		// The API sends null for no cap, and omits a cap that it cannot read.
		if len(source.FrequencyCap) == 0 {
			return api.TargetingRuleCreate{}, fmt.Errorf("the API did not return the frequency cap of targeting rule %s, so the copy could deliver without a limit; set the cap again with rc targeting update, then duplicate the rule", source.ID)
		}
	}
	body := api.TargetingRuleCreate{
		RuleType:    source.RuleType,
		State:       "inactive",
		DisplayName: "Copy of " + source.DisplayName,
		OfferingID:  source.OfferingID,
		FlowID:      source.FlowID,
	}
	switch {
	// These rules also return the audience_id of a hidden audience, and the API
	// refuses both fields together.
	case hasAudienceRules(source.AudienceRules):
		body.AudienceRules = source.AudienceRules
	case source.AudienceID != nil:
		body.AudienceID = *source.AudienceID
	case len(source.Conditions) > 0:
		body.Conditions, _ = json.Marshal(source.Conditions)
	}
	if source.Schedule != nil && (source.RuleType != "checkpoint" || startsLater(source)) {
		body.Schedule, _ = json.Marshal(source.Schedule)
	}
	if source.Placements != nil {
		body.Placements, _ = json.Marshal(source.Placements)
	}
	if len(source.FrequencyCap) > 0 && string(source.FrequencyCap) != "null" {
		body.FrequencyCap = source.FrequencyCap
	}
	if source.RuleType == "checkpoint" {
		// Without positions the copy goes last, so the other rules keep their order.
		var checkpoints []struct {
			CheckpointID string `json:"checkpoint_id"`
		}
		raw, err := json.Marshal(source.Checkpoints)
		if err != nil {
			return body, err
		}
		if err := json.Unmarshal(raw, &checkpoints); err != nil {
			return body, fmt.Errorf("read checkpoints of rule %s: %w", source.ID, err)
		}
		if body.Checkpoints, err = json.Marshal(checkpoints); err != nil {
			return body, err
		}
	}
	return body, nil
}

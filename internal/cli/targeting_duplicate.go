package cli

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newTargetingDuplicateCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "get-targeting-rule", "create-targeting-rule"),
		Use:         "duplicate [id]",
		Short:       "Copy a targeting rule into a new inactive rule",
		Long:        "Copies a targeting rule into a new rule: its audience (saved audience, custom rules, or conditions) and schedule, plus the Offering and placements of an Offering rule, or the Flow, checkpoints, and frequency cap of a checkpoint rule. The copy serves the same Flow, not a copy of it, and goes last at each checkpoint. The copy is always inactive, also when the source is active, so it does not change what customers see.",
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
			if err != nil {
				return err
			}
			rt.Out.Success("Created inactive targeting rule " + copy.ID)
			rt.Out.Hint(`echo '{"state":"active"}' | rc targeting update ` + copy.ID + " --config - --yes")
			return renderTargetingShow(rt, copy)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name for the new rule (default: Copy of <source name>)")
	return cmd
}

func duplicateTargetingConfig(source *api.TargetingRule) (api.TargetingRuleCreate, error) {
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
	if source.Schedule != nil {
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

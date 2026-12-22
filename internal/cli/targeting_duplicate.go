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
		Short:       "Copy an Offering rule into a new inactive rule",
		Long:        "Copies an Offering targeting rule into a new rule: its Offering, audience (saved audience, custom rules, or conditions), schedule, and placements. The copy is always inactive, also when the source is active, so it does not change what customers see. Checkpoint rules cannot be copied.",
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
				return targetingPickerItems(cmd, client, projectID, "legacy")
			})
			if err != nil {
				return err
			}
			source, err := client.TargetingRules.Get(cmd.Context(), projectID, id)
			if err != nil {
				return err
			}
			if source.RuleType == "checkpoint" {
				return fmt.Errorf("targeting rule %s is a checkpoint rule; only Offering rules can be duplicated", source.ID)
			}
			body := duplicateTargetingConfig(source)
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

func duplicateTargetingConfig(source *api.TargetingRule) api.TargetingRuleCreate {
	body := api.TargetingRuleCreate{
		RuleType:    "legacy",
		State:       "inactive",
		DisplayName: "Copy of " + source.DisplayName,
		OfferingID:  source.OfferingID,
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
	return body
}

package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newTargetingDuplicateCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Annotations: withOperations(requiresConfirmationWhen("Only when the rule is scheduled, because the copy is then scheduled too."), "get-targeting-rule", "duplicate-targeting-rule"),
		Use:         "duplicate [id]",
		Short:       "Copy a targeting rule into a new rule",
		Long:        "Copies a targeting rule into a new rule: its audience (saved audience, custom rules, or conditions), plus the Offering, placements, and schedule of an Offering rule, or the Flow, checkpoints, and frequency cap of a checkpoint rule. A checkpoint copy goes last at each checkpoint and serves the same Flow, unless that Flow only serves an Offering: then the copy gets its own published Flow, so changing the Offering of one rule does not change the other. The copy is inactive, also when the source is active. Only the copy of a checkpoint rule that is scheduled to start later is scheduled too, for the same dates, so that needs confirmation. A rule with an experiment between Flows cannot be copied.",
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
			if source.State == "scheduled" {
				rt.Out.Notice("This rule is scheduled, so the copy is scheduled for the same dates and goes live without another step.")
				if err := confirmOrAbort(rt, "Duplicate scheduled targeting rule "+id+"?"); err != nil {
					return err
				}
			}
			var body api.DuplicateTargetingRuleRequest
			if name != "" {
				body.DisplayName = &name
			}
			copy, err := client.TargetingRules.Duplicate(cmd.Context(), projectID, id, body)
			if err != nil {
				return err
			}
			rt.Out.Success("Created " + copy.State + " targeting rule " + copy.ID)
			if copy.State == "inactive" {
				rt.Out.Hint(`echo '{"state":"active"}' | rc targeting update ` + copy.ID + " --config - --yes")
			}
			return renderTargetingShow(rt, copy)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name for the new rule (default: <source name> (copy))")
	return cmd
}

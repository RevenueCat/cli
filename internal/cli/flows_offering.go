package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

// optionalStepID leaves step_id out so the server picks the screen.
func optionalStepID(stepID string) *string {
	if stepID == "" {
		return nil
	}
	return &stepID
}

func newFlowsAttachCmd() *cobra.Command {
	var stepID string
	cmd := &cobra.Command{
		Use: "attach [flow-id] [offering-id]", Short: "Set the Offering on a Flow's paywall screen", Args: cobra.MaximumNArgs(2),
		Long: `Sets the Offering on a paywall screen of a Flow's draft: the fallback screen,
or the one named by --step-id. It takes effect on the next rc flows publish.

An Offering can be used by many Flows, but only one screen or paywall claims
it; the others only refer to it.

General Flows can be changed while published: the live screen stays as it is
until you publish, and the Offering is claimed then if it is free.

Paywall Flows must be unpublished first, because their Offering is shared with
the live screen. The screen claims the Offering straight away if it is free.`,
		Example: `  rc flows attach wf_abc ofrng_default
  rc flows attach wf_abc ofrng_default --step-id upsell`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			offeringID, err := requireID(rt, argAt(args, 1), "offering", func() ([]PickerItem, error) {
				return offeringPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			result, err := client.Flows.AttachOffering(cmd.Context(), projectID, flowID, api.AttachFlowOfferingRequest{
				OfferingID: offeringID,
				StepID:     optionalStepID(stepID),
			})
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Attached %s to step %s of %s", offeringID, result.StepID, flowID))
			if result.Claim != nil {
				switch *result.Claim {
				case api.FlowOfferingClaimReferenced:
					rt.Out.Warn("Another screen or paywall claims this Offering, so this screen only refers to it.")
				case api.FlowOfferingClaimOnPublish:
					rt.Out.Warn("Publishing claims this Offering if it is free; otherwise the screen only refers to it.")
				}
			}
			rt.Out.Success("Publish to apply: rc flows publish " + flowID)
			return rt.Out.Render(result)
		},
	}
	cmd.Flags().StringVar(&stepID, "step-id", "", "screen step to change (default: the fallback screen)")
	return cmd
}

func newFlowsDetachCmd() *cobra.Command {
	var stepID string
	cmd := &cobra.Command{
		Use: "detach [flow-id]", Short: "Remove the Offering from a Flow's paywall screen", Args: cobra.MaximumNArgs(1),
		Long: `Removes the Offering from a paywall screen of a Flow's draft: the fallback
screen, or the one named by --step-id.

A published Flow must be unpublished first: rc flows unpublish <flow-id>.
A Flow cannot be published while a paywall screen that needs an Offering has
none, so attach another one before publishing.`,
		Example: `  rc flows detach wf_abc
  rc flows detach wf_abc --step-id upsell`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			result, err := client.Flows.DetachOffering(cmd.Context(), projectID, flowID, api.DetachFlowOfferingRequest{
				StepID: optionalStepID(stepID),
			})
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Step %s of %s has no Offering", result.StepID, flowID))
			rt.Out.Warn("Attach another Offering before publishing: rc flows attach " + flowID + " <offering-id>")
			return rt.Out.Render(result)
		},
	}
	cmd.Flags().StringVar(&stepID, "step-id", "", "screen step to change (default: the fallback screen)")
	return cmd
}

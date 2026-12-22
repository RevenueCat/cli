package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

// A screen step holds its Offering twice: screen.offering_id is the paywall's
// claim, param_values.offering the step's reference. A claim is exclusive, a
// reference is not. The claim is shared with the published screen; only the
// reference is draft-only. Publishing a general Flow claims from the reference,
// a paywall Flow from screen.offering_id.

// What became of the claim on an attached Offering.
const (
	offeringClaimed    = "claimed"
	offeringReferenced = "referenced"
	offeringOnPublish  = "on_publish"
)

// flowScreenStep is the screen step an attach or detach acts on, kept as raw
// maps so that fields this CLI does not know survive the round trip.
type flowScreenStep struct {
	id     string
	step   map[string]any
	screen map[string]any
}

func (s flowScreenStep) claimed() string {
	id, _ := s.screen["offering_id"].(string)
	return id
}

func (s flowScreenStep) referenced() string {
	params, _ := s.step["param_values"].(map[string]any)
	offering, _ := params["offering"].(map[string]any)
	id, _ := offering["id"].(string)
	return id
}

// with returns the step with its reference set to ref, or removed when nil.
func (s flowScreenStep) with(ref map[string]any) map[string]any {
	step := maps.Clone(s.step)
	params, _ := step["param_values"].(map[string]any)
	params = maps.Clone(params)
	if params == nil {
		params = map[string]any{}
	}
	if ref == nil {
		delete(params, "offering")
	} else {
		params["offering"] = ref
	}
	step["param_values"] = params
	return step
}

// claiming also sets the screen's claim; an empty ID releases it.
func (s flowScreenStep) claiming(step map[string]any, offeringID string) map[string]any {
	screen := maps.Clone(s.screen)
	screen["offering_id"] = offeringID
	step["screen"] = screen
	return step
}

// referencing leaves the screen out, so the claim stays as it is.
func referencing(step map[string]any) map[string]any {
	delete(step, "screen")
	return step
}

func findFlowScreenStep(flow *api.Flow, stepID string) (flowScreenStep, error) {
	screens := map[string]flowScreenStep{}
	for id, raw := range flow.Steps {
		var step map[string]any
		// UseNumber keeps large integers intact when the step is saved back.
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&step); err != nil {
			return flowScreenStep{}, fmt.Errorf("read step %s: %w", id, err)
		}
		if screen, ok := step["screen"].(map[string]any); ok && step["type"] == "screen" {
			screens[id] = flowScreenStep{id: id, step: step, screen: screen}
		}
	}
	ids := slices.Sorted(maps.Keys(screens))
	if stepID == "" {
		_ = json.Unmarshal(flow.SingleStepFallbackID, &stepID)
	}
	if stepID == "" && len(ids) == 1 {
		stepID = ids[0]
	}
	if step, ok := screens[stepID]; ok {
		return step, nil
	}
	if len(ids) == 0 {
		return flowScreenStep{}, fmt.Errorf("flow %s has no paywall screen to hold an Offering", flow.ID)
	}
	err := fmt.Errorf("flow %s has no fallback screen; choose one with --step-id", flow.ID)
	if stepID != "" {
		err = fmt.Errorf("step %s is not a paywall screen of flow %s", stepID, flow.ID)
	}
	return flowScreenStep{}, WithHint(err, fmt.Sprintf("Screen steps: %v", ids))
}

// saveFlowStep saves one step and returns it as the server now has it.
func saveFlowStep(ctx context.Context, client *api.Client, projectID string, flow *api.Flow, stepID string, step map[string]any) (*api.Flow, flowScreenStep, error) {
	raw, err := json.Marshal(step)
	if err != nil {
		return nil, flowScreenStep{}, err
	}
	saved, err := client.Flows.Update(ctx, projectID, flow.ID, api.UpdateFlow{
		Revision:     flow.Revision,
		UpdatedSteps: map[string]json.RawMessage{stepID: raw},
	})
	if err != nil {
		return nil, flowScreenStep{}, err
	}
	after, err := findFlowScreenStep(saved, stepID)
	return saved, after, err
}

func getFlowForOffering(ctx context.Context, client *api.Client, projectID, flowID, stepID string) (*api.Flow, flowScreenStep, error) {
	flow, err := client.Flows.Get(ctx, projectID, flowID, api.FlowExpandSteps)
	if err != nil {
		return nil, flowScreenStep{}, err
	}
	if flow.Type == "web-funnel" {
		return nil, flowScreenStep{}, errors.New("web funnel Flows do not use Offerings on their screens")
	}
	step, err := findFlowScreenStep(flow, stepID)
	return flow, step, err
}

func isOfferingHeld(err error) bool {
	var apiErr *api.APIError
	return errors.As(err, &apiErr) && apiErr.Status == 409 && apiErr.Param == "offering_id"
}

func errUnpublishFirst(flowID, action string) error {
	return WithHint(
		fmt.Errorf("flow %s is published, so the Offering on this screen cannot be %s", flowID, action),
		fmt.Sprintf("Run rc flows unpublish %s, retry this command, then rc flows publish %s.", flowID, flowID),
	)
}

type flowOfferingResult struct {
	FlowID     string `json:"flow_id"`
	StepID     string `json:"step_id"`
	OfferingID string `json:"offering_id"`
	Revision   int    `json:"revision"`
	Claim      string `json:"claim,omitempty"`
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
			offering, err := client.Offerings.Get(cmd.Context(), projectID, offeringID)
			if err != nil {
				return err
			}
			flow, target, err := getFlowForOffering(cmd.Context(), client, projectID, flowID, stepID)
			if err != nil {
				return err
			}
			ref := map[string]any{"type": "offering", "id": offering.ID, "identifier": offering.LookupKey}

			attach := attachToGeneralFlow
			if flow.Type == "paywall" {
				attach = attachToPaywallFlow
			}
			saved, after, claim, err := attach(cmd.Context(), client, projectID, flow, target, ref)
			if err != nil {
				return err
			}
			// Some saves succeed and keep the old Offering, so trust only what came back.
			if after.referenced() != offering.ID {
				return fmt.Errorf("the save succeeded but step %s still does not use Offering %s", target.id, offering.ID)
			}
			rt.Out.Success(fmt.Sprintf("Attached %s to step %s of %s", offering.ID, target.id, flowID))
			switch claim {
			case offeringReferenced:
				rt.Out.Warn("Another screen or paywall claims this Offering, so this screen only refers to it.")
			case offeringOnPublish:
				rt.Out.Warn("Publishing claims this Offering if it is free; otherwise the screen only refers to it.")
			}
			rt.Out.Success("Publish to apply: rc flows publish " + flowID)
			return rt.Out.Render(flowOfferingResult{flowID, target.id, offering.ID, saved.Revision, claim})
		},
	}
	cmd.Flags().StringVar(&stepID, "step-id", "", "screen step to change (default: the fallback screen)")
	return cmd
}

// attachToGeneralFlow writes only the reference, so a published screen is left
// alone; publishing claims the Offering if it is free.
func attachToGeneralFlow(ctx context.Context, client *api.Client, projectID string, flow *api.Flow, target flowScreenStep, ref map[string]any) (*api.Flow, flowScreenStep, string, error) {
	// An unpublished screen can give up its old claim now; otherwise it would
	// keep it when the new Offering turns out to be claimed elsewhere.
	if flow.PublishedAt == nil && target.claimed() != "" && target.claimed() != ref["id"] {
		released, err := releaseFlowClaim(ctx, client, projectID, flow, target)
		if err != nil {
			return nil, flowScreenStep{}, "", err
		}
		flow = released
	}
	saved, after, err := saveFlowReference(ctx, client, projectID, flow, target, ref)
	return saved, after, offeringOnPublish, err
}

// attachToPaywallFlow claims the Offering, or only refers to it when it is
// claimed elsewhere.
func attachToPaywallFlow(ctx context.Context, client *api.Client, projectID string, flow *api.Flow, target flowScreenStep, ref map[string]any) (*api.Flow, flowScreenStep, string, error) {
	if flow.PublishedAt != nil {
		return nil, flowScreenStep{}, "", errUnpublishFirst(flow.ID, "changed")
	}
	offeringID, _ := ref["id"].(string)
	saved, after, err := saveFlowStep(ctx, client, projectID, flow, target.id, target.claiming(target.with(ref), offeringID))
	if !isOfferingHeld(err) {
		return saved, after, offeringClaimed, err
	}
	// The server keeps a screen's old claim over a new reference, so release it.
	if target.claimed() != "" && target.claimed() != offeringID {
		if flow, err = releaseFlowClaim(ctx, client, projectID, flow, target); err != nil {
			return nil, flowScreenStep{}, "", err
		}
	}
	saved, after, err = saveFlowReference(ctx, client, projectID, flow, target, ref)
	return saved, after, offeringReferenced, err
}

func releaseFlowClaim(ctx context.Context, client *api.Client, projectID string, flow *api.Flow, target flowScreenStep) (*api.Flow, error) {
	released, after, err := saveFlowStep(ctx, client, projectID, flow, target.id, target.claiming(target.with(nil), ""))
	if err == nil && after.claimed() != "" {
		err = fmt.Errorf("the save succeeded but step %s still claims Offering %s", target.id, after.claimed())
	}
	return released, err
}

func saveFlowReference(ctx context.Context, client *api.Client, projectID string, flow *api.Flow, target flowScreenStep, ref map[string]any) (*api.Flow, flowScreenStep, error) {
	saved, after, err := saveFlowStep(ctx, client, projectID, flow, target.id, referencing(target.with(ref)))
	if err != nil {
		return nil, flowScreenStep{}, WithHint(err, "Step "+target.id+" may now have no Offering; re-run this command to set it.")
	}
	return saved, after, nil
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
			flow, target, err := getFlowForOffering(cmd.Context(), client, projectID, flowID, stepID)
			if err != nil {
				return err
			}
			if flow.PublishedAt != nil {
				return errUnpublishFirst(flowID, "removed")
			}
			claimed, offeringID := target.claimed(), target.referenced()
			if claimed != "" {
				offeringID = claimed
			}
			if offeringID == "" {
				return fmt.Errorf("step %s of flow %s has no Offering", target.id, flowID)
			}
			step := referencing(target.with(nil))
			if claimed != "" {
				step = target.claiming(step, "")
			}
			saved, after, err := saveFlowStep(cmd.Context(), client, projectID, flow, target.id, step)
			if err != nil {
				return err
			}
			if after.referenced() != "" || after.claimed() != "" {
				return fmt.Errorf("the save succeeded but step %s still has an Offering", target.id)
			}
			rt.Out.Success(fmt.Sprintf("Removed %s from step %s of %s", offeringID, target.id, flowID))
			rt.Out.Warn("Attach another Offering before publishing: rc flows attach " + flowID + " <offering-id>")
			return rt.Out.Render(flowOfferingResult{flowID, target.id, offeringID, saved.Revision, ""})
		},
	}
	cmd.Flags().StringVar(&stepID, "step-id", "", "screen step to change (default: the fallback screen)")
	return cmd
}

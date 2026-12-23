package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

const maxFlowConfigBytes = 5 << 20

var flowCreateTypes = []string{"paywall", "web-funnel", "general"}

// resolveFlowTarget returns the runtime, API client, project and Flow ID a flows command acts on, prompting for the Flow when none is given.
func resolveFlowTarget(cmd *cobra.Command, args []string) (rt *Runtime, client *api.Client, projectID, flowID string, err error) {
	rt = RuntimeFrom(cmd.Context())
	if projectID, err = requireProject(rt); err != nil {
		return nil, nil, "", "", err
	}
	if client, err = rt.API(); err != nil {
		return nil, nil, "", "", err
	}
	flowID, err = requireID(rt, argAt(args, 0), "flow", func() ([]PickerItem, error) {
		return flowPickerItems(cmd.Context(), client, projectID)
	})
	if err != nil {
		return nil, nil, "", "", err
	}
	return rt, client, projectID, flowID, nil
}

func newFlowsShowCmd() *cobra.Command {
	var published bool
	op := GetFlowBinding
	op.Call = func(t operationTarget, args []string, input struct{}) (*api.Flow, error) {
		if published {
			return t.client.Flows.GetPublished(t.Ctx, t.project, args[0])
		}
		return t.client.Flows.GetWithSteps(t.Ctx, t.project, args[0])
	}
	cmd := apiShow(op).WithPicker(resourcePicker("flow", flowPickerItems))
	cmd.Command.Aliases = []string{"get"}
	cmd.Command.Short = "Show a Flow's editable draft or published version"
	cmd.Command.Long = "Shows the editable draft by default. Pass --published to show what customers are served: the published steps and settings, without custom_parameters, which has no published copy. Fails for a Flow that was never published."
	cmd.Command.Example = `  rc flows show wf_abc
  rc flows show wf_abc --json
  rc flows show wf_abc --published --json`
	cmd.Command.Flags().BoolVar(&published, "published", false, "show the published version instead of the draft")
	return cmd.Command
}

func newFlowsExportCmd() *cobra.Command {
	var path string
	var published bool
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "get-flow"),
		Use:         "export [id]", Short: "Export a Flow update to a JSON file", Args: cobra.MaximumNArgs(1),
		Long: "Writes the current revision, settings, and updated_steps for use with flows update --config. Steps omitted from updated_steps are preserved. Add IDs to deleted_step_ids to remove them. Pass --published to export the published steps and settings instead of the draft; the revision is still the draft's, so applying the file with flows update restores the published version.",
		Example: `  rc flows export wf_abc --output flow.json
  rc flows export wf_abc --output live.json --published
  rc flows update wf_abc --config flow.json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			fetch := client.Flows.GetWithSteps
			if published {
				fetch = client.Flows.GetPublished
			}
			draft, err := fetch(cmd.Context(), projectID, flowID)
			if err != nil {
				return err
			}
			body := api.UpdateFlow{FlowSettings: draft.FlowSettings, Revision: draft.Revision, UpdatedSteps: draft.Steps}
			data, err := json.MarshalIndent(body, "", "  ")
			if err != nil {
				return err
			}
			if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
				return err
			}
			return rt.Out.Render(struct {
				Path     string `json:"path"`
				FlowID   string `json:"flow_id"`
				Revision int    `json:"revision"`
			}{path, draft.ID, draft.Revision})
		},
	}
	cmd.Flags().StringVar(&path, "output", "", "write the editable update to this file")
	cmd.Flags().BoolVar(&published, "published", false, "export the published version instead of the draft")
	_ = cmd.MarkFlagRequired("output")
	return cmd
}

// renderFlowSaved prints only the id and revision in human mode; --json keeps the full Flow.
func renderFlowSaved(rt *Runtime, flow *api.Flow) error {
	if rt.Out.IsJSON() {
		return rt.Out.Render(flow)
	}
	return rt.Out.Render(struct {
		ID       string `json:"id"`
		Revision int    `json:"revision"`
	}{flow.ID, flow.Revision})
}

func newFlowsUpdateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "update-flow"),
		Use:         "update [id]", Short: "Save changes to a Flow draft", Args: cobra.MaximumNArgs(1),
		Long: "Saves settings and step changes atomically. The config must include the revision from flows export or flows show. Omitted steps are preserved; deleted_step_ids removes steps explicitly. A stale revision fails without saving. Does not publish. For prompt-based edits, use rc flows edit.",
		Example: `  rc flows update wf_abc --config flow.json
  cat flow.json | rc flows update wf_abc --config -`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// The pointer tells an omitted revision from 0, which the API accepts for a never-saved Flow.
			var input struct {
				api.UpdateFlow
				Revision *int `json:"revision"`
			}
			if err := readJSONConfigWithLimit(config, &input, maxFlowConfigBytes); err != nil {
				return err
			}
			if input.Revision == nil {
				return WithHint(errors.New("config must include revision"), "Get it with: rc flows export <id> --output flow.json")
			}
			body := input.UpdateFlow
			body.Revision = *input.Revision
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			flow, err := client.Flows.Update(cmd.Context(), projectID, flowID, body)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Saved draft of %s", flow.ID))
			return renderFlowSaved(rt, flow)
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "JSON update file, or - for stdin (up to 5 MiB)")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

func newFlowsCreateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "create-flow"),
		Use:         "create", Short: "Create an unpublished Flow from JSON", Args: cobra.NoArgs,
		Long: "Creates a draft with display_name, type (paywall, web-funnel or general; both required), optional settings, and steps keyed by step ID. A paywall Flow needs single_step_fallback_id, the purchase screen: its paywall's Offering is where the Flow is served, and SDKs without Flow support show that screen. Does not publish. To design the screens from a prompt instead of writing steps, create the Flow with only display_name and type, then run rc flows edit <flow-id> --prompt.",
		Example: `  rc flows create --config flow.json
  cat flow.json | rc flows create --config -
  echo '{"display_name":"Onboarding","type":"paywall"}' | rc flows create --config -`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var body api.CreateFlow
			if err := readJSONConfigWithLimit(config, &body, maxFlowConfigBytes); err != nil {
				return err
			}
			if !slices.Contains(flowCreateTypes, body.Type) {
				return fmt.Errorf("config type is required: one of paywall, web-funnel or general")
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
			flow, err := client.Flows.Create(cmd.Context(), projectID, body)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Created %s", flow.ID))
			return renderFlowSaved(rt, flow)
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "JSON flow file, or - for stdin (up to 5 MiB)")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

func newFlowsDuplicateCmd() *cobra.Command {
	op := DuplicateFlowFlags{
		DisplayName: Rename("name"),
	}.Binding()
	// Like an omitted name, --name= lets the server name the copy.
	duplicate := op.Call
	op.Call = func(t operationTarget, args []string, body api.DuplicateFlow) (*api.Flow, error) {
		if body.DisplayName != nil && *body.DisplayName == "" {
			body.DisplayName = nil
		}
		return duplicate(t, args, body)
	}
	cmd := bindOperation("duplicate", op, operationPolicy{unconfirmedWrite: true}).WithPicker(resourcePicker("flow", flowPickerItems))
	cmd.Command.Short = "Duplicate a Flow into an unpublished draft"
	cmd.Command.Example = `  rc flows duplicate wf_abc --name "Onboarding copy"`
	cmd.Render = func(t operationTarget, flow *api.Flow) error {
		t.Out.Success(fmt.Sprintf("Duplicated %s as %s", t.id, flow.ID))
		return renderFlowSaved(t.Runtime, flow)
	}
	return cmd.Command
}

// flowValidationRows lists flow-level issues first, then step issues ordered by step ID.
func flowValidationRows(v *api.FlowValidation) [][]string {
	var rows [][]string
	for _, i := range v.FlowIssues {
		rows = append(rows, []string{string(i.Severity), "", "", i.Message})
	}
	for _, id := range slices.Sorted(maps.Keys(v.StepIssues)) {
		for _, i := range v.StepIssues[id] {
			rows = append(rows, []string{string(i.Severity), id, derefStr(i.ComponentID), i.Message})
		}
	}
	return rows
}

func newFlowsValidateCmd() *cobra.Command {
	var revision int
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "validate-flow"),
		Use:         "validate [id]", Short: "Validate a saved Flow draft", Args: cobra.MaximumNArgs(1),
		Long: "Returns flow issues and step issues for the saved draft. Returns a nonzero exit status when the draft is invalid. Does not save or publish.",
		Example: `  rc flows validate wf_abc
  rc flows validate wf_abc --revision 4`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			var body api.ValidateFlow
			if cmd.Flags().Changed("revision") {
				rev := int64(revision)
				body.Revision = &rev
			}
			validation, err := client.Flows.Validate(cmd.Context(), projectID, flowID, body)
			if err != nil {
				return err
			}
			rows := flowValidationRows(validation)
			if validation.Valid && len(rows) == 0 {
				if rt.Out.IsJSON() {
					return rt.Out.Render(validation)
				}
				rt.Out.Success("Flow is valid")
				return nil
			}
			if err := rt.Out.RenderTable(output.Table{
				Columns: []string{"SEVERITY", "STEP", "COMPONENT", "MESSAGE"},
				Rows:    rows,
				Raw:     validation,
			}); err != nil {
				return err
			}
			if !validation.Valid {
				return &SilentExitError{Code: 1}
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&revision, "revision", 0, "require this draft revision")
	return cmd
}

func newFlowsPublishCmd() *cobra.Command {
	var revision int
	cmd := &cobra.Command{
		Use: "publish [id]", Short: "Publish a Flow draft", Args: cobra.MaximumNArgs(1),
		Annotations: withOperations(requiresConfirmation(), "publish-flow"),
		Long: `Publishes the saved draft, making it live for customers immediately.

This changes what customers see. Validate the draft and get the user's approval
before publishing. Pass --revision to publish only that revision: if the draft
was saved since, nothing is published. Without it, the current draft is published.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc flows publish wf_abc
  rc flows publish wf_abc --revision 4 --yes --no-input --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			var body api.PublishFlow
			if cmd.Flags().Changed("revision") {
				rev := int64(revision)
				body.Revision = &rev
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Publish flow %q?", flowID)); err != nil {
				return err
			}
			flow, err := client.Flows.Publish(cmd.Context(), projectID, flowID, body)
			if err != nil {
				return withFlowPublishHint(err, flowID)
			}
			rt.Out.Success(fmt.Sprintf("Published %s", flow.ID))
			for _, id := range slices.Sorted(maps.Keys(flow.StepWarnings)) {
				for _, warning := range flow.StepWarnings[id] {
					rt.Out.Warn(fmt.Sprintf("Step %s: %s", id, warning.Message))
				}
			}
			return renderFlowSaved(rt, flow)
		},
	}
	cmd.Flags().IntVar(&revision, "revision", 0, "publish only if the draft is at this revision")
	return cmd
}

func newFlowsUnpublishCmd() *cobra.Command {
	op := UnpublishFlowBinding
	call := op.Call
	op.Call = func(t operationTarget, args []string, input struct{}) (*api.Flow, error) {
		result, err := call(t, args, input)
		if err != nil {
			return nil, withFlowInUseHint(err)
		}
		return result, nil
	}
	cmd := bindOperation("unpublish", op, operationPolicy{confirm: func(t operationTarget) string { return fmt.Sprintf("Unpublish flow %q?", t.id) }}).WithPicker(resourcePicker("flow", flowPickerItems))
	cmd.Command.Short = "Unpublish a Flow"
	cmd.Command.Long = `Takes a published Flow offline so customers stop seeing it. The draft is kept,
and you can publish it again with rc flows publish.

Unpublishing is refused while the Flow is used by an active or scheduled
Checkpoint rule, or as an experiment target.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`
	cmd.Command.Example = `  rc flows unpublish wf_abc
  rc flows unpublish wf_abc --yes --no-input --json`
	cmd.Render = func(t operationTarget, result *api.Flow) error {
		t.Out.Success(fmt.Sprintf("Unpublished %s", result.ID))
		return t.Out.Render(result)
	}
	return cmd.Command
}

func newFlowsDeleteCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use: "delete [id]", Short: "Delete a Flow", Args: cobra.MaximumNArgs(1),
		Annotations: withOperations(requiresConfirmation(), "delete-flow"),
		Long: `Permanently deletes a Flow, including its draft and published versions.
Experiments running on the Flow are stopped.

Reversibility: irreversible. Recreate the Flow if it is deleted.

A published Flow refuses to delete unless --force is passed — --yes alone is not
enough. It may be serving customers; get explicit consent from the user first.
The published check is made just before deleting, not atomically, so a Flow
published in between is still deleted.
Deleting is also refused while an active or scheduled Checkpoint rule uses the
Flow, or it is the target of an experiment variant in a published Flow.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc flows delete wf_old --yes
  rc flows delete wf_live --force --yes`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			flow, err := client.Flows.Get(cmd.Context(), projectID, flowID)
			if err != nil {
				return err
			}
			if flow.PublishedAt != nil {
				if !force {
					return WithHint(
						fmt.Errorf("flow %s is published — customers may be seeing it", flowID),
						"Deletion is irreversible. Unpublish it first (rc flows unpublish "+flowID+"), or re-run with --force after the user explicitly confirms this flow should be destroyed.",
					)
				}
				rt.Out.Warn("This flow is published — customers may be seeing it.")
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Permanently delete flow %q?", flowID)); err != nil {
				return err
			}
			if err := client.Flows.Delete(cmd.Context(), projectID, flowID); err != nil {
				return withFlowInUseHint(err)
			}
			rt.Out.Success(fmt.Sprintf("Deleted %s", flowID))
			return rt.Out.Render(map[string]any{"ok": true, "id": flowID})
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "delete even when the flow is published")
	return cmd
}

func withFlowInUseHint(err error) error {
	var apiErr *api.APIError
	if errors.As(err, &apiErr) && apiErr.Status == 422 {
		return WithHint(err, "Remove the Flow from its Checkpoint rules or experiments first, then retry.")
	}
	return err
}

func withFlowPublishHint(err error, flowID string) error {
	var apiErr *api.APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	switch apiErr.Status {
	case 409:
		return WithHint(err, "The draft changed since that revision. Check it with: rc flows show "+flowID)
	case 422:
		return WithHint(err, "See what to fix with: rc flows validate "+flowID)
	}
	return err
}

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
	cmd := &cobra.Command{
		Use: "show [id]", Aliases: []string{"get"}, Short: "Show a Flow's editable draft or published version", Args: cobra.MaximumNArgs(1),
		Long: "Shows the editable draft by default. Pass --published to show the version that is live for customers.",
		Example: `  rc flows show wf_abc
  rc flows show wf_abc --json
  rc flows show wf_abc --published --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			if published {
				flow, err := client.Flows.GetWithVersions(cmd.Context(), projectID, flowID)
				if err != nil {
					return err
				}
				if flow.Versions == nil || flow.Versions.Published == nil {
					return errors.New("flow has never been published")
				}
				return rt.Out.Render(flow.Versions.Published)
			}
			draft, err := client.Flows.Get(cmd.Context(), projectID, flowID, api.FlowExpandSteps)
			if err != nil {
				return err
			}
			return rt.Out.Render(draft)
		},
	}
	cmd.Flags().BoolVar(&published, "published", false, "show the published version instead of the draft")
	return cmd
}

func newFlowsExportCmd() *cobra.Command {
	var path string
	var published bool
	cmd := &cobra.Command{
		Use: "export [id]", Short: "Export a Flow update to a JSON file", Args: cobra.MaximumNArgs(1),
		Long: "Writes the current revision, settings, and updated_steps for use with flows update --config. Steps omitted from updated_steps are preserved. Add IDs to deleted_step_ids to remove them. Pass --published to export the published version instead of the draft.",
		Example: `  rc flows export wf_abc --output flow.json
  rc flows export wf_abc --output published.json --published
  rc flows update wf_abc --config flow.json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			var body api.UpdateFlow
			var revision int
			var id string
			if published {
				flow, err := client.Flows.GetWithVersions(cmd.Context(), projectID, flowID)
				if err != nil {
					return err
				}
				if flow.Versions == nil || flow.Versions.Published == nil {
					return errors.New("flow has never been published")
				}
				var err2 error
				body, err2 = flow.Versions.PublishedUpdateFlow()
				if err2 != nil {
					return err2
				}
				revision = int(flow.Versions.Published.Revision)
				id = flow.ID
			} else {
				draft, err := client.Flows.Get(cmd.Context(), projectID, flowID, api.FlowExpandSteps)
				if err != nil {
					return err
				}
				body = api.UpdateFlow{FlowSettings: draft.FlowSettings, Revision: draft.Revision, UpdatedSteps: draft.Steps}
				revision = draft.Revision
				id = draft.ID
			}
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
			}{path, id, revision})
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
		Use: "update [id]", Short: "Save changes to a Flow draft", Args: cobra.MaximumNArgs(1),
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
		Use: "create", Short: "Create an unpublished Flow from JSON", Args: cobra.NoArgs,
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
	var name string
	cmd := &cobra.Command{
		Use: "duplicate [id]", Short: "Duplicate a Flow into an unpublished draft", Args: cobra.MaximumNArgs(1),
		Example: `  rc flows duplicate wf_abc --name "Onboarding copy"`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			var body api.DuplicateFlow
			if name != "" {
				body.DisplayName = &name
			}
			flow, err := client.Flows.Duplicate(cmd.Context(), projectID, flowID, body)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Duplicated %s as %s", flowID, flow.ID))
			return renderFlowSaved(rt, flow)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name of the duplicate")
	return cmd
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
		Use: "validate [id]", Short: "Validate a saved Flow draft", Args: cobra.MaximumNArgs(1),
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
		Annotations: requiresConfirmation(),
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

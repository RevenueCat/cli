package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newFlowsDiscardDraftCmd() *cobra.Command {
	var revision int
	cmd := &cobra.Command{
		Use: "discard-draft [id]", Short: "Discard a Flow's unpublished changes", Args: cobra.MaximumNArgs(1),
		Annotations: withOperations(requiresConfirmation(), "discard-flow-draft"),
		Long: `Puts the draft's steps and screens back to the published ones. What customers
see does not change. The Flow's name, metadata, custom parameters and max width
are not reverted. A Flow that is not published is refused.

Pass --revision to discard only that revision: if the draft is at another
revision, nothing changes. Discarding sets the revision back to the published
one, so later edits reuse revision numbers: read the Flow again before you pass
--revision.

Reversibility: irreversible. To keep the draft, save it first with
rc flows versions save.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc flows discard-draft wf_abc
  rc flows discard-draft wf_abc --revision 4 --yes --no-input --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Discard the unpublished changes of flow %q? This can't be undone. Its name, metadata, custom parameters and max width are not reverted.", flowID)); err != nil {
				return err
			}
			flow, err := client.Flows.DiscardDraft(cmd.Context(), projectID, flowID, api.DiscardFlowDraftRequest{Revision: changedRevision(cmd, revision)})
			if err != nil {
				return withStaleDraftHint(err, flowID)
			}
			rt.Out.Success(fmt.Sprintf("Discarded the draft changes of %s", flow.ID))
			return renderFlowSaved(rt, flow)
		},
	}
	cmd.Flags().IntVar(&revision, "revision", 0, "discard only if the draft is at this revision")
	return cmd
}

func newFlowsVersionsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "versions",
		Aliases: []string{"version"},
		Short:   "Save and restore versions of a Flow",
		Long: `A version is a saved copy of a Flow's draft. Each publish also saves one, named
Published.`,
		Example: `  rc flows versions list wf_abc
  rc flows versions save wf_abc --name "Before the redesign"`,
	}
	cmd.AddCommand(newFlowsVersionsListCmd(), newFlowsVersionsSaveCmd(), newFlowsVersionsRestoreCmd())
	return cmd
}

func newFlowsVersionsListCmd() *cobra.Command {
	cmd := fromAPI(ListFlowVersionsBinding).WithPicker("list [flow-id]", resourcePicker("flow", flowPickerItems))
	cmd.Command.Short = "List a Flow's saved versions, newest first"
	cmd.Command.Example = `  rc flows versions list wf_abc
  rc flows versions list wf_abc --json | jq '.data.items[] | {id, name}'`
	cmd.SetRows([]string{"ID", "NAME", "CREATED"}, func(v api.SavedFlowVersion) []string {
		return []string{v.ID, v.Name, formatVersionTime(v.CreatedAt)}
	})
	return cmd.Command
}

func newFlowsVersionsSaveCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use: "save [flow-id]", Short: "Save a Flow's draft as a version", Args: cobra.MaximumNArgs(1),
		Annotations: withOperations(nil, "create-flow-version"),
		Long: `Saves the current draft as a named version, which rc flows versions restore can
bring back. The draft and the published Flow do not change.`,
		Example: `  rc flows versions save wf_abc --name "Before the redesign"`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			version, err := client.Flows.SaveVersion(cmd.Context(), projectID, flowID, api.CreateFlowVersionRequest{Name: name})
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Saved the draft of %s as %s", flowID, version.ID))
			return rt.Out.Render(version)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name of the version (up to 255 characters)")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func newFlowsVersionsRestoreCmd() *cobra.Command {
	var revision int
	cmd := &cobra.Command{
		Use: "restore [flow-id] [version-id]", Short: "Replace a Flow's draft with a saved version", Args: cobra.MaximumNArgs(2),
		Annotations: withOperations(requiresConfirmation(), "restore-flow-version"),
		Long: `Replaces the current draft with a saved version, including the Flow's name,
metadata, custom parameters and max width.

Customers see the restored screens after the next rc flows publish. The name,
metadata and max width of a published Flow can change for them right away.

Pass --revision to overwrite only that revision: if the draft is at another
revision, nothing changes. Read the Flow again first if its draft was discarded,
because later edits reuse revision numbers.

Reversibility: the current draft is overwritten without a backup. To keep it,
save it first with rc flows versions save.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc flows versions restore wf_abc wfv_abc
  rc flows versions restore wf_abc wfv_abc --revision 4 --yes --no-input --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, flowID, err := resolveFlowTarget(cmd, args)
			if err != nil {
				return err
			}
			versionID, err := requireID(rt, argAt(args, 1), "version", func() ([]PickerItem, error) {
				return flowVersionPickerItems(cmd.Context(), client, projectID, flowID)
			})
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Replace the draft of flow %q with version %q? The current draft is overwritten without a backup. To keep it, save it first with: rc flows versions save %s --name <name>", flowID, versionID, flowID)); err != nil {
				return err
			}
			flow, err := client.Flows.RestoreVersion(cmd.Context(), projectID, flowID, versionID, api.RestoreFlowVersionRequest{Revision: changedRevision(cmd, revision)})
			if err != nil {
				return withStaleDraftHint(err, flowID)
			}
			rt.Out.Success(fmt.Sprintf("Restored %s to the draft of %s", versionID, flow.ID))
			return renderFlowSaved(rt, flow)
		},
	}
	cmd.Flags().IntVar(&revision, "revision", 0, "restore only if the draft is at this revision")
	return cmd
}

func flowVersionPickerItems(ctx context.Context, client *api.Client, projectID, flowID string) ([]PickerItem, error) {
	page, err := pickerPage(client.Flows.Versions(ctx, projectID, flowID, pickerListOptions))
	if err != nil {
		return nil, err
	}
	items := make([]PickerItem, len(page.Items))
	for i, v := range page.Items {
		items[i] = PickerItem{ID: v.ID, Label: fmt.Sprintf("%s  (%s, %s)", v.Name, formatVersionTime(v.CreatedAt), v.ID)}
	}
	return items, nil
}

// formatVersionTime includes the time, because every publish saves a version with the same name.
func formatVersionTime(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04 MST")
}

// changedRevision tells an omitted --revision from 0, a valid revision.
func changedRevision(cmd *cobra.Command, revision int) *int {
	if !cmd.Flags().Changed("revision") {
		return nil
	}
	return &revision
}

func withStaleDraftHint(err error, flowID string) error {
	var apiErr *api.APIError
	if errors.As(err, &apiErr) && apiErr.Status == 409 {
		return WithHint(err, "The draft changed since that revision. Check it with: rc flows show "+flowID)
	}
	return err
}

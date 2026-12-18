package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newFlowsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "flows",
		Aliases: []string{"flow"},
		Short:   "Manage Flows (paywalls, web funnels, and multi-step experiences)",
		Long: `A Flow is a multi-step experience built in RevenueCat.

  paywall      Served through the Offering its fallback screen's paywall
               belongs to; no targeting rule needed.
  web-funnel   Runs on the web, on its own.
  general      Shown at a Checkpoint through a Checkpoint rule (rc targeting).`,
		Example: `  rc flows list
  rc flows list --type paywall`,
	}
	cmd.AddCommand(newFlowsListCmd())
	cmd.AddCommand(newFlowsShowCmd(), newFlowsExportCmd(), newFlowsUpdateCmd(),
		newFlowsCreateCmd(), newFlowsDuplicateCmd(), newFlowsValidateCmd(), newFlowsPublishCmd(), newFlowsUnpublishCmd(), newFlowsDeleteCmd(), newFlowsEditCmd())
	return cmd
}

func newFlowsListCmd() *cobra.Command {
	var opts api.FlowListOptions
	cmd := filteredList(ListFlowsBinding, func(t operationTarget, o api.ListOptions) (*api.Page[api.Flow], error) {
		opts.ListOptions = o
		return t.client.Flows.List(t.Ctx, t.project, opts)
	})
	cmd.Command.Short = "List Flows"
	cmd.Command.Long = `Lists the project's Flows with their type and whether they are published.`
	cmd.Command.Example = `  rc flows list
  rc flows list --type paywall --type web-funnel
  rc flows list --exclude-type general --json | jq '.data.items[].name'`
	cmd.Command.Flags().StringSliceVar(&opts.Type, "type", nil, "only these types: paywall, web-funnel, general (repeatable)")
	cmd.Command.Flags().StringSliceVar(&opts.ExcludeType, "exclude-type", nil, "every type except these (repeatable)")
	cmd.Command.MarkFlagsMutuallyExclusive("type", "exclude-type")
	cmd.SetRows([]string{"ID", "NAME", "TYPE", "PUBLISHED", "CREATED"}, func(f api.Flow) []string {
		return []string{f.ID, f.Name, f.Type, flowPublishState(f), formatMillis(int64(f.CreatedAt))}
	})
	ListFlowsFlags{Type: Handwritten("type"), ExcludeType: Handwritten("exclude-type")}.Register(cmd.Command)
	return cmd.Command
}

func flowPublishState(f api.Flow) string {
	switch {
	case f.PublishedAt == nil:
		return "never"
	case f.HasUnpublishedChanges:
		return formatMillis(int64(*f.PublishedAt)) + " (draft changes)"
	default:
		return formatMillis(int64(*f.PublishedAt))
	}
}

func flowPickerItems(ctx context.Context, client *api.Client, projectID string) ([]PickerItem, error) {
	page, err := pickerPage(client.Flows.List(ctx, projectID, api.FlowListOptions{ListOptions: pickerListOptions}))
	if err != nil {
		return nil, err
	}
	items := make([]PickerItem, len(page.Items))
	for i, f := range page.Items {
		items[i] = PickerItem{ID: f.ID, Label: fmt.Sprintf("%s  (%s)", f.Name, f.Type)}
	}
	return items, nil
}

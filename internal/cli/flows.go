package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newFlowsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "flows",
		Aliases: []string{"flow"},
		// Hidden from --help until Checkpoint rules roll out.
		Annotations: map[string]string{annotationSurface: surfaceExperimental},
		Short:       "View and duplicate Flows (paywalls, web funnels, and multi-step experiences)",
		Long: `A Flow is a paywall, web funnel, or other multi-step experience built in the
RevenueCat dashboard. Checkpoint rules decide which Flow a customer sees.`,
		Example: `  rc flows list
  rc flows list --type paywall
  rc flows duplicate wf_123 --name "Onboarding copy"`,
	}
	cmd.AddCommand(newFlowsListCmd(), newFlowsDuplicateCmd())
	return cmd
}

func newFlowsListCmd() *cobra.Command {
	var opts api.FlowListOptions
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List Flows",
		Long:  `Lists the project's Flows with their type and whether they are published.`,
		Example: `  rc flows list
  rc flows list --type paywall --type web-funnel
  rc flows list --exclude-type general --json | jq '.data.items[].name'`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			page, err := client.Flows.List(cmd.Context(), projectID, opts)
			if err != nil {
				return err
			}

			rows := make([][]string, 0, len(page.Items))
			for _, f := range page.Items {
				rows = append(rows, []string{f.ID, f.Name, f.Type, flowPublishState(f), formatMillis(int64(f.CreatedAt))})
			}
			if err := rt.Out.RenderTable(output.Table{
				Columns: []string{"ID", "NAME", "TYPE", "PUBLISHED", "CREATED"},
				Rows:    rows,
				Raw:     page,
			}); err != nil {
				return err
			}
			hintMoreResults(rt, page)
			return nil
		},
	}
	addListPaginationFlags(cmd, &opts.ListOptions)
	cmd.Flags().StringSliceVar(&opts.Type, "type", nil, "only these types: paywall, web-funnel, general (repeatable)")
	cmd.Flags().StringSliceVar(&opts.ExcludeType, "exclude-type", nil, "every type except these (repeatable)")
	cmd.MarkFlagsMutuallyExclusive("type", "exclude-type")
	return cmd
}

func newFlowsDuplicateCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "duplicate [id]",
		Short: "Duplicate a Flow",
		Long: `Copies a Flow into a new, unpublished Flow in the same project. The steps
keep their content. Omit the ID in a terminal to pick from a list.

Reversibility: the copy is an unpublished draft; nothing changes for customers
until you publish it.

Confirmation: no prompt.`,
		Example: `  rc flows duplicate wf_123
  rc flows duplicate wf_123 --name "Onboarding copy"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			flowID, err := requireID(rt, argAt(args, 0), "flow", func() ([]PickerItem, error) {
				return flowPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			f, err := client.Flows.Duplicate(cmd.Context(), projectID, flowID, api.DuplicateFlowRequest{DisplayName: name})
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Duplicated %s as %s", flowID, f.ID))
			return rt.Out.Render(f)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name for the new Flow (defaults to the original's name)")
	return cmd
}

func flowPickerItems(ctx context.Context, client *api.Client, projectID string) ([]PickerItem, error) {
	page, err := client.Flows.List(ctx, projectID, api.FlowListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]PickerItem, len(page.Items))
	for i, f := range page.Items {
		items[i] = PickerItem{ID: f.ID, Label: fmt.Sprintf("%s  (%s)", f.Name, f.Type)}
	}
	return items, nil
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

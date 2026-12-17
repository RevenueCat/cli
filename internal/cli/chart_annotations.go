package cli

import (
	"fmt"
	"strings"

	"github.com/oapi-codegen/runtime/types"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newChartAnnotationsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "annotations", Short: "Mark events on project charts"}
	cmd.AddCommand(newAnnotationsListCmd(), newAnnotationWriteCmd("create"), newAnnotationWriteCmd("update"), newAnnotationDeleteCmd())
	return cmd
}

func annotationTarget(cmd *cobra.Command) (*Runtime, *api.ChartsService, string, error) {
	rt := RuntimeFrom(cmd.Context())
	project, err := requireProject(rt)
	if err != nil {
		return nil, nil, "", err
	}
	c, err := rt.API()
	if err != nil {
		return nil, nil, "", err
	}
	return rt, c.Charts, project, nil
}

type annotationDates struct{ start, end string }

func (d *annotationDates) flags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&d.start, "start-date", "", "first day (YYYY-MM-DD)")
	cmd.Flags().StringVar(&d.end, "end-date", "", "last day (YYYY-MM-DD)")
}

func (d annotationDates) parse(cmd *cobra.Command) (*types.Date, *types.Date, error) {
	var start, end *types.Date
	if cmd.Flags().Changed("start-date") {
		start = new(types.Date)
		if err := start.UnmarshalText([]byte(d.start)); err != nil {
			return nil, nil, usageError{fmt.Errorf("--start-date must be YYYY-MM-DD")}
		}
	}
	if cmd.Flags().Changed("end-date") {
		end = new(types.Date)
		if err := end.UnmarshalText([]byte(d.end)); err != nil {
			return nil, nil, usageError{fmt.Errorf("--end-date must be YYYY-MM-DD")}
		}
	}
	if start != nil && end != nil && start.After(end.Time) {
		return nil, nil, usageError{fmt.Errorf("--end-date must be on or after --start-date")}
	}
	return start, end, nil
}

func newAnnotationsListCmd() *cobra.Command {
	var opts api.ListOptions
	var dates annotationDates
	cmd := &cobra.Command{
		Use: "list", Short: "List chart annotations", Args: cobra.NoArgs,
		Example: "  rc charts annotations list --start-date 2026-01-01 --json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			start, end, err := dates.parse(cmd)
			if err != nil {
				return err
			}
			rt, svc, project, err := annotationTarget(cmd)
			if err != nil {
				return err
			}
			page, err := svc.Annotations(cmd.Context(), project, opts, api.ListChartAnnotationsParams{StartDate: start, EndDate: end})
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, a := range page.Items {
				last := ""
				if a.EndDate != nil {
					last = a.EndDate.String()
				}
				rows = append(rows, []string{a.ID, a.StartDate.String(), last, a.Description})
			}
			return renderList(rt, page, output.Table{Columns: []string{"ID", "START", "END", "DESCRIPTION"}, Rows: rows, Empty: "no chart annotations"})
		},
	}
	dates.flags(cmd)
	addListFlags(cmd, &opts)
	return cmd
}

func newAnnotationWriteCmd(action string) *cobra.Command {
	var dates annotationDates
	var description string
	cmd := &cobra.Command{
		Use: "create", Short: "Create a chart annotation", Args: cobra.NoArgs,
		Example: `  rc charts annotations create --start-date 2026-01-01 --description "Price change"`,
		RunE: func(cmd *cobra.Command, args []string) error {
			start, end, err := dates.parse(cmd)
			if err != nil {
				return err
			}
			if start == nil || strings.TrimSpace(description) == "" {
				return usageError{fmt.Errorf("--start-date and --description are required")}
			}
			rt, svc, project, err := annotationTarget(cmd)
			if err != nil {
				return err
			}
			body := api.CreateChartAnnotationRequest{Description: description, StartDate: *start, EndDate: end}
			var a *api.ChartAnnotation
			if action == "create" {
				a, err = svc.CreateAnnotation(cmd.Context(), project, body)
			} else {
				a, err = svc.UpdateAnnotation(cmd.Context(), project, args[0], api.UpdateChartAnnotationRequest(body))
			}
			if err != nil {
				return err
			}
			return rt.Out.Render(a)
		},
	}
	if action == "update" {
		cmd.Use = "update <id>"
		cmd.Short = "Replace an annotation's description and dates"
		cmd.Long = "Replaces the description and dates. Omit --end-date to make the annotation a single-day event."
		cmd.Args = cobra.ExactArgs(1)
		cmd.Example = `  rc charts annotations update ann_x --start-date 2026-01-01 --end-date 2026-01-07 --description "Launch week"`
	}
	dates.flags(cmd)
	cmd.Flags().StringVar(&description, "description", "", "event description")
	_ = cmd.MarkFlagRequired("start-date")
	_ = cmd.MarkFlagRequired("description")
	return cmd
}

func newAnnotationDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use: "delete <id>", Short: "Permanently delete a chart annotation", Args: cobra.ExactArgs(1),
		Long: `Deletes a chart annotation from the project.

Reversibility: irreversible.

Confirmation: prompts under TTY. Pass --yes to skip, required under --no-input.`,
		Example:     "  rc charts annotations delete ann_x --yes",
		Annotations: requiresConfirmation(),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, svc, project, err := annotationTarget(cmd)
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Delete chart annotation %q?", args[0])); err != nil {
				return err
			}
			deleted, err := svc.DeleteAnnotation(cmd.Context(), project, args[0])
			if err != nil {
				return err
			}
			rt.Out.Success("Deleted chart annotation " + args[0])
			return rt.Out.Render(deleted)
		},
	}
}

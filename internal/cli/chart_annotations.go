package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newChartAnnotationsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "annotations", Short: "Mark events on project charts"}
	cmd.AddCommand(newAnnotationListCmd(), newAnnotationCreateCmd(), newAnnotationUpdateCmd(), newAnnotationDeleteCmd())
	return cmd
}

func annotationDates(cmd *cobra.Command) {
	cmd.Flags().Lookup("start-date").Usage = "first day (YYYY-MM-DD)"
	cmd.Flags().Lookup("end-date").Usage = "last day (YYYY-MM-DD)"
	if f := cmd.Flags().Lookup("description"); f != nil {
		f.Usage = "event description"
	}
	cmd.PreRunE = func(c *cobra.Command, _ []string) error {
		start, _ := c.Flags().GetString("start-date")
		end, _ := c.Flags().GetString("end-date")
		first, err1 := time.Parse(time.DateOnly, start)
		last, err2 := time.Parse(time.DateOnly, end)
		if err1 == nil && err2 == nil && first.After(last) {
			return usageError{fmt.Errorf("--end-date must be on or after --start-date")}
		}
		return nil
	}
}

func newAnnotationListCmd() *cobra.Command {
	list := fromAPI(ListChartAnnotationsBinding)
	list.Command.Short = "List chart annotations"
	list.Command.Example = "  rc charts annotations list --start-date 2026-01-01 --json"
	list.Table = func(items []api.ChartAnnotation) (output.Table, error) {
		table := output.Table{Columns: []string{"ID", "START", "END", "DESCRIPTION"}, Empty: "no chart annotations"}
		for _, a := range items {
			last := ""
			if a.EndDate != nil {
				last = a.EndDate.String()
			}
			table.Rows = append(table.Rows, []string{a.ID, a.StartDate.String(), last, a.Description})
		}
		return table, nil
	}
	list.Command.Args = cobra.NoArgs
	annotationDates(list.Command)
	return list.Command
}

func annotationWrite() operationPolicy {
	return operationPolicy{unconfirmedWrite: true, requiredMessage: "--start-date and --description are required"}
}

func newAnnotationCreateCmd() *cobra.Command {
	create := apiCommand("create", CreateChartAnnotationBinding, annotationWrite())
	create.Example = `  rc charts annotations create --start-date 2026-01-01 --description "Price change"`
	annotationDates(create)
	return create
}

func newAnnotationUpdateCmd() *cobra.Command {
	update := apiCommand("update", UpdateChartAnnotationBinding, annotationWrite())
	update.Use = "update <id>"
	update.Short = "Replace an annotation's description and dates"
	update.Long = "Replaces the description and dates. Omit --end-date to make the annotation a single-day event."
	update.Example = `  rc charts annotations update ann_x --start-date 2026-01-01 --end-date 2026-01-07 --description "Launch week"`
	annotationDates(update)
	return update
}

func newAnnotationDeleteCmd() *cobra.Command {
	remove := apiCommand("delete", DeleteChartAnnotationBinding, operationPolicy{
		confirm: func(t operationTarget) string { return fmt.Sprintf("Delete chart annotation %q?", t.id) },
		success: func(id string) string { return "Deleted chart annotation " + id },
	})
	remove.Use = "delete <id>"
	remove.Short = "Permanently delete a chart annotation"
	remove.Long = `Deletes a chart annotation from the project.

Reversibility: irreversible.

Confirmation: prompts under TTY. Pass --yes to skip, required under --no-input.`
	remove.Example = "  rc charts annotations delete ann_x --yes"
	return remove
}

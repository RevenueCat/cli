package cli

import (
	"fmt"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/spf13/cobra"
)

func newChartAnnotationsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "annotations", Short: "Mark events on project charts"}
	list := fromAPI(api.ListChartAnnotationsOperation)
	list.Short = "List chart annotations"
	list.Example = "  rc charts annotations list --start-date 2026-01-01 --json"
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
	write := operationPolicy{unconfirmedWrite: true, requiredMessage: "--start-date and --description are required"}
	create := apiCommand("create", api.CreateChartAnnotationOperation, write)
	create.Example = `  rc charts annotations create --start-date 2026-01-01 --description "Price change"`
	update := apiCommand("update", api.UpdateChartAnnotationOperation, write)
	update.Use = "update <id>"
	update.Short = "Replace an annotation's description and dates"
	update.Long = "Replaces the description and dates. Omit --end-date to make the annotation a single-day event."
	update.Example = `  rc charts annotations update ann_x --start-date 2026-01-01 --end-date 2026-01-07 --description "Launch week"`
	for _, c := range []*cobra.Command{list.Command, create, update} {
		c.Flags().Lookup("start-date").Usage = "first day (YYYY-MM-DD)"
		c.Flags().Lookup("end-date").Usage = "last day (YYYY-MM-DD)"
		if f := c.Flags().Lookup("description"); f != nil {
			f.Usage = "event description"
		}
	}

	remove := apiCommand("delete", api.DeleteChartAnnotationOperation, operationPolicy{
		confirm: func(t operationTarget) string { return fmt.Sprintf("Delete chart annotation %q?", t.id) },
		success: func(id string) string { return "Deleted chart annotation " + id },
	})
	remove.Use = "delete <id>"
	remove.Short = "Permanently delete a chart annotation"
	remove.Long = `Deletes a chart annotation from the project.

Reversibility: irreversible.

Confirmation: prompts under TTY. Pass --yes to skip, required under --no-input.`
	remove.Example = "  rc charts annotations delete ann_x --yes"
	cmd.AddCommand(list.Command, create, update, remove)
	return cmd
}

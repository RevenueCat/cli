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
	cmd.AddCommand(newAnnotationListCmd(), newAnnotationCreateCmd(), newAnnotationUpdateCmd(), newAnnotationDeleteCmd())
	return cmd
}

func annotationRange(start, end *types.Date) error {
	if start != nil && end != nil && start.After(end.Time) {
		return usageError{fmt.Errorf("--end-date must be on or after --start-date")}
	}
	return nil
}

func validateAnnotation(start types.Date, end *types.Date, description string) error {
	if err := annotationRange(&start, end); err != nil {
		return err
	}
	if strings.TrimSpace(description) == "" {
		return usageError{fmt.Errorf("--start-date and --description are required")}
	}
	return nil
}

func newAnnotationListCmd() *cobra.Command {
	op := ListChartAnnotationsFlags{
		StartDate: Default().Help("first day (YYYY-MM-DD)"),
		EndDate:   Default().Help("last day (YYYY-MM-DD)"),
	}.Binding()
	op.Validate = func(p api.ListChartAnnotationsParams) error { return annotationRange(p.StartDate, p.EndDate) }
	list := fromAPI(op)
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
	return list.Command
}

func newAnnotationCreateCmd() *cobra.Command {
	op := CreateChartAnnotationFlags{
		StartDate:   Default().Help("first day (YYYY-MM-DD)"),
		EndDate:     Default().Help("last day (YYYY-MM-DD)"),
		Description: Default().Help("event description"),
	}.Binding()
	op.Validate = func(p api.CreateChartAnnotationRequest) error {
		return validateAnnotation(p.StartDate, p.EndDate, p.Description)
	}
	create := apiCommand("create", op, operationPolicy{unconfirmedWrite: true})
	create.Short = "Create a chart annotation"
	create.Example = `  rc charts annotations create --start-date 2026-01-01 --description "Price change"`
	return create
}

func newAnnotationUpdateCmd() *cobra.Command {
	op := UpdateChartAnnotationFlags{
		StartDate:   Default().Help("first day (YYYY-MM-DD)"),
		EndDate:     Default().Help("last day (YYYY-MM-DD)"),
		Description: Default().Help("event description"),
	}.Binding()
	op.Validate = func(p api.UpdateChartAnnotationRequest) error {
		return validateAnnotation(p.StartDate, p.EndDate, p.Description)
	}
	update := apiCommand("update", op, operationPolicy{unconfirmedWrite: true})
	update.Use = "update <id>"
	update.Short = "Replace an annotation's description and dates"
	update.Long = "Replaces the description and dates. Omit --end-date to make the annotation a single-day event."
	update.Example = `  rc charts annotations update ann_x --start-date 2026-01-01 --end-date 2026-01-07 --description "Launch week"`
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

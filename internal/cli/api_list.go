package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

const operationAnnotation = "rc:operation"

// apiList keeps overrides local to one Cobra instance. A command may change
// the Cobra fields directly, including RunE for a completely custom workflow.
type apiList[T, P any] struct {
	Command   *cobra.Command
	ResolveID idResolver
	Table     func([]T) (output.Table, error)
	browse    func(operationTarget, []T) error
}

// Browser preserves the interactive view independently of the plain table.
func (cmd *apiList[T, P]) Browser(title string, columns []string, item func(operationTarget, T) tui.BrowserItem) {
	cmd.browse = func(t operationTarget, values []T) error {
		items := make([]tui.BrowserItem, len(values))
		for i, v := range values {
			items[i] = item(t, v)
		}
		return tui.RunBrowserTable(title, columns, items)
	}
}

// SetRows builds a table with one row per item. Set Table directly for
// custom empty states, grouped output, or rendering that can fail.
func (cmd *apiList[T, P]) SetRows(columns []string, row func(T) []string) {
	cmd.Table = func(items []T) (output.Table, error) {
		rows := make([][]string, len(items))
		for i, item := range items {
			rows[i] = row(item)
		}
		return output.Table{Columns: columns, Rows: rows}, nil
	}
}

// fromAPI opts a single generated read into the command tree. No catalog
// decompression, reflection, or HTTP dispatch by operation name at runtime.
func fromAPI[T, P any](op listBinding[T, P]) *apiList[T, P] {
	cmd := &apiList[T, P]{Command: &cobra.Command{
		Use: "list", Short: op.Summary,
		Annotations: map[string]string{operationAnnotation: op.ID},
	}}
	if len(op.Args) == 1 {
		cmd.Command.Use += " <" + strings.ReplaceAll(op.Args[0], "_", "-") + ">"
		cmd.Command.Args = cobra.ExactArgs(1)
	}
	var opts api.ListOptions
	addListFlags(cmd.Command, &opts)
	addInputFlags(cmd.Command, op.Fields)
	cmd.Command.RunE = func(c *cobra.Command, args []string) error {
		params, err := readInput[P](c, op.Fields, "")
		if err != nil {
			return err
		}
		rt := RuntimeFrom(c.Context())
		project, err := requireProject(rt)
		if err != nil {
			return err
		}
		client, err := rt.API()
		if err != nil {
			return err
		}
		id := argAt(args, 0)
		if cmd.ResolveID != nil {
			id, err = cmd.ResolveID(c, rt, client, project, id)
			if err != nil {
				return err
			}
		}

		target := operationTarget{Runtime: rt, client: client, project: project, id: id}
		page, err := op.Fetch(target, opts, params)
		if err != nil {
			return err
		}
		if cmd.browse != nil && rt.CanPrompt() {
			return cmd.browse(target, page.Items)
		}
		var table output.Table
		if !rt.Out.IsJSON() {
			if cmd.Table != nil {
				table, err = cmd.Table(page.Items)
				if err != nil {
					return err
				}
			} else {
				// Don't expose arbitrary fields (for example, customer event bodies).
				table = output.Table{Columns: []string{"RESULTS"}, Rows: [][]string{{fmt.Sprintf("%d items (use --json for details)", len(page.Items))}}}
			}
		}
		return renderList(rt, page, table)
	}
	return cmd
}

// filteredList lets a command own all query flags without replacing generated input.
func filteredList[T any](op binding, fetch func(operationTarget, api.ListOptions) (*api.Page[T], error)) *apiList[T, struct{}] {
	if len(op.Fields) != 0 {
		panic("custom filters conflict with generated flags: " + op.ID)
	}
	return fromAPI(listBinding[T, struct{}]{binding: op, Fetch: func(t operationTarget, o api.ListOptions, _ struct{}) (*api.Page[T], error) {
		return fetch(t, o)
	}})
}

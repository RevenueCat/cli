package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

const operationAnnotation = "rc:operation"

// apiList keeps overrides local to one Cobra instance. A command may change
// the Cobra fields directly, including RunE for a completely custom workflow.
type apiList[T any] struct {
	Command     *cobra.Command
	resolveID   idResolver
	AfterRender func(operationTarget, []T)
	opts        api.ListOptions
	Table       func([]T) (output.Table, error)
	browse      func(operationTarget, []T) error
}

// WithPicker lets a list resolve an omitted resource ID in a terminal.
func (cmd *apiList[T]) WithPicker(use string, resolve idResolver) *apiList[T] {
	cmd.Command.Use = use
	cmd.Command.Args = cobra.MaximumNArgs(1)
	cmd.resolveID = resolve
	return cmd
}

// Browser preserves the interactive view independently of the plain table.
func (cmd *apiList[T]) Browser(title string, columns []string, item func(operationTarget, T) tui.BrowserItem) {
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
func (cmd *apiList[T]) SetRows(columns []string, row func(T) []string) {
	cmd.Table = func(items []T) (output.Table, error) {
		rows := make([][]string, len(items))
		for i, item := range items {
			rows[i] = row(item)
		}
		return output.Table{Columns: columns, Rows: rows}, nil
	}
}

func fromAPI[T, P any](op listBinding[T, P]) *apiList[T] {
	cmd := &apiList[T]{Command: &cobra.Command{
		Use: "list", Short: op.Summary,
		Annotations: map[string]string{operationAnnotation: op.ID},
	}}
	if len(op.Args) == 1 {
		cmd.Command.Use += " <" + flagName(op.Args[0]) + ">"
		cmd.Command.Args = cobra.ExactArgs(1)
	}
	addListFlags(cmd.Command, &cmd.opts)
	read := op.Flags.bind(cmd.Command, op.Validate)
	cmd.Command.RunE = func(c *cobra.Command, args []string) error {
		params, err := read()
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
		if cmd.resolveID != nil {
			id, err = cmd.resolveID(c, rt, client, project, id)
			if err != nil {
				return err
			}
		}

		target := operationTarget{Runtime: rt, client: client, project: project, id: id}
		page, err := op.Fetch(target, cmd.opts, params)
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
		if err := renderList(rt, page, table); err != nil {
			return err
		}
		if cmd.AfterRender != nil {
			cmd.AfterRender(target, page.Items)
		}
		return nil
	}
	return cmd
}

// filteredList lets a command own all query flags without replacing generated input.
func filteredList[T any](op binding, fetch func(operationTarget, api.ListOptions) (*api.Page[T], error)) *apiList[T] {
	return fromAPI(listBinding[T, struct{}]{binding: op, Fetch: func(t operationTarget, o api.ListOptions, _ struct{}) (*api.Page[T], error) {
		return fetch(t, o)
	}})
}

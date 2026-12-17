package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/oapi-codegen/runtime/types"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

// defaultListLimit is one request at the API's maximum page size.
const defaultListLimit = 100

// limitValue is the --limit flag value; Set rejects anything outside 1–api.MaxListLimit.
type limitValue struct{ p *int }

func (v limitValue) Set(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > api.MaxListLimit {
		return fmt.Errorf("must be 1–%d; use --cursor to continue past %d", api.MaxListLimit, api.MaxListLimit)
	}
	*v.p = n
	return nil
}

func (v limitValue) String() string { return strconv.Itoa(*v.p) }
func (limitValue) Type() string     { return "int" }

// addListFlags binds --limit / --cursor on every command that renders an API page.
func addListFlags(cmd *cobra.Command, opts *api.ListOptions) {
	opts.Limit = defaultListLimit
	cmd.Flags().Var(limitValue{&opts.Limit}, "limit", fmt.Sprintf("total items to return, 1–%d (fetched %d per request)", api.MaxListLimit, defaultListLimit))
	cmd.Flags().StringVar(&opts.StartingAfter, "cursor", "", "resume after this item ID; use the next_cursor from the previous call")
}

// renderList renders an API page: its items as a table (human) or the page
// plus a pagination object (--json).
func renderList[T any](rt *Runtime, page *api.Page[T], table output.Table) error {
	cursor := page.NextCursor()
	table.Raw = page
	table.Pagination = &output.Pagination{HasMore: cursor != ""}
	if cursor != "" {
		table.Pagination.NextCursor = &cursor
	}
	if err := rt.Out.RenderTable(table); err != nil {
		return err
	}
	if cursor != "" {
		rt.Out.Hint("More results — add --cursor " + shellQuote(cursor) + " to continue")
	}
	return nil
}

// shellQuote single-quotes s unless it is made only of characters a POSIX shell leaves alone.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.:@/-") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func parseDateFlag(cmd *cobra.Command, flag string) (*types.Date, error) {
	if !cmd.Flags().Changed(flag) {
		return nil, nil
	}
	return parseDateValue(flag, cmd.Flags().Lookup(flag).Value.String())
}

func parseDateValue(flag, value string) (*types.Date, error) {
	date, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return nil, usageError{fmt.Errorf("--%s must be YYYY-MM-DD", flag)}
	}
	return &types.Date{Time: date}, nil
}

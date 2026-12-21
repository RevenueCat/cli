package cli

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newCustomersBlockedCmd() *cobra.Command {
	return &cobra.Command{
		Annotations: withOperations(nil, "list-blocked-customers"),
		Use:         "blocked",
		Short:       "List blocked App User IDs",
		Example:     "  rc customers blocked --json",
		Args:        cobra.NoArgs,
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
			list, err := client.Customers.Blocked(cmd.Context(), projectID)
			if err != nil {
				return err
			}
			table := output.Table{Columns: []string{"APP USER ID", "BLOCKED AT"}, Raw: list, Empty: "No blocked customers"}
			for _, id := range slices.Sorted(maps.Keys(list.AdditionalProperties)) {
				table.Rows = append(table.Rows, []string{id, formatMillis(int64(list.AdditionalProperties[id].UpdatedAtMs))})
			}
			return rt.Out.RenderTable(table)
		},
	}
}

func newCustomerBlockCmd(block bool) *cobra.Command {
	verb, short := "unblock", "Allow an App User ID to be used again"
	detail := "Unblocking creates a customer if the ID is missing. Deleted data cannot be restored."
	success := "Unblocked "
	action := (*api.CustomersService).Unblock
	if block {
		verb, short = "block", "Block an App User ID and permanently delete the customer"
		detail = "Blocking queues permanent deletion of any existing customer. SDK requests for this ID are rejected and the customer cannot be recreated while blocked."
		success = "Blocked "
		action = (*api.CustomersService).Block
	}
	return &cobra.Command{
		Use:         verb + " <id>",
		Short:       short,
		Long:        short + ". " + detail,
		Example:     "  rc customers " + verb + " cust_x --yes",
		Args:        cobra.ExactArgs(1),
		Annotations: requiresConfirmation(),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			id := args[0]
			if strings.TrimSpace(id) == "" {
				return usageError{fmt.Errorf("an App User ID is required")}
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("%s Proceed with %s for %q in project %q?", detail, verb, id, projectID)); err != nil {
				return err
			}
			if err := action(client.Customers, cmd.Context(), projectID, id); err != nil {
				return err
			}
			rt.Out.Success(success + id)
			return rt.Out.Render(map[string]any{"ok": true})
		},
	}
}

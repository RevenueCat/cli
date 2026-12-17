package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

// purchases.go — show opens the TUI browser in TTY mode.

func newPurchasesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "purchases",
		Aliases: []string{"purchase"},
		Short:   "Inspect and refund Non-Subscription Purchases",
		Long: `Inspect and refund Non-Subscription Purchases — one-time, consumable,
non-consumable, and lifetime purchases. View a purchase, list the Entitlements
it grants, or refund it. For recurring subscriptions use 'rc subscriptions'.`,
		Example: `  rc purchases show pur_abc
  rc purchases refund pur_abc --yes`,
	}
	cmd.AddCommand(
		apiTable("search", api.SearchPurchasesOperation, func(page *api.SearchResults[api.Purchase]) output.CardTable {
			t := output.CardTable{Columns: []string{"ID", "CUSTOMER", "PRODUCT", "STORE", "STATUS"}}
			for _, item := range page.Items {
				t.Rows = append(t.Rows, []string{item.ID, item.CustomerID, item.ProductID, string(item.Store), string(item.Status)})
			}
			return t
		}),
		newPurchasesShowCmd(),
		newPurchasesEntitlementsCmd(),
		newPurchasesRefundCmd(),
	)
	return cmd
}

func newPurchasesShowCmd() *cobra.Command {
	cmd := apiShow(api.GetPurchaseOperation)
	cmd.Short = "Show a Purchase"
	cmd.Long = `Shows a Non-Subscription Purchase: its Product, store, purchase time, and the Customer (App User ID) it belongs to. In a terminal this opens the interactive browser.`
	cmd.Example = "  rc purchases show pur_abc\n  rc purchases show pur_abc --json | jq '.data.store'"
	cmd.Browser("Purchase", func(t operationTarget, v api.Purchase) tui.BrowserItem {
		return purchaseToItem(t.Ctx, t.client, t.project, v.CustomerID, v)
	})
	return cmd.Command
}

func newPurchasesEntitlementsCmd() *cobra.Command {
	cmd := fromAPI(api.ListPurchaseEntitlementsOperation)
	cmd.Use = "entitlements <id>"
	cmd.Short = "List Entitlements granted by a Purchase"
	cmd.Long = `Lists the Entitlements a Non-Subscription Purchase grants the Customer — lifetime access, for example.`
	cmd.Example = "  rc purchases entitlements pur_abc\n  rc purchases entitlements pur_abc --json | jq '.data.items[].lookup_key'"
	cmd.SetRows([]string{"ID", "LOOKUP KEY", "DISPLAY NAME"}, func(e api.Entitlement) []string {
		return []string{e.ID, e.LookupKey, e.DisplayName}
	})
	return cmd.Command
}

func newPurchasesRefundCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "refund <id>",
		Annotations: requiresConfirmation(),
		Short:       "Refund a Non-Subscription Purchase",
		Long: `Refunds a Non-Subscription Purchase and emits a CANCELLATION, removing any
Entitlement access it granted. Only Google Play and Web Billing
purchases can be refunded directly; App Store refunds must be issued through
Apple.

Reversibility: irreversible. Money is returned to the Customer's payment
method.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc purchases refund pur_abc --yes`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Refund purchase %q?", args[0])); err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if err := client.Purchases.Refund(cmd.Context(), projectID, args[0]); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Refunded %s", args[0]))
			return rt.Out.Render(map[string]any{"ok": true, "id": args[0]})
		},
	}
}

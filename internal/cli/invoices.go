package cli

import (
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newInvoicesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "invoices",
		Aliases: []string{"invoice"},
		Short:   "Inspect Web Billing invoices",
		Long: `Inspect Web Billing (formerly RevenueCat Billing) invoices — the billing records for
web purchases, with payment status and a downloadable PDF. These are
Web Billing records, not App Store or Play Store purchases.`,
		Example: `  rc invoices for cus_abc
  rc invoices show inv_abc`,
	}
	cmd.AddCommand(
		newInvoicesShowCmd(),
		newInvoicesForCustomerCmd(),
	)
	return cmd
}

func newInvoicesShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "show <id>",
		Short:   "Show a Web Billing invoice",
		Long:    `Shows a Web Billing invoice: its payment status, amount, issue date, and the URL to the downloadable PDF.`,
		Example: "  rc invoices show inv_abc\n  rc invoices show inv_abc --json | jq -r '.data.invoice_url'",
		Args:    cobra.ExactArgs(1),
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
			inv, err := client.Invoices.Get(cmd.Context(), projectID, args[0])
			if err != nil {
				return err
			}
			return rt.Out.Render(inv)
		},
	}
}

// `rc invoices for <customer-id>` is more user-friendly than `rc customers invoices`
// because invoices are an independent noun; users go looking for an invoice
// first and only narrow by customer if needed.
func newInvoicesForCustomerCmd() *cobra.Command {
	cmd := fromAPI(ListCustomerInvoicesBinding)
	cmd.Command.Use = "for <customer-id>"
	cmd.Command.Short = "List a Customer's Web Billing invoices"
	cmd.Command.Long = `Lists the Web Billing invoices for a Customer by App User ID, with each invoice's payment status and issue date.`
	cmd.Command.Example = "  rc invoices for cus_abc\n  rc invoices for cus_abc --json | jq '.data.items[] | select(.paid_at != null)'"
	cmd.SetRows([]string{"ID", "STATUS", "ISSUED"}, func(inv api.Invoice) []string {
		return []string{inv.ID, invoiceStatus(inv), formatMillis(inv.IssuedAt)}
	})
	return cmd.Command
}

func invoiceStatus(inv api.Invoice) string {
	if inv.PaidAt != nil {
		return "paid"
	}
	return "unpaid"
}

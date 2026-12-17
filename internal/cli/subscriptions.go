package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/tui"
)

func newSubscriptionsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "subscriptions",
		Aliases: []string{"subscription", "subs", "sub"},
		Short:   "Inspect and manage Subscriptions",
		Long: `Inspect a subscription and act on it: view its status, list transactions and
granted Entitlements, fetch the store management URL, or cancel, refund, and
extend it. Refunds and direct cancellation are limited by store — see each
subcommand.`,
		Example: `  rc subscriptions show sub_x
  rc subscriptions cancel sub_x --yes`,
	}
	cmd.AddCommand(
		newSubsShowCmd(),
		newSubsTransactionsCmd(),
		newSubsEntitlementsCmd(),
		newSubsManagementURLCmd(),
		newSubsCancelCmd(),
		newSubsExtendCmd(),
		newSubsRefundCmd(),
	)
	return cmd
}

func newSubsShowCmd() *cobra.Command {
	cmd := apiShow(GetSubscriptionBinding)
	cmd.Command.Short = "Show a Subscription"
	cmd.Command.Long = `Shows a subscription's status, store, current period, and the Customer (App User ID) it belongs to. In a terminal this opens the interactive browser.`
	cmd.Command.Example = "  rc subscriptions show sub_x\n  rc subscriptions show sub_x --json | jq '.data.status'"
	cmd.Browser("Subscription", func(t operationTarget, v api.Subscription) tui.BrowserItem {
		return subscriptionToItem(t.Ctx, t.client, t.project, v.CustomerID, v)
	})
	return cmd.Command
}

func newSubsTransactionsCmd() *cobra.Command {
	cmd := fromAPI(GetPlayStoreOrAppStoreSubscriptionTransactionsBinding)
	cmd.Command.Use = "transactions <id>"
	cmd.Command.Short = "List a Subscription's transactions"
	cmd.Command.Long = `Lists the transactions on a subscription — the initial purchase and each renewal — newest activity first.`
	cmd.Command.Example = "  rc subscriptions transactions sub_x\n  rc subscriptions transactions sub_x --json | jq '.data.items[].id'"
	cmd.SetRows([]string{"ID", "PURCHASED AT"}, func(t api.SubscriptionTransaction) []string {
		return []string{t.ID, formatMillis(t.PurchasedAt)}
	})
	return cmd.Command
}

func newSubsEntitlementsCmd() *cobra.Command {
	cmd := fromAPI(ListSubscriptionEntitlementsBinding)
	cmd.Command.Use = "entitlements <id>"
	cmd.Command.Short = "List Entitlements granted by a Subscription"
	cmd.Command.Long = `Lists the Entitlements this subscription grants the Customer while it is active.`
	cmd.Command.Example = "  rc subscriptions entitlements sub_x\n  rc subscriptions entitlements sub_x --json | jq '.data.items[].lookup_key'"
	cmd.SetRows([]string{"ID", "LOOKUP KEY", "DISPLAY NAME"}, func(e api.Entitlement) []string {
		return []string{e.ID, e.LookupKey, e.DisplayName}
	})
	return cmd.Command
}

func newSubsManagementURLCmd() *cobra.Command {
	return &cobra.Command{
		Annotations: withOperations(nil, "get-authorized-subscription-management-url"),
		Use:         "management-url <id>",
		Short:       "Get a Subscription's store management URL",
		Long:        `Returns the store-specific URL where the Customer manages this subscription (App Store, Play Store, or Web Billing). Send it to a Customer who wants to update or cancel on their own.`,
		Example:     "  rc subscriptions management-url sub_x\n  rc subscriptions management-url sub_x --json | jq -r '.data.management_url'",
		Args:        cobra.ExactArgs(1),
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
			mu, err := client.Subscriptions.ManagementURL(cmd.Context(), projectID, args[0])
			if err != nil {
				return err
			}
			return rt.Out.Render(mu)
		},
	}
}

func newSubsCancelCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "cancel <id>",
		Annotations: withOperations(requiresConfirmation(), "cancel-subscription"),
		Short:       "Cancel a Subscription",
		Long: `Cancels a subscription so it stops renewing at the end of the current period.
Web Billing only — App Store and Play Store subscriptions must be
cancelled through the store.

Reversibility: a cancelled subscription cannot be uncancelled via API; the
Customer would need to start a new subscription.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc subscriptions cancel sub_x --yes`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Cancel subscription %q?", args[0])); err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			s, err := client.Subscriptions.Cancel(cmd.Context(), projectID, args[0])
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Cancelled %s", args[0]))
			return rt.Out.Render(s)
		},
	}
}

func newSubsExtendCmd() *cobra.Command {
	var days int
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "extend-subscription"),
		Use:         "extend <id> --days <n>",
		Short:       "Extend a Subscription's current period",
		Long: `Extends a subscription's current period by a whole number of days, pushing
back the next renewal. Used for support gestures — a free month after an
outage, say. Entitlement access lasts through the new period end.`,
		Example: `  rc subscriptions extend sub_x --days 30
  rc subscriptions extend sub_x --days 7 --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if days <= 0 {
				return fmt.Errorf("--days is required and must be positive")
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			s, err := client.Subscriptions.Extend(cmd.Context(), projectID, args[0], days)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Extended %s by %d days", args[0], days))
			return rt.Out.Render(s)
		},
	}
	cmd.Flags().IntVar(&days, "days", 0, "number of days to extend by (required)")
	return cmd
}

func newSubsRefundCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "refund <id>",
		Annotations: withOperations(requiresConfirmation(), "refund-subscription"),
		Short:       "Refund a Subscription's latest payment",
		Long: `Refunds the most recent payment on a subscription and emits a CANCELLATION.
Only Google Play and Web Billing purchases can be refunded directly;
App Store refunds must be issued through Apple. The refund immediately
expires the subscription and removes Entitlement access.

Reversibility: irreversible. Money is returned to the Customer's payment
method; recouping requires charging again.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc subscriptions refund sub_x --yes`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Refund subscription %q?", args[0])); err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if err := client.Subscriptions.Refund(cmd.Context(), projectID, args[0]); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Refunded %s", args[0]))
			return rt.Out.Render(map[string]any{"ok": true, "id": args[0]})
		},
	}
}

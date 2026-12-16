package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/config"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

// grantExpiry translates a friendly promotional duration into the absolute
// expires_at (ms since epoch) the v2 grant endpoint requires. Durations are
// calendar-based (a month is a calendar month, not 30 days); "lifetime" maps to
// a far-future date since the endpoint has no null/forever expiry.
func grantExpiry(duration string, now time.Time) (int64, error) {
	var t time.Time
	switch duration {
	case "daily":
		t = now.AddDate(0, 0, 1)
	case "three_day":
		t = now.AddDate(0, 0, 3)
	case "weekly":
		t = now.AddDate(0, 0, 7)
	case "monthly":
		t = now.AddDate(0, 1, 0)
	case "two_month":
		t = now.AddDate(0, 2, 0)
	case "three_month":
		t = now.AddDate(0, 3, 0)
	case "six_month":
		t = now.AddDate(0, 6, 0)
	case "yearly":
		t = now.AddDate(1, 0, 0)
	case "lifetime":
		t = now.AddDate(100, 0, 0)
	default:
		return 0, fmt.Errorf("invalid duration %q: must be one of daily, three_day, weekly, monthly, two_month, three_month, six_month, yearly, lifetime", duration)
	}
	return t.UnixMilli(), nil
}

// Customer commands illustrate the design principle: the CLI shape is NOT a
// 1:1 mirror of the REST API. `rc customers show` composes the customer record
// (which already embeds active_entitlements) with subscriptions and purchases
// to build one user-intent view.

func newCustomersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "customers",
		Aliases: []string{"customer"},
		Short:   "Inspect and manage Customers",
		Long: `Inspect and manage Customers in the active project. A Customer Profile
gathers a Customer's subscriptions, Non-Subscription Purchases, active
Entitlements, and Customer Attributes. Multiple App User IDs that resolve to
one Customer are aliases.`,
		Example: `  rc customers list
  rc customers show cus_abc
  rc customers grant cus_abc entl_pro --duration monthly`,
	}
	cmd.AddCommand(
		newCustomerListCmd(),
		newCustomersBlockedCmd(),
		newCustomerBlockCmd(true),
		newCustomerBlockCmd(false),
		newCustomerShowCmd(),
		newCustomerEventsCmd(),
		newCustomerGrantCmd(),
		newCustomerRevokeCmd(),
		newCustomerAliasesCmd(),
		newCustomerAttributesCmd(),
		newCustomerSetAttributeCmd(),
		newCustomerTransferCmd(),
		newCustomerOverrideOfferingCmd(),
		newCustomerClearOverrideCmd(),
		newCustomerRestoreGoogleCmd(),
		newCustomerSimulatePurchaseCmd(),
		newCustomerBalancesCmd(),
		newCustomerAdsCmd(),
	)
	return cmd
}

// findAppProduct resolves a product ID or store identifier within an app without
// listing the app's whole catalog.
func findAppProduct(ctx context.Context, client *api.Client, projectID, appID, ref string) (*api.Product, error) {
	// A store identifier can also start with "prod", so a missing ID falls through to the scan.
	if strings.HasPrefix(ref, "prod") {
		product, err := client.Products.Get(ctx, projectID, ref)
		switch {
		case err == nil:
			if product.AppID != appID {
				return nil, fmt.Errorf("product %s belongs to app %s, not %s", ref, product.AppID, appID)
			}
			return product, nil
		case !api.IsNotFound(err):
			return nil, err
		}
	}
	product, err := client.Products.FindByStoreIdentifier(ctx, projectID, appID, ref)
	switch {
	case errors.Is(err, api.ErrTooManyItems):
		return nil, fmt.Errorf("product %q was not found in app %s after 10,000 products; pass the product ID (prod…) instead", ref, appID)
	case err != nil:
		return nil, err
	case product == nil:
		return nil, fmt.Errorf("product %q was not found in app %s", ref, appID)
	}
	return product, nil
}

func newCustomerSimulatePurchaseCmd() *cobra.Command {
	var appID, productRef, appUserID, publicAPIKey string
	cmd := &cobra.Command{
		Use:         "simulate-purchase",
		Annotations: requiresConfirmation(),
		Short:       "Simulate a Test Store purchase for a Customer",
		Long: `Creates a real RevenueCat Test Store transaction through the same receipt
endpoint used by the SDK. The selected app must have a test_ public SDK key.
The Product may be given by RevenueCat Product ID or store identifier.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc customers simulate-purchase --app-id app_test --product premium_monthly --app-user-id demo-user
  rc customers simulate-purchase --app-id app_test --product prod_abc --app-user-id demo-user --yes --json --no-input`,
		Args: cobra.NoArgs,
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
			appID, err = requireID(rt, appID, "app", func() ([]PickerItem, error) {
				apps, err := pickerPage(client.Apps.List(cmd.Context(), projectID, pickerListOptions))
				if err != nil {
					return nil, err
				}
				items := make([]PickerItem, len(apps.Items))
				for i, app := range apps.Items {
					items[i] = PickerItem{ID: app.ID, Label: fmt.Sprintf("%s  (%s)", app.Name, app.Type)}
				}
				return items, nil
			})
			if err != nil {
				return err
			}

			if productRef == "" {
				productRef, err = requireID(rt, "", "product", func() ([]PickerItem, error) {
					products, err := pickerPage(client.Products.List(cmd.Context(), projectID, api.ProductListOptions{ListOptions: pickerListOptions, AppID: appID}))
					if err != nil {
						return nil, err
					}
					items := make([]PickerItem, len(products.Items))
					for i, product := range products.Items {
						items[i] = PickerItem{ID: product.ID, Label: fmt.Sprintf("%s  (%s)", product.StoreIdentifier, derefStr(product.DisplayName))}
					}
					return items, nil
				})
				if err != nil {
					return err
				}
			}
			selected, err := findAppProduct(cmd.Context(), client, projectID, appID, productRef)
			if err != nil {
				return err
			}

			if appUserID == "" {
				if err := tui.Form(rt.Globals.NoInput).Field(huh.NewInput().
					Title("App user ID").
					Value(&appUserID).
					Validate(tui.Required("app user ID"))).Run(); err != nil {
					return err
				}
			}
			if publicAPIKey == "" {
				keys, err := client.Apps.PublicAPIKeys(cmd.Context(), projectID, appID)
				if err != nil {
					return err
				}
				for _, key := range keys.Items {
					if strings.HasPrefix(key.Key, "test_") {
						publicAPIKey = key.Key
						break
					}
				}
			}
			if !strings.HasPrefix(publicAPIKey, "test_") {
				return fmt.Errorf("app %s does not have a Test Store public SDK key; --public-api-key must start with test_", appID)
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Simulate purchase of %s for customer %s?", selected.StoreIdentifier, appUserID)); err != nil {
				return err
			}

			fetchToken, err := simulatedStoreFetchToken()
			if err != nil {
				return err
			}
			sdk := api.NewSDKService(api.SDKOptions{
				BaseURL:      rt.effectiveBaseURL(),
				UserAgent:    userAgent(rt.Globals.Version),
				ExtraHeaders: requestHeaders(rt.Globals),
			})
			raw, err := sdk.SimulatePurchase(cmd.Context(), publicAPIKey, api.SimulatedPurchase{
				FetchToken: fetchToken, AppUserID: appUserID, ProductID: selected.StoreIdentifier,
				InitiationSource: "purchase", SDKOriginated: true,
			})
			if err != nil {
				return err
			}
			var customerInfo any
			if err := json.Unmarshal(raw, &customerInfo); err != nil {
				return fmt.Errorf("decoding simulated purchase response: %w", err)
			}
			rt.Out.Success(fmt.Sprintf("Simulated purchase for %s", appUserID))
			// The raw customer_info is the SDK (/receipts) shape — entitlements keyed
			// by identifier, which differs from `customers show`. Surface the active
			// entitlement identifiers directly so the purchase can be verified from
			// this one command instead of switching to `customers show`.
			return rt.Out.Render(map[string]any{
				"app_id": appID, "app_user_id": appUserID, "product": *selected,
				"fetch_token": fetchToken, "customer_info": customerInfo,
				"active_entitlements": activeEntitlementIDs(raw),
			})
		},
	}
	cmd.Flags().StringVar(&appID, "app-id", os.Getenv("RC_APP_ID"), "Test Store app ID (or RC_APP_ID)")
	cmd.Flags().StringVar(&productRef, "product", os.Getenv("RC_PRODUCT"), "product ID or store identifier (or RC_PRODUCT)")
	cmd.Flags().StringVar(&appUserID, "app-user-id", os.Getenv("RC_APP_USER_ID"), "customer app user ID (or RC_APP_USER_ID)")
	cmd.Flags().StringVar(&publicAPIKey, "public-api-key", os.Getenv("RC_PUBLIC_API_KEY"), "Test Store public SDK key; discovered from the app if omitted (or RC_PUBLIC_API_KEY)")
	return cmd
}

// activeEntitlementIDs returns the identifiers of entitlements active in an SDK
// /receipts (customer_info) response — expiry in the future, or none (lifetime).
// It lets a simulated purchase be verified from this command instead of switching
// to `customers show` (which uses the different v2 shape). Best-effort: malformed
// or unparseable entries are skipped rather than reported as active.
func activeEntitlementIDs(raw json.RawMessage) []string {
	var resp struct {
		Subscriber struct {
			Entitlements map[string]struct {
				ExpiresDate *string `json:"expires_date"`
			} `json:"entitlements"`
		} `json:"subscriber"`
	}
	ids := []string{}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ids
	}
	now := time.Now()
	for id, e := range resp.Subscriber.Entitlements {
		if e.ExpiresDate == nil {
			ids = append(ids, id) // non-expiring / lifetime
			continue
		}
		for _, layout := range []string{time.RFC3339, time.RFC3339Nano} {
			if t, err := time.Parse(layout, *e.ExpiresDate); err == nil {
				if t.After(now) {
					ids = append(ids, id)
				}
				break
			}
		}
	}
	sort.Strings(ids)
	return ids
}

func simulatedStoreFetchToken() (string, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("generating simulated transaction ID: %w", err)
	}
	return fmt.Sprintf("TEST_%d_%s", time.Now().UnixMilli(), hex.EncodeToString(random)), nil
}

func newCustomerAliasesCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use:   "aliases <customer-id>",
		Short: "List a Customer's aliases",
		Long: `Lists the App User IDs that resolve to one Customer. Aliases accumulate
when the same person is identified under different App User IDs (anonymous
then logged-in, across devices, after a transfer).`,
		Example: `  rc customers aliases cus_abc
  rc customers aliases cus_abc --json | jq '.data.items[].id'`,
		Args: cobra.ExactArgs(1),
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
			page, err := client.Customers.Aliases(cmd.Context(), projectID, args[0], opts)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, a := range page.Items {
				rows = append(rows, []string{a.ID, formatMillis(a.CreatedAt)})
			}
			return renderList(rt, page, output.Table{Columns: []string{"ID", "CREATED"}, Rows: rows})
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

func newCustomerAttributesCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use:   "attributes <customer-id>",
		Short: "List a Customer's attributes",
		Long: `Lists the Customer Attributes (metadata) stored on a Customer, including
reserved keys like $email and any custom keys you set.`,
		Example: `  rc customers attributes cus_abc
  rc customers attributes cus_abc --json | jq '.data'`,
		Args: cobra.ExactArgs(1),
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
			attrs, err := client.Customers.Attributes(cmd.Context(), projectID, args[0], opts)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(attrs.Items))
			for _, a := range attrs.Items {
				rows = append(rows, []string{a.Name, derefStr(a.Value), formatMillis(a.UpdatedAt)})
			}
			return renderList(rt, attrs, output.Table{
				Columns: []string{"NAME", "VALUE", "UPDATED"},
				Rows:    rows,
			})
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

func newCustomerSetAttributeCmd() *cobra.Command {
	var sets []string
	cmd := &cobra.Command{
		Use:   "set-attribute <customer-id>",
		Short: "Set Customer Attributes",
		Long: `Sets Customer Attributes (metadata) on a Customer. Pass --set key=value
once per attribute. Existing attributes with the same key are overwritten;
others are preserved.`,
		Example: `  rc customers set-attribute cus_abc --set email=user@example.com
  rc customers set-attribute cus_abc --set $segment=premium --set $churnRisk=low`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if len(sets) == 0 {
				return fmt.Errorf("at least one --set key=value is required")
			}
			attrs := map[string]string{}
			for _, s := range sets {
				k, v, ok := splitKV(s)
				if !ok {
					return fmt.Errorf("--set must be key=value, got %q", s)
				}
				attrs[k] = v
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if err := client.Customers.SetAttributes(cmd.Context(), projectID, args[0], attrs); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Set %d attribute(s) on %s", len(attrs), args[0]))
			return rt.Out.Render(map[string]any{"ok": true, "attributes": attrs})
		},
	}
	cmd.Flags().StringArrayVar(&sets, "set", nil, "attribute key=value (repeatable)")
	return cmd
}

func splitKV(s string) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == '=' {
			return s[:i], s[i+1:], true
		}
	}
	return "", "", false
}

func newCustomerTransferCmd() *cobra.Command {
	var to string
	cmd := &cobra.Command{
		Use:         "transfer <source-customer-id> --to <dest-customer-id>",
		Annotations: requiresConfirmation(),
		Short:       "Transfer subscriptions and purchases between Customers",
		Long: `Transfers all subscriptions and Non-Subscription Purchases from a source
Customer to a destination Customer. Useful for merging duplicate Customer
Profiles.

Reversibility: destructive on the source Customer's purchase history — the
transfer is not automatically reversed.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc customers transfer cus_old --to cus_new
  rc customers transfer cus_old --to cus_new --yes --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if to == "" {
				return fmt.Errorf("--to is required")
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Transfer %s -> %s?", args[0], to)); err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if err := client.Customers.Transfer(cmd.Context(), projectID, args[0], to); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Transferred %s -> %s", args[0], to))
			return rt.Out.Render(map[string]any{"ok": true, "from": args[0], "to": to})
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "destination customer ID (required)")
	return cmd
}

func newCustomerOverrideOfferingCmd() *cobra.Command {
	var offering string
	cmd := &cobra.Command{
		Use:   "override-offering <customer-id> --offering <id>",
		Short: "Assign an Offering override to a Customer",
		Long: `Forces a specific Offering to be shown to one Customer regardless of
which Offering is currently the project default. Common for A/B tests or
support overrides. Use 'rc customers clear-override' to remove.`,
		Example: `  rc customers override-offering cus_abc --offering ofrng_promo_2026
  rc customers clear-override cus_abc`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if offering == "" {
				return fmt.Errorf("--offering is required (use `rc customers clear-override` to remove)")
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if err := client.Customers.OverrideOffering(cmd.Context(), projectID, args[0], offering); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Set offering override %s for %s", offering, args[0]))
			return rt.Out.Render(map[string]any{"ok": true, "customer_id": args[0], "offering_id": offering})
		},
	}
	cmd.Flags().StringVar(&offering, "offering", "", "offering ID")
	return cmd
}

func newCustomerClearOverrideCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clear-override <customer-id>",
		Short: "Clear a Customer's Offering override",
		Long: `Removes any Offering override set via ` + "`rc customers override-offering`" + `.
The Customer will see whichever Offering is the project default.

Reversibility: re-apply with ` + "`rc customers override-offering`" + `.

Confirmation: no prompt.`,
		Example: `  rc customers clear-override cus_abc`,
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
			if err := client.Customers.OverrideOffering(cmd.Context(), projectID, args[0], ""); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Cleared override for %s", args[0]))
			return rt.Out.Render(map[string]any{"ok": true, "customer_id": args[0]})
		},
	}
}

func newCustomerRestoreGoogleCmd() *cobra.Command {
	var orderID string
	cmd := &cobra.Command{
		Use:   "restore-google <customer-id> --order-id <order-id>",
		Short: "Restore a Google Play purchase for a Customer",
		Long: `Re-syncs a Google Play purchase to a Customer using its Google Play
order ID. Useful when a purchase was made on-device but didn't reach
RevenueCat (network failure, app uninstall mid-purchase, etc.).

Reversibility: the resulting subscription can be cancelled normally.

Confirmation: no prompt — idempotent (re-running with the same order ID is safe).`,
		Example: `  rc customers restore-google cus_abc --order-id GPA.1234-5678-9012-34567`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if orderID == "" {
				return fmt.Errorf("--order-id is required")
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if err := client.Customers.RestoreGooglePlay(cmd.Context(), projectID, args[0], orderID); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Restored Google Play purchase for %s", args[0]))
			return rt.Out.Render(map[string]any{"ok": true, "customer_id": args[0]})
		},
	}
	cmd.Flags().StringVar(&orderID, "order-id", "", "Google Play order ID, e.g. GPA.1234-5678-9012-34567")
	return cmd
}

func newCustomerBalancesCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use: "balances <customer-id>",
		// "wallet" was the original name; kept for muscle memory and old scripts.
		Aliases: []string{"wallet"},
		Short:   "Show a Customer's In-App Currency balances",
		Long: `Shows the Customer's per-currency In-App Currency balances for the project.
In-App Currency was formerly called Virtual Currency; the v2 API endpoint and
payload still say virtual_currencies.`,
		Example: `  rc customers balances cus_abc
  rc customers balances cus_abc --json | jq '.data.items[]'`,
		Args: cobra.ExactArgs(1),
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
			page, err := client.Customers.VirtualCurrencies(cmd.Context(), projectID, args[0], opts)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, b := range page.Items {
				rows = append(rows, []string{b.CurrencyCode, derefStr(b.Name), strconv.Itoa(b.Balance)})
			}
			return renderList(rt, page, output.Table{Columns: []string{"CURRENCY", "NAME", "BALANCE"}, Rows: rows})
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

func customerEventTime(e api.CustomerEvent) time.Time {
	if e.OccurredAt != nil {
		return time.UnixMilli(*e.OccurredAt).UTC()
	}
	return time.UnixMilli(e.CreatedAt).UTC()
}

func newCustomerEventsCmd() *cobra.Command {
	var sandbox bool
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use:   "events <customer-id>",
		Short: "List a Customer's event history",
		Long:  "Lists production events by default. Times use the event timestamp when available and the creation time otherwise. Use --json to include event bodies.",
		Example: `  rc customers events cus_abc --limit 20
  rc customers events cus_abc --sandbox --json`,
		Args: cobra.ExactArgs(1),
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
			page, err := client.Customers.Events(cmd.Context(), projectID, args[0], sandbox, opts)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, e := range page.Items {
				rows = append(rows, []string{customerEventTime(e).Format("2006-01-02 15:04:05"), e.Type, derefStr(e.AppID), e.ID})
			}
			return renderList(rt, page, output.Table{
				Columns: []string{"TIME (UTC)", "TYPE", "APP ID", "EVENT ID"},
				Rows:    rows,
				Empty:   "no customer events",
			})
		},
	}
	addListFlags(cmd, &opts)
	cmd.Flags().BoolVar(&sandbox, "sandbox", false, "show sandbox events instead of production events")
	return cmd
}

const (
	customerAdRewardGrantsShown = 20
	customerEventsScanned       = 100
)

func newCustomerAdsCmd() *cobra.Command {
	var sandbox bool
	cmd := &cobra.Command{
		Use:   "ads <customer-id>",
		Short: "Show a Customer's ad stats and ad rewards",
		Long: `Shows the Customer's lifetime ad stats (impressions, clicks, ad revenue), the
latest Entitlements they were granted for watching rewarded ads (expired ones
included), and the In-App Currency they earned from rewarded ads in their latest
100 events.

Stats and currency rewards are from production unless you pass --sandbox.
Entitlement grants cover both environments. A section that can't load says why,
and --json adds a <section>_error field for it.`,
		Example: `  rc customers ads cus_abc
  rc customers ads cus_abc --sandbox --json | jq '.data.ad_stats'`,
		Args: cobra.ExactArgs(1),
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
			ctx := cmd.Context()
			id := args[0]
			stats, statsErr := client.Customers.AdStats(ctx, projectID, id, sandbox)
			if statsErr != nil && failsEverySection(statsErr) {
				return statsErr
			}
			grants, grantsErr := client.Customers.AdRewardGrants(ctx, projectID, id, customerAdRewardGrantsShown)
			events, eventsErr := client.Customers.Events(ctx, projectID, id, sandbox, api.ListOptions{Limit: customerEventsScanned})
			if statsErr != nil && grantsErr != nil && eventsErr != nil {
				return statsErr
			}
			currencyRewards := currencyAdRewardEvents(events)

			raw := map[string]any{"ad_stats": stats, "reward_grants": grants, "currency_rewards": currencyRewards}
			if statsErr != nil {
				raw["ad_stats_error"] = statsErr.Error()
			}
			if grantsErr != nil {
				raw["reward_grants_error"] = grantsErr.Error()
			}
			if eventsErr != nil {
				raw["currency_rewards_error"] = eventsErr.Error()
			}
			env := "production"
			if sandbox {
				env = "sandbox"
			}
			return rt.Out.RenderCard(output.Card{
				Title: id,
				Raw:   raw,
				Sections: []output.CardSection{
					customerAdStatsSection(stats, statsErr, env),
					customerAdRewardGrantsSection(grants, grantsErr),
					customerCurrencyAdRewardsSection(currencyRewards, eventsErr, env),
				},
			})
		},
	}
	cmd.Flags().BoolVar(&sandbox, "sandbox", false, "show stats and currency rewards from sandbox instead of production")
	return cmd
}

func customerAdStatsSection(s *api.CustomerAdStats, err error, env string) output.CardSection {
	section := output.CardSection{Heading: "Ad stats (" + env + ")"}
	if err != nil {
		section.Empty = couldNotLoad(err)
		return section
	}
	ratio := func(v *float64, format string) string {
		if v == nil {
			return "—"
		}
		return fmt.Sprintf(format, *v)
	}
	section.Lines = []output.CardLine{
		{Key: "Impressions", Value: strconv.FormatInt(s.ImpressionsCount, 10)},
		{Key: "Clicks", Value: strconv.FormatInt(s.ClicksCount, 10)},
		{Key: "Revenue (USD)", Value: strconv.FormatFloat(s.RevenueInUsd, 'f', -1, 64)},
		{Key: "RPM (USD)", Value: ratio(s.RpmInUsd, "%.2f")},
		{Key: "Fill rate", Value: ratio(s.FillRate, "%.1f%%")},
		{Key: "CTR", Value: ratio(s.Ctr, "%.1f%%")},
		{Key: "First impression", Value: nonEmpty(formatMillisPtr(s.FirstImpressionAt), "—")},
		{Key: "Last impression", Value: nonEmpty(formatMillisPtr(s.LastImpressionAt), "—")},
	}
	return section
}

func customerAdRewardGrantsSection(page *api.Page[api.CustomerAdRewardGrant], err error) output.CardSection {
	section := output.CardSection{Heading: "Ad reward grants (all environments)", Empty: "no ad reward grants"}
	if err != nil {
		section.Empty = couldNotLoad(err)
		return section
	}
	if len(page.Items) == 0 {
		return section
	}
	utc := func(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04") }
	tab := &output.CardTable{Columns: []string{"GRANTED (UTC)", "ENTITLEMENT", "EXPIRES (UTC)", "AD UNIT"}}
	for _, g := range page.Items {
		tab.Rows = append(tab.Rows, []string{
			utc(g.GrantedAt),
			g.EntitlementLookupKey,
			utc(g.ExpiresAt),
			nonEmpty(derefStr(g.AdUnitDisplayName), g.AdUnitID),
		})
	}
	section.Table = tab
	return section
}

func currencyAdRewardEvents(page *api.Page[api.CustomerEvent]) []api.CustomerEvent {
	if page == nil {
		return nil
	}
	out := []api.CustomerEvent{}
	for _, e := range page.Items {
		if e.Type == "VIRTUAL_CURRENCY_TRANSACTION" && e.Body["source"] == "ad_reward" {
			out = append(out, e)
		}
	}
	return out
}

func customerCurrencyAdRewardsSection(events []api.CustomerEvent, err error, env string) output.CardSection {
	section := output.CardSection{Heading: "Currency ad rewards (" + env + ", latest " + strconv.Itoa(customerEventsScanned) + " events)", Empty: "no currency ad rewards"}
	if err != nil {
		section.Empty = couldNotLoad(err)
		return section
	}
	if len(events) == 0 {
		return section
	}
	tab := &output.CardTable{Columns: []string{"TIME (UTC)", "CURRENCY"}}
	for _, e := range events {
		var body struct {
			Adjustments []struct {
				Amount   int `json:"amount"`
				Currency struct {
					Code string `json:"code"`
				} `json:"currency"`
			} `json:"adjustments"`
		}
		raw, _ := json.Marshal(e.Body)
		if json.Unmarshal(raw, &body) != nil {
			body.Adjustments = nil
		}
		amounts := make([]string, 0, len(body.Adjustments))
		for _, a := range body.Adjustments {
			amounts = append(amounts, fmt.Sprintf("%+d %s", a.Amount, a.Currency.Code))
		}
		tab.Rows = append(tab.Rows, []string{
			customerEventTime(e).Format("2006-01-02 15:04"),
			nonEmpty(strings.Join(amounts, ", "), "—"),
		})
	}
	section.Table = tab
	return section
}

func requireProject(rt *Runtime) (string, error) {
	if rt.Config.ProjectID != "" {
		return rt.Config.ProjectID, nil
	}
	if rt.Globals.NoInput {
		return "", fmt.Errorf("no active project: run `rc projects use <id>` or pass --project-id")
	}
	return pickProjectInteractive(rt.Ctx, rt)
}

func pickProjectInteractive(ctx context.Context, rt *Runtime) (string, error) {
	client, err := rt.API()
	if err != nil {
		return "", err
	}
	page, err := client.Projects.List(ctx, api.ListOptions{All: true})
	if err != nil {
		return "", fmt.Errorf("fetching projects: %w", err)
	}
	if len(page.Items) == 0 {
		return "", fmt.Errorf("no projects found; create one at https://app.revenuecat.com")
	}
	if len(page.Items) == 1 {
		rt.Out.Info(fmt.Sprintf("Using project: %s (%s)", page.Items[0].Name, page.Items[0].ID))
		return page.Items[0].ID, nil
	}

	const noDefault = "__no_default__"
	projectOpts := make([]huh.Option[string], len(page.Items))
	for i, p := range page.Items {
		projectOpts[i] = huh.NewOption(output.SanitizeLine(fmt.Sprintf("%s  (%s)", p.Name, p.ID)), p.ID)
	}
	allOpts := append([]huh.Option[string]{
		huh.NewOption("Ask me every time  (don't save a default)", noDefault),
	}, projectOpts...)

	var projectID string
	sel := huh.NewSelect[string]().
		Title("Select a project").
		Description("Type to filter  ·  Enter to confirm").
		Options(allOpts...).
		Filtering(true).
		Value(&projectID)
	if err := tui.Form(false).Field(sel).Run(); err != nil {
		return "", err
	}

	if projectID == noDefault {
		// Clear any saved default so future commands also prompt, then pick for this command.
		rt.Config.ProjectID = ""
		if err := config.Save(rt.Globals.Profile, rt.Config); err != nil {
			rt.Out.Info(fmt.Sprintf("note: couldn't save profile: %v", err))
		}

		var pick string
		pickSel := huh.NewSelect[string]().
			Title("Select a project for this command").
			Description("Type to filter  ·  Enter to confirm").
			Options(projectOpts...).
			Filtering(true).
			Value(&pick)
		if err := tui.Form(false).Field(pickSel).Run(); err != nil {
			return "", err
		}
		rt.Out.Answer("Project", pick)
		return pick, nil
	}

	rt.Config.UseProjectID(projectID)
	if err := config.Save(rt.Globals.Profile, rt.Config); err != nil {
		rt.Out.Info(fmt.Sprintf("note: couldn't save profile: %v", err))
	}
	return projectID, nil
}

func newCustomerListCmd() *cobra.Command {
	var search string
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List Customers in the active project",
		Long: `Lists Customers, paginated. In TTY mode launches an interactive browser;
pass --json for machine-readable output or --no-input to disable the browser.`,
		Example: `  rc customers list
  rc customers list --search user@example.com --json
  rc customers list --json --limit 100 | jq '.data.items[].id'
  rc customers list --cursor cus_xyz --limit 50`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("search") && strings.TrimSpace(search) == "" {
				return usageError{errors.New("--search must not be empty")}
			}
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			page, err := client.Customers.List(cmd.Context(), projectID, search, opts)
			if err != nil {
				return err
			}

			if rt.CanPrompt() {
				cols := []string{"ID", "PLATFORM", "COUNTRY", "FIRST SEEN", "LAST SEEN"}
				return tui.RunBrowserTable("Customers", cols, customersToItems(cmd.Context(), client, projectID, page.Items))
			}

			rows := make([][]string, 0, len(page.Items))
			for _, c := range page.Items {
				rows = append(rows, []string{
					c.ID,
					derefStr(c.LastSeenPlatform),
					derefStr(c.LastSeenCountry),
					formatMillis(c.FirstSeenAt),
					formatMillisPtr(c.LastSeenAt),
				})
			}
			return renderList(rt, page, output.Table{
				Columns: []string{"ID", "PLATFORM", "COUNTRY", "FIRST SEEN", "LAST SEEN"},
				Rows:    rows,
			})
		},
	}
	addListFlags(cmd, &opts)
	cmd.Flags().StringVar(&search, "search", "", "match an exact email, App User ID, store transaction ID or Apple order ID")
	return cmd
}

func newCustomerShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <customer-id>",
		Short: "Show a complete view of a Customer",
		Long: `Composes the Customer record (which already embeds active Entitlements),
subscriptions, and Non-Subscription Purchases into one envelope — the CLI's
take on the Customer Profile. In TTY mode launches an interactive detail view
with drill-down. Use --json for the raw merged document.`,
		Example: `  rc customers show cus_abc
  rc customers show cus_abc --json | jq '.data.customer.active_entitlements'`,
		Args: cobra.ExactArgs(1),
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
			id := args[0]
			customer, err := client.Customers.Get(cmd.Context(), projectID, id)
			if err != nil {
				return err
			}
			if rt.CanPrompt() {
				item := customerToItem(cmd.Context(), client, projectID, *customer)
				return tui.RunBrowser("Customer", []tui.BrowserItem{item})
			}
			subs, subsErr := client.Customers.Subscriptions(cmd.Context(), projectID, id, api.ListOptions{All: true})
			purs, pursErr := client.Customers.Purchases(cmd.Context(), projectID, id, api.ListOptions{All: true})
			raw := map[string]any{
				"customer":      customer,
				"subscriptions": subs,
				"purchases":     purs,
			}
			if subsErr != nil {
				raw["subscriptions_error"] = subsErr.Error()
			}
			if pursErr != nil {
				raw["purchases_error"] = pursErr.Error()
			}
			return rt.Out.RenderCard(customerCard(customer, subs, purs, raw))
		},
	}
}

var grantDurationOptions = []huh.Option[string]{
	huh.NewOption("Daily", "daily"),
	huh.NewOption("Three day", "three_day"),
	huh.NewOption("Weekly", "weekly"),
	huh.NewOption("Monthly", "monthly"),
	huh.NewOption("Two month", "two_month"),
	huh.NewOption("Three month", "three_month"),
	huh.NewOption("Six month", "six_month"),
	huh.NewOption("Yearly", "yearly"),
	huh.NewOption("Lifetime", "lifetime"),
}

func newCustomerGrantCmd() *cobra.Command {
	var duration string
	cmd := &cobra.Command{
		Use:         "grant <customer-id> [entitlement-id]",
		Annotations: requiresConfirmation(),
		Short:       "Grant a promotional Entitlement to a Customer",
		Long: `Grants a promotional Entitlement to a Customer for a fixed duration.

customer-id is required. entitlement-id is optional under a TTY — omit it
to pick from the project's Entitlements interactively.

Duration must be one of: daily, three_day, weekly, monthly, two_month,
three_month, six_month, yearly, lifetime. Omit --duration under a TTY to
pick from the list interactively.`,
		Example: `  rc customers grant cus_abc                          # TTY: picks entitlement + duration
  rc customers grant cus_abc pro --duration monthly   # fully explicit
  rc customers grant cus_abc pro --duration monthly --yes --json`,
		Args: cobra.RangeArgs(1, 2),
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
			customerID := args[0]
			entitlementID, err := requireID(rt, argAt(args, 1), "entitlement", func() ([]PickerItem, error) {
				page, err := pickerPage(client.Entitlements.List(cmd.Context(), projectID, pickerListOptions))
				if err != nil {
					return nil, err
				}
				items := make([]PickerItem, len(page.Items))
				for i, e := range page.Items {
					label := e.LookupKey
					if e.DisplayName != "" {
						label = fmt.Sprintf("%s  (%s)", e.DisplayName, e.LookupKey)
					}
					items[i] = PickerItem{ID: e.ID, Label: label}
				}
				return items, nil
			})
			if err != nil {
				return err
			}
			if duration == "" {
				if !rt.CanPrompt() {
					return fmt.Errorf("--duration is required")
				}
				sel := huh.NewSelect[string]().Title("Duration").Options(grantDurationOptions...).Value(&duration)
				if err := tui.Form(false).Field(sel).Run(); err != nil {
					return err
				}
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Grant %q to customer %q (%s)?", entitlementID, customerID, duration)); err != nil {
				return err
			}
			expiresAt, err := grantExpiry(duration, time.Now())
			if err != nil {
				return err
			}
			result, err := client.Customers.GrantEntitlement(cmd.Context(), projectID, customerID, entitlementID, expiresAt)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Granted %s to %s (%s)", entitlementID, customerID, duration))
			return rt.Out.Render(result)
		},
	}
	cmd.Flags().StringVar(&duration, "duration", "", "duration: daily|three_day|weekly|monthly|two_month|three_month|six_month|yearly|lifetime")
	return cmd
}

func newCustomerRevokeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "revoke <customer-id> [entitlement-id]",
		Annotations: requiresConfirmation(),
		Short:       "Revoke a promotional Entitlement from a Customer",
		Long: `Revokes a previously-granted promotional Entitlement. Only affects
promotional grants made through ` + "`rc customers grant`" + ` — store
purchases are not affected.

customer-id is required. entitlement-id is optional under a TTY — omit it
to pick from the project's Entitlements interactively.

Reversibility: re-grant with ` + "`rc customers grant`" + ` if needed.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc customers revoke cus_abc              # TTY: picks entitlement
  rc customers revoke cus_abc pro --yes   # fully explicit`,
		Args: cobra.RangeArgs(1, 2),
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
			customerID := args[0]
			entitlementID, err := requireID(rt, argAt(args, 1), "entitlement", func() ([]PickerItem, error) {
				page, err := pickerPage(client.Entitlements.List(cmd.Context(), projectID, pickerListOptions))
				if err != nil {
					return nil, err
				}
				items := make([]PickerItem, len(page.Items))
				for i, e := range page.Items {
					label := e.LookupKey
					if e.DisplayName != "" {
						label = fmt.Sprintf("%s  (%s)", e.DisplayName, e.LookupKey)
					}
					items[i] = PickerItem{ID: e.ID, Label: label}
				}
				return items, nil
			})
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Revoke %q from customer %q?", entitlementID, customerID)); err != nil {
				return err
			}
			if err := client.Customers.RevokeEntitlement(cmd.Context(), projectID, customerID, entitlementID); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Revoked %s from %s", entitlementID, customerID))
			return rt.Out.Render(map[string]any{"ok": true})
		},
	}
	return cmd
}

// customerCard composes the pretty TTY view of `rc customers show`. JSON
// callers never touch this — they get `raw` straight through Render().
func customerCard(c *api.Customer, subs *api.Page[api.Subscription], purs *api.Page[api.Purchase], raw any) output.Card {
	card := output.Card{
		Title: c.ID,
		Raw:   raw,
	}
	platform := derefStr(c.LastSeenPlatform)
	country := derefStr(c.LastSeenCountry)
	if platform != "" || country != "" {
		card.Title += "  ·  " + nonEmpty(platform, "—") + "  ·  " + nonEmpty(country, "—")
	}
	first := formatMillis(c.FirstSeenAt)
	last := formatMillisPtr(c.LastSeenAt)
	if first != "" || last != "" {
		card.Subtitle = fmt.Sprintf("first seen %s · last seen %s", nonEmpty(first, "—"), nonEmpty(last, "—"))
	}

	// Active entitlements as chips.
	entSection := output.CardSection{Heading: "Active entitlements", Empty: "no active entitlements"}
	if c.ActiveEntitlements != nil {
		for _, e := range c.ActiveEntitlements.Items {
			label := e.EntitlementID
			entSection.Chips = append(entSection.Chips, output.Chip{Label: label, Tone: output.ToneActive})
		}
	}
	card.Sections = append(card.Sections, entSection)

	// Subscriptions table.
	subSection := output.CardSection{Heading: "Subscriptions", Empty: "no subscriptions"}
	if subs != nil && len(subs.Items) > 0 {
		tab := &output.CardTable{Columns: []string{"ID", "PRODUCT", "STORE", "STATUS", "PERIOD ENDS"}}
		for _, s := range subs.Items {
			tab.Rows = append(tab.Rows, []string{
				s.ID,
				nonEmpty(derefStr(s.ProductID), "—"),
				nonEmpty(string(s.Store), "—"),
				nonEmpty(string(s.Status), "—"),
				formatMillisPtr(s.CurrentPeriodEndsAt),
			})
		}
		subSection.Table = tab
	}
	card.Sections = append(card.Sections, subSection)

	// Purchases (collapsed: just IDs as a comma-separated list when many).
	purSection := output.CardSection{Heading: "Purchases", Empty: "no purchases"}
	if purs != nil && len(purs.Items) > 0 {
		tab := &output.CardTable{Columns: []string{"ID", "PRODUCT", "STORE", "PURCHASED"}}
		for _, p := range purs.Items {
			tab.Rows = append(tab.Rows, []string{
				p.ID,
				nonEmpty(p.ProductID, "—"),
				nonEmpty(string(p.Store), "—"),
				formatMillis(p.PurchasedAt),
			})
		}
		purSection.Table = tab
	}
	card.Sections = append(card.Sections, purSection)

	return card
}

func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// ── browser helpers ──────────────────────────────────────────────────────────

func customersToItems(ctx context.Context, client *api.Client, projectID string, customers []api.Customer) []tui.BrowserItem {
	items := make([]tui.BrowserItem, len(customers))
	for i, c := range customers {
		c := c
		items[i] = customerToItem(ctx, client, projectID, c)
	}
	return items
}

func customerToItem(ctx context.Context, client *api.Client, projectID string, c api.Customer) tui.BrowserItem {
	platform := derefStr(c.LastSeenPlatform)
	country := derefStr(c.LastSeenCountry)
	appVersion := derefStr(c.LastSeenAppVersion)
	var metaParts []string
	if platform != "" {
		metaParts = append(metaParts, platform)
	}
	if country != "" {
		metaParts = append(metaParts, country)
	}
	customerURL := dashboardURL(projectID, "customers", c.ID)
	return tui.BrowserItem{
		ID:     c.ID,
		Label:  c.ID,
		Meta:   strings.Join(metaParts, " · "),
		Row:    []string{c.ID, platform, country, formatMillis(c.FirstSeenAt), formatMillisPtr(c.LastSeenAt)},
		WebURL: customerURL,
		Fields: []tui.BrowserField{
			{Key: "ID", Value: c.ID},
			{Key: "Platform", Value: platform},
			{Key: "Country", Value: country},
			{Key: "App version", Value: appVersion},
			{Key: "First seen", Value: formatMillis(c.FirstSeenAt)},
			{Key: "Last seen", Value: formatMillisPtr(c.LastSeenAt)},
		},
		AutoLoad: func() ([]tui.BrowserSection, error) {
			// Parallel fetch of all customer sub-resources.
			type results struct {
				ents *api.Page[api.CustomerEntitlement]
				subs *api.Page[api.Subscription]
				purs *api.Page[api.Purchase]
				invs *api.Page[api.Invoice]
			}
			var res results
			var mu sync.Mutex
			var wg sync.WaitGroup
			var firstErr error
			fetchErr := func(err error) {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
			wg.Add(4)
			go func() {
				defer wg.Done()
				p, err := client.Customers.ActiveEntitlements(ctx, projectID, c.ID, api.ListOptions{All: true})
				if err != nil {
					fetchErr(err)
					return
				}
				mu.Lock()
				res.ents = p
				mu.Unlock()
			}()
			go func() {
				defer wg.Done()
				p, err := client.Customers.Subscriptions(ctx, projectID, c.ID, api.ListOptions{All: true})
				if err != nil {
					fetchErr(err)
					return
				}
				mu.Lock()
				res.subs = p
				mu.Unlock()
			}()
			go func() {
				defer wg.Done()
				p, err := client.Customers.Purchases(ctx, projectID, c.ID, api.ListOptions{All: true})
				if err != nil {
					fetchErr(err)
					return
				}
				mu.Lock()
				res.purs = p
				mu.Unlock()
			}()
			go func() {
				defer wg.Done()
				p, err := client.Invoices.ListForCustomer(ctx, projectID, c.ID, api.ListOptions{All: true})
				if err != nil {
					fetchErr(err)
					return
				}
				mu.Lock()
				res.invs = p
				mu.Unlock()
			}()
			wg.Wait()
			// Partial results still render (their sections show data), but if
			// every fetch failed surface the error instead of an empty view.
			if firstErr != nil && res.ents == nil && res.subs == nil && res.purs == nil && res.invs == nil {
				return nil, firstErr
			}

			var sections []tui.BrowserSection

			// Active entitlements — selectable, drills to entitlement detail
			sec0 := tui.BrowserSection{Title: "Active Entitlements", Cols: []string{"ENTITLEMENT", "EXPIRES"}, Empty: "no active entitlements"}
			if res.ents != nil {
				for _, ce := range res.ents.Items {
					expires := "never"
					if ce.ExpiresAt != nil {
						expires = formatMillis(*ce.ExpiresAt)
					}
					label := ce.EntitlementID
					row := tui.BrowserSectionRow{Cells: []string{label, expires}}
					// Active entitlements carry only the ID on the wire; fetch
					// the definition so the row shows the lookup key and can
					// drill into the full entitlement view.
					if ent, err := client.Entitlements.Get(ctx, projectID, ce.EntitlementID); err == nil {
						row.Cells[0] = nonEmpty(ent.LookupKey, ent.ID)
						item := entitlementToItem(ctx, client, projectID, *ent)
						row.Item = &item
					}
					sec0.Rows = append(sec0.Rows, row)
				}
			}
			sections = append(sections, sec0)

			// Subscriptions — selectable, drills to subscription detail
			sec1 := tui.BrowserSection{Title: "Subscriptions", Cols: []string{"PRODUCT", "STORE", "STATUS", "PERIOD ENDS"}, Empty: "no subscriptions"}
			if res.subs != nil {
				for _, s := range res.subs.Items {
					s := s
					item := subscriptionToItem(ctx, client, projectID, c.ID, s)
					sec1.Rows = append(sec1.Rows, tui.BrowserSectionRow{
						Cells: []string{derefStr(s.ProductID), string(s.Store), string(s.Status), formatMillisPtr(s.CurrentPeriodEndsAt)},
						Item:  &item,
					})
				}
			}
			sections = append(sections, sec1)

			// Purchases — selectable, drills to purchase detail
			sec2 := tui.BrowserSection{Title: "Purchases", Cols: []string{"PRODUCT", "STORE", "PURCHASED"}, Empty: "no purchases"}
			if res.purs != nil {
				for _, p := range res.purs.Items {
					p := p
					item := purchaseToItem(ctx, client, projectID, c.ID, p)
					sec2.Rows = append(sec2.Rows, tui.BrowserSectionRow{
						Cells: []string{p.ProductID, string(p.Store), formatMillis(p.PurchasedAt)},
						Item:  &item,
					})
				}
			}
			sections = append(sections, sec2)

			// Invoices — display only
			sec3 := tui.BrowserSection{Title: "Invoices", Cols: []string{"ID", "ISSUED", "STATUS"}, Empty: "no invoices"}
			if res.invs != nil {
				for _, inv := range res.invs.Items {
					sec3.Rows = append(sec3.Rows, tui.BrowserSectionRow{
						Cells: []string{inv.ID, formatMillis(inv.IssuedAt), invoiceStatus(inv)},
					})
				}
			}
			sections = append(sections, sec3)

			return sections, nil
		},
	}
}

// subscriptionToItem builds a detail item for a subscription, with inline
// transactions and entitlements loaded via AutoLoad.
func subscriptionToItem(ctx context.Context, client *api.Client, projectID, customerID string, s api.Subscription) tui.BrowserItem {
	givesAccess := "no"
	if s.GivesAccess {
		givesAccess = "yes"
	}
	productID := derefStr(s.ProductID)
	return tui.BrowserItem{
		ID:     s.ID,
		Label:  productID,
		Meta:   string(s.Status),
		WebURL: dashboardURL(projectID, "customers", customerID),
		Fields: []tui.BrowserField{
			{Key: "ID", Value: s.ID},
			{Key: "Product", Value: productID},
			{Key: "Store", Value: string(s.Store)},
			{Key: "Status", Value: string(s.Status)},
			{Key: "Auto-renewal", Value: string(s.AutoRenewalStatus)},
			{Key: "Gives access", Value: givesAccess},
			{Key: "Starts", Value: formatMillis(s.StartsAt)},
			{Key: "Period ends", Value: formatMillisPtr(s.CurrentPeriodEndsAt)},
		},
		AutoLoad: func() ([]tui.BrowserSection, error) {
			var sections []tui.BrowserSection

			// Transactions — display only (no sub-detail for a transaction)
			txPage, txErr := client.Subscriptions.Transactions(ctx, projectID, s.ID, api.ListOptions{All: true})
			if txErr == nil {
				sec := tui.BrowserSection{Title: "Transactions", Cols: []string{"ID", "PURCHASED", "REVENUE USD"}, Empty: "no transactions"}
				for _, t := range txPage.Items {
					rev := ""
					if t.RevenueInUsd != nil {
						rev = fmt.Sprintf("%.2f", t.RevenueInUsd.Gross)
					}
					sec.Rows = append(sec.Rows, tui.BrowserSectionRow{
						Cells: []string{t.ID, formatMillis(t.PurchasedAt), rev},
					})
				}
				sections = append(sections, sec)
			}

			// Entitlements — selectable, drills to entitlement detail
			entPage, entErr := client.Subscriptions.Entitlements(ctx, projectID, s.ID, api.ListOptions{All: true})
			if entErr == nil {
				sec := tui.BrowserSection{Title: "Entitlements", Cols: []string{"LOOKUP KEY", "DISPLAY NAME"}, Empty: "no entitlements"}
				for _, e := range entPage.Items {
					e := e
					item := entitlementToItem(ctx, client, projectID, e)
					sec.Rows = append(sec.Rows, tui.BrowserSectionRow{
						Cells: []string{nonEmpty(e.LookupKey, e.ID), e.DisplayName},
						Item:  &item,
					})
				}
				sections = append(sections, sec)
			}

			// Partial results still render; only a total failure surfaces.
			if txErr != nil && entErr != nil {
				return nil, txErr
			}
			return sections, nil
		},
	}
}

// purchaseToItem builds a detail item for a one-time purchase.
func purchaseToItem(ctx context.Context, client *api.Client, projectID, customerID string, p api.Purchase) tui.BrowserItem {
	return tui.BrowserItem{
		ID:     p.ID,
		Label:  p.ProductID,
		Meta:   string(p.Store),
		WebURL: dashboardURL(projectID, "customers", customerID),
		Fields: []tui.BrowserField{
			{Key: "ID", Value: p.ID},
			{Key: "Product", Value: p.ProductID},
			{Key: "Store", Value: string(p.Store)},
			{Key: "Purchased", Value: formatMillis(p.PurchasedAt)},
		},
		AutoLoad: func() ([]tui.BrowserSection, error) {
			entPage, err := client.Purchases.Entitlements(ctx, projectID, p.ID, api.ListOptions{All: true})
			if err != nil {
				return nil, err
			}
			sec := tui.BrowserSection{Title: "Entitlements", Cols: []string{"LOOKUP KEY", "DISPLAY NAME"}, Empty: "no entitlements"}
			for _, e := range entPage.Items {
				e := e
				item := entitlementToItem(ctx, client, projectID, e)
				sec.Rows = append(sec.Rows, tui.BrowserSectionRow{
					Cells: []string{nonEmpty(e.LookupKey, e.ID), e.DisplayName},
					Item:  &item,
				})
			}
			return []tui.BrowserSection{sec}, nil
		},
	}
}

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

func newOfferingsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "offerings",
		Aliases: []string{"offering", "offer"},
		Short:   "Manage Offerings and their Packages",
		Long: `An Offering groups the Packages shown on a paywall. Each project has one
"current" Offering that SDKs fetch by default. Use these commands to build
Offerings, arrange their Packages, and set which one is current.`,
		Example: `  rc offerings list
  rc offerings set-current ofrng_default`,
	}
	cmd.AddCommand(
		newOfferingsListCmd(),
		newOfferingsShowCmd(),
		newOfferingsVerifyCmd(),
		newOfferingsPreviewCmd(),
		newOfferingsCreateCmd(),
		newOfferingsDuplicateCmd(),
		newOfferingsUpdateCmd(),
		newOfferingsSetCurrentCmd(),
		newOfferingsDeleteCmd(),
		newOfferingsArchiveCmd(),
		newOfferingsRestoreCmd(),
		newOfferingsPackagesCmd(),
	)
	return cmd
}

type offeringVerification struct {
	Offering     api.Offering          `json:"offering"`
	Packages     []verifiedPackage     `json:"packages"`
	Paywalls     []api.Paywall         `json:"paywalls"`
	Entitlements []verifiedEntitlement `json:"entitlements"`
	Issues       []string              `json:"issues"`
}

type verifiedPackage struct {
	Package  api.Package       `json:"package"`
	Products []verifiedProduct `json:"products"`
}

type verifiedProduct struct {
	Product             api.Product             `json:"product"`
	EligibilityCriteria api.EligibilityCriteria `json:"eligibility_criteria"`
	Prices              []api.Price             `json:"prices,omitempty"`
	PriceError          string                  `json:"price_error,omitempty"`
}

type verifiedEntitlement struct {
	Entitlement api.Entitlement `json:"entitlement"`
	Products    []api.Product   `json:"products"`
}

func newOfferingsVerifyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "verify [id]",
		Short: "Verify the full configuration served by an Offering",
		Long: `Builds one read-only graph of an Offering: its Packages, attached Products
and prices, matching Entitlements, and attached paywall publication state. The
issues array calls out missing links that would break a purchase flow. Omit the
ID in a terminal to pick from a list.`,
		Example: `  rc offerings verify ofrng_default --json --no-input
  rc offerings verify ofrng_default --json | jq '.data.issues'`,
		Args: cobra.MaximumNArgs(1),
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
			offeringID, err := requireID(rt, argAt(args, 0), "offering", func() ([]PickerItem, error) {
				return offeringPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			verification, err := verifyOffering(cmd.Context(), client, projectID, offeringID)
			if err != nil {
				return err
			}
			return rt.Out.Render(verification)
		},
	}
}

func verifyOffering(ctx context.Context, client *api.Client, projectID, offeringID string) (*offeringVerification, error) {
	offering, err := client.Offerings.Get(ctx, projectID, offeringID)
	if err != nil {
		return nil, err
	}
	result := &offeringVerification{Offering: *offering, Packages: []verifiedPackage{}, Paywalls: []api.Paywall{}, Entitlements: []verifiedEntitlement{}, Issues: []string{}}
	productIDs := map[string]bool{}

	packages, err := client.Packages.ListWithProducts(ctx, projectID, offeringID, api.ListOptions{All: true})
	if err != nil {
		return nil, err
	}
	if len(packages.Items) == 0 {
		result.Issues = append(result.Issues, "offering has no packages")
	}
	for _, pkg := range packages.Items {
		attached := pkg.Products.Items
		pkg.Products = nil // reported under entry.Products, not nested in the package
		entry := verifiedPackage{Package: pkg, Products: []verifiedProduct{}}
		if len(attached) == 0 {
			result.Issues = append(result.Issues, fmt.Sprintf("package %s has no attached products", pkg.ID))
		}
		for _, association := range attached {
			productIDs[association.Product.ID] = true
			product := verifiedProduct{Product: association.Product, EligibilityCriteria: association.EligibilityCriteria}
			prices, priceErr := client.Products.ListPrices(ctx, projectID, association.Product.ID)
			if priceErr != nil {
				product.PriceError = priceErr.Error()
			} else {
				product.Prices = prices
			}
			entry.Products = append(entry.Products, product)
		}
		result.Packages = append(result.Packages, entry)
	}

	paywalls, err := client.Paywalls.List(ctx, projectID, api.ListOptions{All: true})
	if err != nil {
		return nil, err
	}
	for _, paywall := range paywalls.Items {
		if paywall.OfferingID == offeringID {
			result.Paywalls = append(result.Paywalls, paywall)
			if paywall.PublishedAt == nil {
				result.Issues = append(result.Issues, fmt.Sprintf("paywall %s is still a draft", paywall.ID))
			}
		}
	}
	if len(result.Paywalls) == 0 {
		result.Issues = append(result.Issues, "offering has no attached paywall")
	}

	entitlements, err := client.Entitlements.ListWithProducts(ctx, projectID, api.ListOptions{All: true})
	if err != nil {
		return nil, err
	}
	coveredProducts := map[string]bool{}
	for _, entitlement := range entitlements.Items {
		attached := entitlement.Products.Items
		entitlement.Products = nil // reported under entry.Products, not nested in the entitlement
		entry := verifiedEntitlement{Entitlement: entitlement, Products: []api.Product{}}
		for _, product := range attached {
			if productIDs[product.ID] {
				entry.Products = append(entry.Products, product)
				coveredProducts[product.ID] = true
			}
		}
		if len(entry.Products) > 0 {
			result.Entitlements = append(result.Entitlements, entry)
		}
	}
	for productID := range productIDs {
		if !coveredProducts[productID] {
			result.Issues = append(result.Issues, fmt.Sprintf("product %s is not attached to an entitlement", productID))
		}
	}
	return result, nil
}

func newOfferingsPreviewCmd() *cobra.Command {
	var appUserID, publicAPIKey string
	appUserIDDefault := os.Getenv("RC_APP_USER_ID")
	if appUserIDDefault == "" {
		appUserIDDefault = "rc-cli-preview"
	}
	cmd := &cobra.Command{
		Use:   "preview [app-id]",
		Short: "Fetch the Offerings payload exactly as an SDK sees it",
		Long: `Calls the RevenueCat v1 SDK offerings endpoint with an app's public SDK key.
Use this to verify the current Offering, Package-to-Product mapping, and
published paywall components. A null paywall_components value means the SDK is
receiving the fallback rather than a published dashboard paywall. Omit the app
ID in a terminal to pick from a list.`,
		Example: `  rc offerings preview app_test --json --no-input
  rc offerings preview app_ios --public-api-key appl_... --app-user-id preview-user --json --no-input`,
		Args: cobra.MaximumNArgs(1),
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
			appID, err := requireID(rt, argAt(args, 0), "app", func() ([]PickerItem, error) {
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
			if publicAPIKey == "" {
				keys, err := client.Apps.PublicAPIKeys(cmd.Context(), projectID, appID)
				if err != nil {
					return err
				}
				if len(keys.Items) != 1 {
					return fmt.Errorf("app has %d public SDK keys; pass --public-api-key to choose one", len(keys.Items))
				}
				publicAPIKey = keys.Items[0].Key
			}
			sdk := api.NewSDKService(api.SDKOptions{
				BaseURL:      rt.effectiveBaseURL(),
				UserAgent:    userAgent(rt.Globals.Version),
				ExtraHeaders: requestHeaders(rt.Globals),
			})
			raw, err := sdk.Offerings(cmd.Context(), publicAPIKey, appUserID)
			if err != nil {
				return err
			}
			var payload any
			if err := json.Unmarshal(raw, &payload); err != nil {
				return fmt.Errorf("decoding SDK offerings response: %w", err)
			}
			return rt.Out.RenderJSON(payload)
		},
	}
	cmd.Flags().StringVar(&appUserID, "app-user-id", appUserIDDefault, "app user ID sent to the SDK endpoint (or RC_APP_USER_ID)")
	cmd.Flags().StringVar(&publicAPIKey, "public-api-key", os.Getenv("RC_PUBLIC_API_KEY"), "public SDK API key; auto-selected when the app has one (or RC_PUBLIC_API_KEY)")
	return cmd
}

func newOfferingsSetCurrentCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "set-current [id]",
		Annotations: requiresConfirmation(),
		Short:       "Make an Offering the current Offering",
		Long: `Makes this the project's current Offering. Apps that request the current
Offering from a RevenueCat SDK receive it. Omit the ID in a terminal to pick
from a list.

Confirmation: required because this changes the catalog served to Customers.
Pass --yes for agents and non-interactive use.

Reversibility: set a different Offering as current to change it back.`,
		Example: `  rc offerings set-current ofrng_default
  rc offerings set-current ofrng_default --yes --json --no-input`,
		Args: cobra.MaximumNArgs(1),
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
			offeringID, err := requireID(rt, argAt(args, 0), "offering", func() ([]PickerItem, error) {
				return offeringPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Make offering %q current?", offeringID)); err != nil {
				return err
			}
			current := true
			offering, err := client.Offerings.Update(cmd.Context(), projectID, offeringID, api.UpdateOfferingRequest{IsCurrent: &current})
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Current offering: %s", offering.ID))
			return rt.Out.Render(offering)
		},
	}
}

func newOfferingsArchiveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "archive [id]",
		Short: "Archive an Offering",
		Long: `Archives an Offering so it stops being served to new Customers while
existing subscribers keep their access. Omit the ID in a terminal to pick from
a list.

Reversibility: use ` + "`rc offerings restore <id>`" + ` to undo.

Confirmation: no prompt — soft, reversible state change.`,
		Example: `  rc offerings archive ofrng_default`,
		Args:    cobra.MaximumNArgs(1),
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
			offeringID, err := requireID(rt, argAt(args, 0), "offering", func() ([]PickerItem, error) {
				return offeringPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			o, err := client.Offerings.Archive(cmd.Context(), projectID, offeringID)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Archived %s", o.ID))
			return rt.Out.Render(o)
		},
	}
}

func newOfferingsRestoreCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "restore [id]",
		Short: "Restore an archived Offering",
		Long: `Restores a previously-archived Offering. Inverse of
` + "`rc offerings archive`" + `. Omit the ID in a terminal to pick from a list.

Reversibility: re-archive with ` + "`rc offerings archive <id>`" + `.

Confirmation: no prompt.`,
		Example: `  rc offerings restore ofrng_default`,
		Args:    cobra.MaximumNArgs(1),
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
			offeringID, err := requireID(rt, argAt(args, 0), "offering", func() ([]PickerItem, error) {
				return offeringPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			o, err := client.Offerings.Restore(cmd.Context(), projectID, offeringID)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Restored %s", o.ID))
			return rt.Out.Render(o)
		},
	}
}

func newOfferingsListCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List Offerings",
		Long:  `Lists the Offerings in the active project. The current Offering is marked with an asterisk.`,
		Example: `  rc offerings list
  rc offerings list --json | jq '.data.items[] | select(.is_current)'`,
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
			page, err := client.Offerings.List(cmd.Context(), projectID, opts)
			if err != nil {
				return err
			}

			if rt.CanPrompt() {
				items := make([]tui.BrowserItem, len(page.Items))
				for i, o := range page.Items {
					o := o
					items[i] = offeringToItem(cmd.Context(), client, projectID, o)
				}
				return tui.RunBrowserTable("Offerings", []string{"ID", "LOOKUP KEY", "DISPLAY NAME", "STATE"}, items)
			}

			rows := make([][]string, 0, len(page.Items))
			for _, o := range page.Items {
				current := " "
				if o.IsCurrent {
					current = "*"
				}
				rows = append(rows, []string{current, o.ID, o.LookupKey, o.DisplayName, string(o.State), formatMillis(o.CreatedAt)})
			}
			return renderList(rt, page, output.Table{
				Columns: []string{"", "ID", "LOOKUP KEY", "DISPLAY NAME", "STATE", "CREATED"},
				Rows:    rows,
			})
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

func newOfferingsShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "show [id]",
		Short:   "Show an Offering",
		Long:    `Shows an Offering's lookup key, display name, state, and whether it is current. Omit the ID in a terminal to pick from a list.`,
		Example: "  rc offerings show ofrng_default\n  rc offerings show                  # pick interactively",
		Args:    cobra.MaximumNArgs(1),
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
			offeringID, err := requireID(rt, argAt(args, 0), "offering", func() ([]PickerItem, error) {
				return offeringPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			o, err := client.Offerings.Get(cmd.Context(), projectID, offeringID)
			if err != nil {
				return err
			}
			if rt.CanPrompt() {
				item := offeringToItem(cmd.Context(), client, projectID, *o)
				return tui.RunBrowser("Offering", []tui.BrowserItem{item})
			}
			return rt.Out.Render(o)
		},
	}
}

const (
	offeringLookupKeyHint   = "Identifier apps use to fetch this Offering, e.g. premium_v2. Unique in the project; can't be changed later."
	offeringDisplayNameHint = "Label shown in the dashboard. Unique in the project."
)

// promptOfferingNames asks only for the names the flags left empty, and only
// when the CLI can prompt (a terminal, without --json or --no-input).
// Otherwise a missing name is an error naming it.
func promptOfferingNames(rt *Runtime, lookupKey, displayName *string) error {
	form := tui.Form(!rt.CanPrompt())
	if *lookupKey == "" {
		form.Field(huh.NewInput().Title("Lookup key").Description(offeringLookupKeyHint).Value(lookupKey).Validate(tui.Required("lookup key")))
	}
	if *displayName == "" {
		form.Field(huh.NewInput().Title("Display name").Description(offeringDisplayNameHint).Value(displayName).Validate(tui.Required("display name")))
	}
	return form.Run()
}

func offeringMetadata(cmd *cobra.Command, path string) (*api.OfferingMetadata, error) {
	if !cmd.Flags().Changed("metadata-file") {
		return nil, nil
	}
	if path == "" {
		return nil, usageError{fmt.Errorf("--metadata-file requires a path or - for stdin")}
	}
	data, err := readConfigBytes(path, maxConfigBytes)
	if err != nil {
		return nil, usageError{fmt.Errorf("--metadata-file: %w", err)}
	}
	var metadata api.OfferingMetadata
	if json.Unmarshal(data, &metadata) != nil || metadata == nil {
		return nil, usageError{fmt.Errorf("--metadata-file must contain one JSON object")}
	}
	return &metadata, nil
}

func newOfferingsCreateCmd() *cobra.Command {
	var lookupKey, displayName, metadataFile string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create an Offering",
		Long: `Creates an Offering in the active project. Add Packages afterward with
` + "`rc packages create`" + `. Prompts for the lookup key and display name when run
interactively.`,
		Example: `  rc offerings create --lookup-key default --display-name "Default"`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			metadata, err := offeringMetadata(cmd, metadataFile)
			if err != nil {
				return err
			}
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if err := promptOfferingNames(rt, &lookupKey, &displayName); err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			o, err := client.Offerings.Create(cmd.Context(), projectID, api.CreateOfferingRequest{
				LookupKey: lookupKey, DisplayName: displayName, Metadata: metadata,
			})
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Created offering %s", o.ID))
			return rt.Out.Render(o)
		},
	}
	cmd.Flags().StringVar(&lookupKey, "lookup-key", "", "identifier apps use to fetch the Offering; unique, can't be changed (required)")
	cmd.Flags().StringVar(&displayName, "display-name", "", "label shown in the dashboard; unique (required)")
	cmd.Flags().StringVar(&metadataFile, "metadata-file", "", "metadata as a JSON object from a file or - for stdin")
	return cmd
}

func newOfferingsDuplicateCmd() *cobra.Command {
	var lookupKey, displayName, paywallName string
	var noPaywall bool
	cmd := &cobra.Command{
		Use:   "duplicate [id]",
		Short: "Duplicate an Offering and its Packages",
		Long: `Copies an Offering into a new one with the given lookup key and display name.
The copy's Packages attach the same Products. Its paywall is copied as an
unpublished draft, along with its RC Billing checkout configuration. When the
Offering has a default Flow, that whole Flow is copied instead, and the copy's
default_flow_id is the new Flow: publish it with rc flows publish
<default_flow_id>, not rc paywalls publish, so every screen goes live. Pass
--no-paywall to copy only the Packages. The copy is never current, and copying
an archived Offering gives an active one. Omit the ID in a terminal to pick
from a list; prompts for a missing lookup key or display name when run
interactively.

Confirmation: no prompt — creates a new Offering and leaves the source unchanged.`,
		Example: `  rc offerings duplicate ofrng_default --lookup-key default_v2 --display-name "Default v2"
  rc offerings duplicate ofrng_default --lookup-key packages_only --display-name "Packages only" --no-paywall`,
		Args: cobra.MaximumNArgs(1),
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
			offeringID, err := requireID(rt, argAt(args, 0), "offering", func() ([]PickerItem, error) {
				return offeringPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			if err := promptOfferingNames(rt, &lookupKey, &displayName); err != nil {
				return err
			}
			body := api.DuplicateOfferingRequest{LookupKey: lookupKey, DisplayName: displayName}
			if noPaywall {
				body.IncludePaywall = new(false)
			}
			if cmd.Flags().Changed("paywall-name") {
				body.PaywallName = &paywallName
			}
			o, err := client.Offerings.Duplicate(cmd.Context(), projectID, offeringID, body)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Duplicated %s as %s", offeringID, o.ID))
			if err := rt.Out.Render(o); err != nil {
				return err
			}
			switch {
			case o.DefaultFlowID != nil:
				rt.Out.Blank()
				rt.Out.Hint("Publish the whole Flow when ready: rc flows publish " + *o.DefaultFlowID)
			case o.PaywallID != nil:
				rt.Out.Blank()
				rt.Out.Hint("Publish when ready: rc paywalls publish " + *o.PaywallID)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&lookupKey, "lookup-key", "", "identifier apps use to fetch the copy; unique, can't be changed (required)")
	cmd.Flags().StringVar(&displayName, "display-name", "", "label of the copy shown in the dashboard; unique (required)")
	cmd.Flags().BoolVar(&noPaywall, "no-paywall", false, "copy only the Packages, not the paywall, default Flow, or RC Billing checkout configuration")
	cmd.Flags().StringVar(&paywallName, "paywall-name", "", "name of the copied paywall (default: \"<source name> (copy)\")")
	cmd.MarkFlagsMutuallyExclusive("no-paywall", "paywall-name")
	return cmd
}

func newOfferingsUpdateCmd() *cobra.Command {
	var displayName, metadataFile string
	cmd := &cobra.Command{
		Use:   "update [id]",
		Short: "Update an Offering",
		Long:  `Updates an Offering's display name or replaces its metadata. Omit the ID in a terminal to pick from a list. To make an Offering current, use ` + "`rc offerings set-current`" + `.`,
		Example: `  rc offerings update ofrng_default --display-name "Default"
  rc offerings update ofrng_default --metadata-file metadata.json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			metadata, err := offeringMetadata(cmd, metadataFile)
			if err != nil {
				return err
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
			offeringID, err := requireID(rt, argAt(args, 0), "offering", func() ([]PickerItem, error) {
				return offeringPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			body := api.UpdateOfferingRequest{Metadata: metadata}
			if cmd.Flags().Changed("display-name") {
				body.DisplayName = &displayName
			}
			o, err := client.Offerings.Update(cmd.Context(), projectID, offeringID, body)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Updated %s", o.ID))
			return rt.Out.Render(o)
		},
	}
	cmd.Flags().StringVar(&displayName, "display-name", "", "new display name")
	cmd.Flags().StringVar(&metadataFile, "metadata-file", "", "replace metadata with a JSON object from a file or - for stdin ({} clears it)")
	return cmd
}

func newOfferingsDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "delete [id]",
		Annotations: requiresConfirmation(),
		Short:       "Delete an Offering",
		Long: `Permanently deletes an Offering from the project. Omit the ID in a
terminal to pick from a list.

Reversibility: irreversible. Prefer ` + "`rc offerings archive`" + ` for
reversible removal.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc offerings delete ofrng_default --yes`,
		Args:    cobra.MaximumNArgs(1),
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
			offeringID, err := requireID(rt, argAt(args, 0), "offering", func() ([]PickerItem, error) {
				return offeringPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Delete offering %q?", offeringID)); err != nil {
				return err
			}
			if err := client.Offerings.Delete(cmd.Context(), projectID, offeringID); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Deleted %s", offeringID))
			return rt.Out.Render(map[string]any{"ok": true, "id": offeringID})
		},
	}
}

// ── browser helpers ──────────────────────────────────────────────────────────

func offeringToItem(ctx context.Context, client *api.Client, projectID string, o api.Offering) tui.BrowserItem {
	state := string(o.State)
	meta := state
	if o.IsCurrent {
		meta = "current · " + meta
	}
	offeringURL := dashboardURL(projectID, "offerings", o.ID)
	return tui.BrowserItem{
		ID:     o.ID,
		Label:  o.LookupKey,
		Meta:   meta,
		Row:    []string{o.ID, o.LookupKey, o.DisplayName, state},
		WebURL: offeringURL,
		Fields: []tui.BrowserField{
			{Key: "ID", Value: o.ID},
			{Key: "Lookup key", Value: o.LookupKey},
			{Key: "Display name", Value: o.DisplayName},
			{Key: "State", Value: state},
			{Key: "Current", Value: fmt.Sprintf("%v", o.IsCurrent)},
			{Key: "Created", Value: formatMillis(o.CreatedAt)},
		},
		AutoLoad: func() ([]tui.BrowserSection, error) {
			var sections []tui.BrowserSection

			// Packages — selectable, drills to package detail
			pp, err := client.Packages.List(ctx, projectID, o.ID, api.ListOptions{All: true})
			if err != nil {
				return nil, err
			}
			{
				sec := tui.BrowserSection{
					Title: "Packages",
					Cols:  []string{"LOOKUP KEY", "DISPLAY NAME", "POSITION"},
					Empty: "no packages",
				}
				for _, p := range pp.Items {
					p := p
					item := packageToItem(ctx, client, projectID, o.ID, p)
					pos := ""
					if p.Position != nil {
						pos = fmt.Sprintf("%d", *p.Position)
					}
					sec.Rows = append(sec.Rows, tui.BrowserSectionRow{
						Cells: []string{p.LookupKey, p.DisplayName, pos},
						Item:  &item,
					})
				}
				sections = append(sections, sec)
			}

			// Paywalls — selectable, drills to paywall detail (leaf)
			pws, err := client.Paywalls.List(ctx, projectID, api.ListOptions{All: true})
			if err == nil {
				sec := tui.BrowserSection{
					Title: "Paywalls",
					Cols:  []string{"NAME", "PUBLISHED"},
					Empty: "no paywalls",
				}
				for _, pw := range pws.Items {
					if pw.OfferingID != o.ID {
						continue
					}
					pw := pw
					item := paywallToItem(projectID, pw)
					sec.Rows = append(sec.Rows, tui.BrowserSectionRow{
						Cells: []string{pw.Name, formatPublishedAt(pw.PublishedAt)},
						Item:  &item,
					})
				}
				sections = append(sections, sec)
			}

			return sections, nil
		},
	}
}

// packageToItem builds a detail item for a package, with its products loaded via AutoLoad.
func packageToItem(ctx context.Context, client *api.Client, projectID, offeringID string, p api.Package) tui.BrowserItem {
	offeringURL := dashboardURL(projectID, "offerings", offeringID)
	return tui.BrowserItem{
		ID:     p.ID,
		Label:  p.LookupKey,
		Meta:   p.DisplayName,
		WebURL: offeringURL,
		Fields: []tui.BrowserField{
			{Key: "ID", Value: p.ID},
			{Key: "Lookup key", Value: p.LookupKey},
			{Key: "Display name", Value: p.DisplayName},
			{Key: "Created", Value: formatMillis(p.CreatedAt)},
		},
		AutoLoad: func() ([]tui.BrowserSection, error) {
			prods, err := client.Packages.ListProducts(ctx, projectID, p.ID, api.ListOptions{All: true})
			if err != nil {
				return nil, err
			}
			sec := tui.BrowserSection{
				Title: "Products",
				Cols:  []string{"DISPLAY NAME", "STORE ID", "TYPE", "STATE"},
				Empty: "no products attached",
			}
			for _, association := range prods.Items {
				prod := association.Product
				item := productToItem(prod)
				sec.Rows = append(sec.Rows, tui.BrowserSectionRow{
					Cells: []string{derefStr(prod.DisplayName), prod.StoreIdentifier, string(prod.Type), string(prod.State)},
					Item:  &item,
				})
			}
			return []tui.BrowserSection{sec}, nil
		},
	}
}

// paywallToItem builds a leaf detail item for a paywall.
func paywallToItem(projectID string, pw api.Paywall) tui.BrowserItem {
	scaleFonts := "no"
	if pw.AutomaticallyScaleFontSize {
		scaleFonts = "yes"
	}
	return tui.BrowserItem{
		ID:     pw.ID,
		Label:  pw.Name,
		Meta:   formatPublishedAt(pw.PublishedAt),
		WebURL: dashboardURL(projectID, "offerings"),
		Fields: []tui.BrowserField{
			{Key: "ID", Value: pw.ID},
			{Key: "Name", Value: pw.Name},
			{Key: "Auto-scale fonts", Value: scaleFonts},
			{Key: "Created", Value: formatMillis(int64(pw.CreatedAt))},
			{Key: "Published", Value: formatPublishedAt(pw.PublishedAt)},
		},
	}
}

func newOfferingsPackagesCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use:   "packages [offering-id]",
		Short: "List Packages in an Offering",
		Long: `Lists the Packages that belong to an Offering. Omit the Offering ID in a
terminal to pick from a list.`,
		Example: `  rc offerings packages ofrng_default
  rc offerings packages ofrng_default --json | jq '.data.items[].lookup_key'`,
		Args: cobra.MaximumNArgs(1),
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
			offeringID, err := requireID(rt, argAt(args, 0), "offering", func() ([]PickerItem, error) {
				return offeringPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			page, err := client.Packages.List(cmd.Context(), projectID, offeringID, opts)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, p := range page.Items {
				rows = append(rows, []string{p.ID, p.LookupKey, p.DisplayName, formatMillis(p.CreatedAt)})
			}
			return renderList(rt, page, output.Table{
				Columns: []string{"ID", "LOOKUP KEY", "DISPLAY NAME", "CREATED"},
				Rows:    rows,
			})
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

// ── picker helpers ───────────────────────────────────────────────────────────

func offeringPickerItems(ctx context.Context, client *api.Client, projectID string) ([]PickerItem, error) {
	page, err := pickerPage(client.Offerings.List(ctx, projectID, pickerListOptions))
	if err != nil {
		return nil, err
	}
	items := make([]PickerItem, len(page.Items))
	for i, o := range page.Items {
		label := o.LookupKey
		if o.DisplayName != "" {
			label = fmt.Sprintf("%s  (%s)", o.DisplayName, o.LookupKey)
		}
		if o.IsCurrent {
			label = "* " + label
		}
		items[i] = PickerItem{ID: o.ID, Label: label}
	}
	return items, nil
}

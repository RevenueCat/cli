package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

// App types verified against fixtures. New types should be added to the
// select picker as the platform grows.
var appTypes = []huh.Option[string]{
	huh.NewOption("App Store", "app_store"),
	huh.NewOption("Play Store", "play_store"),
	huh.NewOption("Amazon", "amazon"),
	huh.NewOption("Roku", "roku"),
	huh.NewOption("Stripe", "stripe"),
	huh.NewOption("Web Billing", "rc_billing"),
	huh.NewOption("Paddle", "paddle"),
}

func newAppsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "apps",
		Aliases: []string{"app"},
		Short:   "Manage apps in a Project",
		Long: `An App is a per-platform connection in a Project — one App Store, Play Store,
Amazon, Stripe, Web Billing, Roku, or Paddle app each. Apps hold the store
credentials RevenueCat uses to validate purchases and the public SDK keys your
client apps configure with.`,
		Example: `  rc apps list
  rc apps create --name "Acme iOS" --type app_store --bundle-id com.acme.app`,
	}
	cmd.AddCommand(
		newAppsListCmd(),
		newAppsShowCmd(),
		newAppsCreateCmd(),
		newAppsUpdateCmd(),
		newAppsDeleteCmd(),
		newAppsAppleCmd(),
		newAppsKeysCmd(),
		newAppsStoreKitConfigCmd(),
	)
	return cmd
}

func newAppsListCmd() *cobra.Command {
	var bundleID, packageName string
	var allProjects bool
	var opts api.ListOptions
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "list-apps"),
		Use:         "list",
		Short:       "List apps",
		Long: `Lists the apps in the active Project with their platform type and store-credential
status. App Store apps show whether Apple credentials are configured.

Pass --all-projects to span every project the credential can access and locate
an app org-wide by store identifier. --bundle-id matches App Store and legacy
Mac App Store bundle IDs; --package-name matches Play Store and Amazon package
names.`,
		Example: `  rc apps list
  rc apps list --json | jq '.data.items[].id'
  rc apps list --all-projects --bundle-id com.acme.app   # locate an app org-wide`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			client, err := rt.API()
			if err != nil {
				return err
			}
			filtered := bundleID != "" || packageName != ""

			// The single-project path keeps the server's page envelope for
			// --json consumers; the cross-project sweep has no single server
			// page, so it renders a synthetic one.
			var page *api.Page[api.App]
			if allProjects {
				projects, err := client.Projects.List(cmd.Context(), api.ListOptions{All: true})
				if err != nil {
					return err
				}
				page = &api.Page[api.App]{Object: "list"}
				for _, p := range projects.Items {
					apps, err := client.Apps.List(cmd.Context(), p.ID, api.ListOptions{All: true})
					if err != nil {
						return err
					}
					for _, a := range apps.Items {
						if a.ProjectID == "" {
							a.ProjectID = p.ID
						}
						page.Items = append(page.Items, a)
					}
				}
			} else {
				projectID, err := requireProject(rt)
				if err != nil {
					return err
				}
				if filtered {
					// A store-identifier filter is a lookup: it must see every app, not one page.
					opts = api.ListOptions{All: true}
				}
				page, err = client.Apps.List(cmd.Context(), projectID, opts)
				if err != nil {
					return err
				}
				for i := range page.Items {
					if page.Items[i].ProjectID == "" {
						page.Items[i].ProjectID = projectID
					}
				}
			}
			page.Items = filterAppsByStoreIdentifier(page.Items, bundleID, packageName)
			apps := page.Items

			columns := []string{"ID", "NAME", "TYPE", "CREATED", "CREDENTIALS"}
			if allProjects {
				columns = append([]string{"PROJECT"}, columns...)
			}

			if rt.CanPrompt() {
				if len(apps) == 0 && filtered {
					rt.Out.Info("No apps matched.")
					return nil
				}
				items := make([]tui.BrowserItem, len(apps))
				for i, a := range apps {
					item := appToItem(a.ProjectID, a)
					if allProjects {
						item.Row = append([]string{a.ProjectID}, item.Row...)
						item.Fields = append([]tui.BrowserField{{Key: "Project", Value: a.ProjectID}}, item.Fields...)
					}
					items[i] = item
				}
				err := tui.RunBrowserTable("Apps", columns, items)
				appleHintForListedApps(rt, apps, allProjects, filtered)
				return err
			}

			rows := make([][]string, 0, len(apps))
			for _, a := range apps {
				row := []string{a.ID, a.Name, string(a.Type), formatMillis(a.CreatedAt), appCredentialStatus(a)}
				if allProjects {
					row = append([]string{a.ProjectID}, row...)
				}
				rows = append(rows, row)
			}
			if err := renderList(rt, page, output.Table{
				Columns: columns,
				Rows:    rows,
			}); err != nil {
				return err
			}
			appleHintForListedApps(rt, apps, allProjects, filtered)
			return nil
		},
	}
	cmd.Flags().StringVar(&bundleID, "bundle-id", "", "only apps with this App Store / Mac App Store bundle ID")
	cmd.Flags().StringVar(&packageName, "package-name", "", "only apps with this Play Store / Amazon package name")
	cmd.Flags().BoolVar(&allProjects, "all-projects", false, "list apps across every project, not just the active one")
	cmd.MarkFlagsMutuallyExclusive("bundle-id", "package-name")
	addListFlags(cmd, &opts)
	for _, filter := range []string{"all-projects", "bundle-id", "package-name"} {
		for _, page := range []string{"limit", "cursor"} {
			cmd.MarkFlagsMutuallyExclusive(filter, page)
		}
	}
	return cmd
}

// appleHintForListedApps scopes the Apple-credentials nudge to where it's
// actionable: in a single project the plain hint works as-is; org-wide the
// suggested command needs the app's own project, and an unfiltered sweep
// would repeat it for every half-configured app in the org, so it's dropped.
func appleHintForListedApps(rt *Runtime, apps []api.App, allProjects, filtered bool) {
	if !allProjects {
		appleSetupHintForApps(rt, apps)
		return
	}
	if !filtered {
		return
	}
	for _, a := range apps {
		if string(a.Type) != "app_store" || a.AppStore == nil {
			continue
		}
		if !a.AppStore.SubscriptionKeyConfigured || !a.AppStore.AppStoreConnectAPIKeyConfigured {
			rt.Out.Warn(fmt.Sprintf("%s is missing Apple credentials — App Store purchases can't be validated until they're set.", a.ID))
			rt.Out.Hint(fmt.Sprintf("Fix it:  rc setup apple %s --project-id %s  (interactive Apple sign-in with 2FA)", a.ID, a.ProjectID))
		}
	}
}

// filterAppsByStoreIdentifier keeps apps matching the given store identifier
// (the flags are mutually exclusive). Bundle IDs compare case-insensitively
// (Apple treats them that way); package names are case-sensitive.
func filterAppsByStoreIdentifier(apps []api.App, bundleID, packageName string) []api.App {
	if bundleID == "" && packageName == "" {
		return apps
	}
	var out []api.App
	for _, a := range apps {
		switch {
		case bundleID != "" && a.AppStore != nil && strings.EqualFold(a.AppStore.BundleID, bundleID):
			out = append(out, a)
		case bundleID != "" && a.MacAppStore != nil && strings.EqualFold(a.MacAppStore.BundleID, bundleID):
			out = append(out, a)
		case packageName != "" && a.PlayStore != nil && a.PlayStore.PackageName == packageName:
			out = append(out, a)
		case packageName != "" && a.Amazon != nil && a.Amazon.PackageName == packageName:
			out = append(out, a)
		}
	}
	return out
}

func newAppsShowCmd() *cobra.Command {
	return &cobra.Command{
		Annotations: withOperations(nil, "get-app"),
		Use:         "show [id]",
		Short:       "Show an app",
		Long:        `Shows an app's platform type, store configuration, and credential status. Omit the ID in a terminal to pick from a list.`,
		Example:     "  rc apps show app_x\n  rc apps show                 # pick interactively",
		Args:        cobra.MaximumNArgs(1),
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
				page, err := pickerPage(client.Apps.List(cmd.Context(), projectID, pickerListOptions))
				if err != nil {
					return nil, err
				}
				items := make([]PickerItem, len(page.Items))
				for i, a := range page.Items {
					items[i] = PickerItem{ID: a.ID, Label: fmt.Sprintf("%s  (%s)", a.Name, string(a.Type))}
				}
				return items, nil
			})
			if err != nil {
				return err
			}
			a, err := client.Apps.Get(cmd.Context(), projectID, appID)
			if err != nil {
				return err
			}
			if rt.CanPrompt() {
				item := appToItem(projectID, *a)
				err := tui.RunBrowser("App", []tui.BrowserItem{item})
				appleSetupHintForApps(rt, []api.App{*a})
				return err
			}
			appleSetupHintForApps(rt, []api.App{*a})
			return rt.Out.Render(a)
		},
	}
}

func newAppsCreateCmd() *cobra.Command {
	var name, appType string
	var bundleID, packageName, sharedSecret string
	var subscriptionPrivateKey, subscriptionKeyID, subscriptionKeyIssuer string
	var appStoreConnectAPIKey, appStoreConnectAPIKeyID, appStoreConnectAPIKeyIssuer, appStoreConnectVendorNumber string
	var stripeAccountID, appName, defaultCurrency, supportEmail string
	var rokuAPIKey, rokuChannelID, rokuChannelName string
	var paddleAPIKey string
	var paddleSandbox bool
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "create-app"),
		Use:         "create",
		Short:       "Create an app",
		Long: `Creates an app of a given platform type in the active Project. Prompts for the
name, type, and the platform's required identifier (bundle ID, package name, or
app name) when run interactively.

App Store apps still need Apple credentials before purchases validate — finish
with rc setup apple.`,
		Example: `  rc apps create --name "Acme iOS" --type app_store --bundle-id com.acme.app
  rc apps create --name "Acme Android" --type play_store --package-name com.acme.app`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if rt.CanPrompt() {
				form := tui.Form(rt.Globals.NoInput).
					Field(huh.NewInput().Title("App name").Value(&name).Validate(tui.Required("name")))
				if appType == "" {
					form.Field(huh.NewSelect[string]().Title("Type").Options(appTypes...).Value(&appType))
				}
				if err := form.Run(); err != nil {
					return err
				}
			}
			if name == "" {
				return fmt.Errorf("--name is required")
			}
			if !validAppType(appType) {
				return fmt.Errorf("--type is required: app_store|play_store|amazon|roku|stripe|rc_billing|paddle")
			}
			if err := promptForAppPlatformFields(rt, appType, &bundleID, &packageName, &appName); err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			body := api.AppCreate{Name: name, Type: appType}
			switch appType {
			case "amazon":
				body.Amazon = &api.AmazonAppConfig{PackageName: packageName, SharedSecret: ptrIfSet(sharedSecret)}
			case "app_store":
				body.AppStore = &api.AppStoreAppConfig{
					BundleID:                    bundleID,
					SharedSecret:                ptrIfSet(sharedSecret),
					SubscriptionPrivateKey:      ptrIfSet(subscriptionPrivateKey),
					SubscriptionKeyID:           ptrIfSet(subscriptionKeyID),
					SubscriptionKeyIssuer:       ptrIfSet(subscriptionKeyIssuer),
					AppStoreConnectAPIKey:       ptrIfSet(appStoreConnectAPIKey),
					AppStoreConnectAPIKeyID:     ptrIfSet(appStoreConnectAPIKeyID),
					AppStoreConnectAPIKeyIssuer: ptrIfSet(appStoreConnectAPIKeyIssuer),
					AppStoreConnectVendorNumber: ptrIfSet(appStoreConnectVendorNumber),
				}
			case "paddle":
				body.Paddle = &api.PaddleAppConfig{
					PaddleAPIKey:    ptrIfSet(paddleAPIKey),
					PaddleIsSandbox: ptrBoolIfChanged(cmd, "paddle-sandbox", paddleSandbox),
				}
			case "play_store":
				body.PlayStore = &api.PlayStoreAppConfig{PackageName: packageName}
			case "rc_billing":
				body.RCBilling = &api.RCBillingConfig{
					AppName:         appName,
					DefaultCurrency: ptrIfSet(defaultCurrency),
					StripeAccountID: ptrIfSet(stripeAccountID),
					SupportEmail:    ptrIfSet(supportEmail),
				}
			case "roku":
				body.Roku = &api.RokuAppConfig{
					RokuAPIKey:      ptrIfSet(rokuAPIKey),
					RokuChannelID:   ptrIfSet(rokuChannelID),
					RokuChannelName: ptrIfSet(rokuChannelName),
				}
			case "stripe":
				body.Stripe = &api.StripeAppConfig{StripeAccountID: ptrIfSet(stripeAccountID)}
			}
			a, err := client.Apps.Create(cmd.Context(), projectID, body)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Created app %s", a.ID))
			if appType == "app_store" && subscriptionPrivateKey == "" {
				rt.Out.Warn("Apple credentials are still required before App Store purchases can be validated.")
				rt.Out.Hint(fmt.Sprintf("Next:  rc setup apple %s  (Apple sign-in with 2FA — a human must run this)", a.ID))
			}
			return rt.Out.Render(a)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "app name (required)")
	cmd.Flags().StringVar(&appType, "type", "", "app type: app_store|play_store|amazon|roku|stripe|rc_billing|paddle")
	cmd.Flags().StringVar(&bundleID, "bundle-id", "", "Apple bundle identifier for app_store")
	cmd.Flags().StringVar(&packageName, "package-name", "", "store package name for play_store or amazon")
	cmd.Flags().StringVar(&sharedSecret, "shared-secret", "", "Apple or Amazon shared secret")
	cmd.Flags().StringVar(&subscriptionPrivateKey, "subscription-private-key", "", "App Store subscription private key PEM")
	cmd.Flags().StringVar(&subscriptionKeyID, "subscription-key-id", "", "App Store subscription key ID")
	cmd.Flags().StringVar(&subscriptionKeyIssuer, "subscription-key-issuer", "", "App Store subscription key issuer ID")
	cmd.Flags().StringVar(&appStoreConnectAPIKey, "app-store-connect-api-key", "", "App Store Connect API key PEM")
	cmd.Flags().StringVar(&appStoreConnectAPIKeyID, "app-store-connect-api-key-id", "", "App Store Connect API key ID")
	cmd.Flags().StringVar(&appStoreConnectAPIKeyIssuer, "app-store-connect-api-key-issuer", "", "App Store Connect API key issuer ID")
	cmd.Flags().StringVar(&appStoreConnectVendorNumber, "app-store-connect-vendor-number", "", "App Store Connect vendor number")
	cmd.Flags().StringVar(&stripeAccountID, "stripe-account-id", "", "connected Stripe account ID for stripe or rc_billing")
	cmd.Flags().StringVar(&appName, "app-name", "", "checkout app name for rc_billing")
	cmd.Flags().StringVar(&defaultCurrency, "default-currency", "", "ISO 4217 currency code for rc_billing")
	cmd.Flags().StringVar(&supportEmail, "support-email", "", "support email for rc_billing")
	cmd.Flags().StringVar(&rokuAPIKey, "roku-api-key", "", "Roku Pay API key")
	cmd.Flags().StringVar(&rokuChannelID, "roku-channel-id", "", "Roku channel ID")
	cmd.Flags().StringVar(&rokuChannelName, "roku-channel-name", "", "Roku channel name")
	cmd.Flags().StringVar(&paddleAPIKey, "paddle-api-key", "", "Paddle server-side API key")
	cmd.Flags().BoolVar(&paddleSandbox, "paddle-sandbox", false, "mark Paddle app as sandbox")
	return cmd
}

func promptForAppPlatformFields(rt *Runtime, appType string, bundleID, packageName, appName *string) error {
	if rt.CanPrompt() {
		form := tui.Form(rt.Globals.NoInput)
		switch appType {
		case "amazon":
			form.Field(huh.NewInput().Title("Package name").Value(packageName).Validate(tui.Required("package name")))
		case "app_store":
			form.Field(huh.NewInput().Title("Bundle ID").Value(bundleID).Validate(tui.Required("bundle ID")))
		case "play_store":
			form.Field(huh.NewInput().Title("Package name").Value(packageName).Validate(tui.Required("package name")))
		case "rc_billing":
			form.Field(huh.NewInput().Title("App name").Value(appName).Validate(tui.Required("app name")))
		default:
			return nil
		}
		return form.Run()
	}
	// Non-interactive: the platform's required identifier must come from a flag.
	switch appType {
	case "amazon", "play_store":
		if *packageName == "" {
			return fmt.Errorf("--package-name is required for %s", appType)
		}
	case "app_store":
		if *bundleID == "" {
			return fmt.Errorf("--bundle-id is required for app_store")
		}
	case "rc_billing":
		if *appName == "" {
			return fmt.Errorf("--app-name is required for rc_billing")
		}
	}
	return nil
}

func validAppType(appType string) bool {
	switch appType {
	case "amazon", "app_store", "paddle", "play_store", "rc_billing", "roku", "stripe":
		return true
	default:
		return false
	}
}

func newAppsUpdateCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "update-app"),
		Use:         "update [id]",
		Short:       "Update an app",
		Long:        `Updates an app's name. Only the flags you pass change; omit the ID in a terminal to pick from a list.`,
		Example:     `  rc apps update app_x --name "Acme iOS (prod)"`,
		Args:        cobra.MaximumNArgs(1),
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
				page, err := pickerPage(client.Apps.List(cmd.Context(), projectID, pickerListOptions))
				if err != nil {
					return nil, err
				}
				items := make([]PickerItem, len(page.Items))
				for i, a := range page.Items {
					items[i] = PickerItem{ID: a.ID, Label: fmt.Sprintf("%s  (%s)", a.Name, string(a.Type))}
				}
				return items, nil
			})
			if err != nil {
				return err
			}
			body := api.UpdateAppRequest{}
			if cmd.Flags().Changed("name") {
				body.Name = &name
			}
			a, err := client.Apps.Update(cmd.Context(), projectID, appID, body)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Updated %s", a.ID))
			return rt.Out.Render(a)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "new name")
	return cmd
}

func newAppsDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "delete [id]",
		Annotations: withOperations(requiresConfirmation(), "delete-app"),
		Short:       "Delete an app",
		Long: `Permanently deletes an app from the project. Disconnects RevenueCat
from the underlying store integration; existing customer data is retained
but no longer associated with this app.

Reversibility: irreversible.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc apps delete app_old --yes`,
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
			appID, err := requireID(rt, argAt(args, 0), "app", func() ([]PickerItem, error) {
				page, err := pickerPage(client.Apps.List(cmd.Context(), projectID, pickerListOptions))
				if err != nil {
					return nil, err
				}
				items := make([]PickerItem, len(page.Items))
				for i, a := range page.Items {
					items[i] = PickerItem{ID: a.ID, Label: fmt.Sprintf("%s  (%s)", a.Name, string(a.Type))}
				}
				return items, nil
			})
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Delete app %q?", appID)); err != nil {
				return err
			}
			if err := client.Apps.Delete(cmd.Context(), projectID, appID); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Deleted %s", appID))
			return rt.Out.Render(map[string]any{"ok": true, "id": appID})
		},
	}
}

// ── browser helpers ──────────────────────────────────────────────────────────

func appToItem(projectID string, a api.App) tui.BrowserItem {
	return tui.BrowserItem{
		ID:     a.ID,
		Label:  a.Name,
		Meta:   string(a.Type),
		Row:    []string{a.ID, a.Name, string(a.Type), formatMillis(a.CreatedAt), appCredentialStatus(a)},
		WebURL: dashboardURL(projectID, "apps", a.ID),
		Fields: []tui.BrowserField{
			{Key: "ID", Value: a.ID},
			{Key: "Name", Value: a.Name},
			{Key: "Type", Value: string(a.Type)},
			{Key: "Created", Value: formatMillis(a.CreatedAt)},
			{Key: "Credentials", Value: appCredentialStatus(a)},
		},
	}
}

// appCredentialStatus summarizes store-credential readiness for list views.
// Only App Store apps have CLI-checkable credential state today.
func appCredentialStatus(a api.App) string {
	if string(a.Type) != "app_store" || a.AppStore == nil {
		return "—"
	}
	switch {
	case a.AppStore.SubscriptionKeyConfigured && a.AppStore.AppStoreConnectAPIKeyConfigured:
		return "ready"
	case a.AppStore.SubscriptionKeyConfigured || a.AppStore.AppStoreConnectAPIKeyConfigured:
		return "partial — run: rc setup apple"
	default:
		return "missing — run: rc setup apple"
	}
}

// appleSetupHintForApps explains the CREDENTIALS column when any App Store
// app still needs Apple keys: without them RevenueCat cannot validate App
// Store purchases or manage products.
func appleSetupHintForApps(rt *Runtime, apps []api.App) {
	for _, a := range apps {
		if string(a.Type) != "app_store" || a.AppStore == nil {
			continue
		}
		if !a.AppStore.SubscriptionKeyConfigured || !a.AppStore.AppStoreConnectAPIKeyConfigured {
			rt.Out.Warn(fmt.Sprintf("%s is missing Apple credentials — App Store purchases can't be validated until they're set.", a.ID))
			rt.Out.Hint(fmt.Sprintf("Fix it:  rc setup apple %s  (interactive Apple sign-in with 2FA)", a.ID))
		}
	}
}

func newAppsKeysCmd() *cobra.Command {
	return &cobra.Command{
		Annotations: withOperations(nil, "list-app-public-api-keys"),
		Use:         "keys [app-id]",
		Short:       "List public SDK API keys for an app",
		Long: `Lists the typed public API keys used to configure RevenueCat SDKs.
These are client-side public keys, not secret RevenueCat API keys.`,
		Example: `  rc apps keys app_abc
  rc apps keys app_abc --json --no-input`,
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
				page, err := pickerPage(client.Apps.List(cmd.Context(), projectID, pickerListOptions))
				if err != nil {
					return nil, err
				}
				items := make([]PickerItem, len(page.Items))
				for i, a := range page.Items {
					items[i] = PickerItem{ID: a.ID, Label: fmt.Sprintf("%s  (%s)", a.Name, string(a.Type))}
				}
				return items, nil
			})
			if err != nil {
				return err
			}
			keys, err := client.Apps.PublicAPIKeys(cmd.Context(), projectID, appID)
			if err != nil {
				return err
			}
			rows := make([][]string, len(keys.Items))
			rawItems := make([]map[string]any, len(keys.Items))
			for i, key := range keys.Items {
				keyType := publicSDKKeyType(key.Key)
				rows[i] = []string{key.ID, keyType, string(key.Environment), key.Key, formatMillis(key.CreatedAt)}
				rawItems[i] = map[string]any{
					"id": key.ID, "object": key.Object, "app_id": key.AppID, "key": key.Key,
					"key_type": keyType, "environment": key.Environment, "created_at": key.CreatedAt,
				}
			}
			// The custom URL scheme belongs with SDK integration values: apps
			// register it for paywall preview and redemption deep links.
			scheme := ""
			if app, err := client.Apps.Get(cmd.Context(), projectID, appID); err == nil {
				scheme = app.CustomURLScheme
			}
			if err := rt.Out.RenderTable(output.Table{
				Columns: []string{"ID", "STORE / KEY TYPE", "API ENVIRONMENT", "PUBLIC SDK KEY", "CREATED"},
				Rows:    rows,
				Raw: map[string]any{
					"object": keys.Object, "items": rawItems, "next_page": keys.NextPage, "url": keys.URL,
					"custom_url_scheme": scheme,
				},
			}); err != nil {
				return err
			}
			if scheme != "" {
				rt.Out.Info("Custom URL scheme (register for paywall preview / redemption links): " + scheme)
			}
			return nil
		},
	}
}

func publicSDKKeyType(key string) string {
	switch {
	case strings.HasPrefix(key, "test_"):
		return "Test Store"
	case strings.HasPrefix(key, "appl_"):
		return "App Store"
	case strings.HasPrefix(key, "goog_"):
		return "Google Play"
	case strings.HasPrefix(key, "amaz_"):
		return "Amazon Appstore"
	case strings.HasPrefix(key, "strp_"):
		return "Stripe"
	default:
		return "Public SDK"
	}
}

func newAppsStoreKitConfigCmd() *cobra.Command {
	var outputPath string
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "get-app-storekit-config"),
		Use:         "storekit-config [app-id]",
		Aliases:     []string{"storekit"},
		Short:       "Export an app's StoreKit configuration",
		Long: `Exports the StoreKit configuration file for an App Store app — the Products,
prices, and subscription groups Xcode uses to run StoreKit testing without the
sandbox. Prints JSON to stdout, or writes it with --output. Omit the app ID in a
terminal to pick from a list.`,
		Example: `  rc apps storekit-config app_x
  rc apps storekit-config app_x --output Products.storekit`,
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
				page, err := pickerPage(client.Apps.List(cmd.Context(), projectID, pickerListOptions))
				if err != nil {
					return nil, err
				}
				items := make([]PickerItem, len(page.Items))
				for i, a := range page.Items {
					items[i] = PickerItem{ID: a.ID, Label: fmt.Sprintf("%s  (%s)", a.Name, string(a.Type))}
				}
				return items, nil
			})
			if err != nil {
				return err
			}
			cfg, err := client.Apps.StoreKitConfig(cmd.Context(), projectID, appID)
			if err != nil {
				return err
			}
			if outputPath != "" {
				b, err := json.MarshalIndent(cfg.Contents, "", "  ")
				if err != nil {
					return err
				}
				b = append(b, '\n')
				if err := os.WriteFile(outputPath, b, 0o600); err != nil {
					return err
				}
				rt.Out.Success(fmt.Sprintf("Wrote %s", outputPath))
				return rt.Out.Render(map[string]any{"ok": true, "app_id": appID, "path": outputPath})
			}
			return rt.Out.RenderJSON(cfg)
		},
	}
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "write StoreKit JSON contents to a file")
	return cmd
}

func ptrIfSet(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func ptrBoolIfChanged(cmd *cobra.Command, name string, v bool) *bool {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	return &v
}

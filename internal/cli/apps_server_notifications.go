package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newAppsServerNotificationsCmd() *cobra.Command {
	var environments []string
	var overwrite bool
	cmd := &cobra.Command{
		Annotations: withOperations(requiresConfirmationWhen("Only with --overwrite."), "configure-app-store-server-notifications"),
		Use:         "server-notifications [app-id]",
		Short:       "Send Apple server notifications to RevenueCat",
		Long: `Sets RevenueCat's App Store Server Notifications URL on an App Store app in App
Store Connect, using the App Store Connect API key saved on the app. Sets both
sandbox and production unless you pass --environment.

If App Store Connect already sends notifications to another URL, the command
fails and leaves that URL alone. Pass --overwrite to replace it; whatever
receives them today then stops getting them.

Confirmation: only with --overwrite. Prompts under TTY; pass --yes to skip.
Required under --no-input.`,
		Example: `  rc apps server-notifications app_x
  rc apps server-notifications app_x --environment sandbox
  rc apps server-notifications app_x --environment production --overwrite --yes`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, env := range environments {
				if !api.ConfigureAppStoreServerNotificationsRequestEnvironment(env).Valid() {
					return usageError{fmt.Errorf("--environment must be sandbox or production, got %q", env)}
				}
			}
			slices.Sort(environments)
			environments = slices.Compact(environments)
			if len(environments) == 0 {
				return usageError{fmt.Errorf("--environment must be sandbox or production")}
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
			appID, err := requireID(rt, argAt(args, 0), "app", func() ([]PickerItem, error) {
				return appPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			if overwrite {
				if err := confirmOrAbort(rt, fmt.Sprintf("Replace any other %s notification URL in App Store Connect for app %q? Whatever receives them now stops getting them.", strings.Join(environments, " and "), appID)); err != nil {
					return err
				}
			}
			results := make([]*api.AppStoreServerNotificationsConfiguration, 0, len(environments))
			for _, name := range environments {
				env := api.ConfigureAppStoreServerNotificationsRequestEnvironment(name)
				result, err := client.Apps.ConfigureServerNotifications(cmd.Context(), projectID, appID, api.ConfigureAppStoreServerNotificationsRequest{Environment: &env, Overwrite: &overwrite})
				if err != nil {
					return withOverwriteHint(fmt.Errorf("%s: %w", name, err), overwrite)
				}
				if result.Status == api.AppStoreServerNotificationsConfigurationStatusUnchanged {
					rt.Out.Success(fmt.Sprintf("Apple already sends %s notifications to RevenueCat", name))
				} else {
					rt.Out.Success(fmt.Sprintf("Apple now sends %s notifications to RevenueCat", name))
				}
				results = append(results, result)
			}
			if !rt.Out.IsJSON() {
				return nil
			}
			return rt.Out.Render(map[string]any{"app_id": appID, "environments": results})
		},
	}
	cmd.Flags().StringSliceVar(&environments, "environment", []string{"production", "sandbox"}, "App Store Connect environment to set: sandbox or production (repeatable)")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "replace a notification URL that isn't this app's")
	return cmd
}

func withOverwriteHint(err error, overwrite bool) error {
	var apiErr *api.APIError
	if !overwrite && errors.As(err, &apiErr) && apiErr.Status == 409 {
		return WithHint(err, "To replace that URL, run the command again with --overwrite")
	}
	return err
}

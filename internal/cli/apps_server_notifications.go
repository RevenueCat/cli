package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newAppsServerNotificationsCmd() *cobra.Command {
	var environment string
	var overwrite bool
	cmd := &cobra.Command{
		Annotations: withOperations(requiresConfirmationWhen("Only with --overwrite."), "configure-app-store-server-notifications"),
		Use:         "server-notifications [app-id]",
		Short:       "Send Apple server notifications to RevenueCat",
		Long: `Sets RevenueCat's App Store Server Notifications URL on an App Store app in App
Store Connect, using the App Store Connect API key saved on the app. Sets one
environment at a time, so run it once for production and once for sandbox.

If App Store Connect already sends notifications to another URL, the command
fails and leaves that URL alone. Pass --overwrite to replace it; whatever
receives them today then stops getting them.

Confirmation: only with --overwrite. Prompts under TTY; pass --yes to skip.
Required under --no-input.`,
		Example: `  rc apps server-notifications app_x --environment production
  rc apps server-notifications app_x --environment sandbox
  rc apps server-notifications app_x --environment production --overwrite --yes`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			env := api.ConfigureAppStoreServerNotificationsRequestEnvironment(environment)
			if !env.Valid() {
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
				if err := confirmOrAbort(rt, fmt.Sprintf("Replace any other %s notification URL in App Store Connect for app %q? Whatever receives them now stops getting them.", environment, appID)); err != nil {
					return err
				}
			}
			result, err := client.Apps.ConfigureServerNotifications(cmd.Context(), projectID, appID, api.ConfigureAppStoreServerNotificationsRequest{Environment: &env, Overwrite: &overwrite})
			if err != nil {
				return withOverwriteHint(err, overwrite)
			}
			if rt.Out.IsJSON() {
				return rt.Out.Render(result)
			}
			if result.Status == api.AppStoreServerNotificationsConfigurationStatusUnchanged {
				rt.Out.Success(fmt.Sprintf("Apple already sends %s notifications to RevenueCat", environment))
			} else {
				rt.Out.Success(fmt.Sprintf("Apple now sends %s notifications to RevenueCat", environment))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&environment, "environment", "", "App Store Connect environment to set: sandbox or production (required)")
	_ = cmd.MarkFlagRequired("environment")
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

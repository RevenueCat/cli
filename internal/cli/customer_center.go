package cli

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

const maxCustomerCenterConfigBytes = 5 << 20

func newCustomerCenterCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "customer-center",
		Short: "Configure the Customer Center",
		Long: `The Customer Center is the in-app screen where customers manage their
subscription. Its configuration (screens and actions, appearance, strings,
promotional offers, support settings) is one document per project.

To change it: rc customer-center show --json, edit the sections you need,
then rc customer-center update. Each section you send replaces the stored
one; see update --help for the details.`,
		Example: `  rc customer-center show --locale en
  rc customer-center update --config customer-center.json`,
	}
	preview := bindOperation("preview", api.GetCustomerCenterConfigOperation, operationPolicy{})
	preview.Render = func(rt operationTarget, config *api.CustomerCenterConfig) error {
		return rt.Out.RenderJSON(config)
	}
	cmd.AddCommand(preview.Command, newCustomerCenterShowCmd(), newCustomerCenterUpdateCmd())
	return cmd
}

func customerCenterTarget(cmd *cobra.Command) (*Runtime, *api.Client, string, error) {
	rt := RuntimeFrom(cmd.Context())
	projectID, err := requireProject(rt)
	if err != nil {
		return nil, nil, "", err
	}
	client, err := rt.API()
	if err != nil {
		return nil, nil, "", err
	}
	return rt, client, projectID, nil
}

func newCustomerCenterShowCmd() *cobra.Command {
	var locales []string
	cmd := &cobra.Command{
		Use: "show", Aliases: []string{"get"}, Short: "Show the Customer Center configuration", Args: cobra.NoArgs,
		Long: "Shows the configuration. Strings are in the default locale only; pass --locale to get other locales instead.",
		Example: `  rc customer-center show --locale en
  rc customer-center show --json | jq '.data.support'`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt, client, projectID, err := customerCenterTarget(cmd)
			if err != nil {
				return err
			}
			config, err := client.CustomerCenter.Get(cmd.Context(), projectID, locales)
			if err != nil {
				return err
			}
			return rt.Out.RenderJSON(config)
		},
	}
	cmd.Flags().StringSliceVar(&locales, "locale", nil, "include strings in these locales instead of the default locale; each must be in localization.supported (repeatable)")
	return cmd
}

func newCustomerCenterUpdateCmd() *cobra.Command {
	var config string
	var locales []string
	cmd := &cobra.Command{
		Use: "update", Short: "Save changes to the Customer Center configuration", Args: cobra.NoArgs,
		Annotations: requiresConfirmation(),
		Long: `Sends the sections in the config; sections it leaves out are unchanged. Each
section sent replaces the stored one, except localization.localized_strings,
which is merged by key and locale (null removes a key or a translation).
Fields left out of a section take their default values. The
whole configuration is validated, so a new path, survey option or offer needs
its strings stored already or in the same config. localization takes only
localized_strings; the default and supported locales can't be changed. To
edit a section, start from the current one:
rc customer-center show --json | jq '.data | del(.object, .localization.default, .localization.supported)'.
Saves go live in apps straight away, so it asks first; pass --yes to skip that.

The config is checked against the fields this version of rc knows. A field it
doesn't know is an error, not dropped: check the spelling, or update rc if the
field is new in the API. Screen paths are sent as written. A required field
left out of a section (support.email, say) is an error, and nothing is sent.`,
		Example: `  rc customer-center show --json | jq '.data | del(.object, .localization.default, .localization.supported)' > customer-center.json
  rc customer-center update --config customer-center.json
  rc customer-center show --json | jq '{support: (.data.support | .email = "help@example.com")}' | rc customer-center update --config - --yes`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var body api.UpdateProjectCustomerCenterRequest
			if err := readJSONConfigForRequest(config, &body, maxCustomerCenterConfigBytes); err != nil {
				return err
			}
			rt, client, projectID, err := customerCenterTarget(cmd)
			if err != nil {
				return err
			}
			if err := confirmCustomerCenterUpdate(rt, projectID, body); err != nil {
				return err
			}
			saved, err := client.CustomerCenter.Update(cmd.Context(), projectID, body, locales)
			if err != nil {
				return err
			}
			rt.Out.Success("Saved the Customer Center configuration")
			if rt.Out.IsJSON() {
				return rt.Out.Render(saved)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "JSON config file, or - for stdin (up to 5 MiB)")
	cmd.Flags().StringSliceVar(&locales, "locale", nil, "with --json, show strings in these locales in the saved configuration instead of the default locale (repeatable)")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

// confirmCustomerCenterUpdate names the sections the save replaces, since a
// replaced section resets the fields it leaves out, then asks for consent.
func confirmCustomerCenterUpdate(rt *Runtime, projectID string, body api.UpdateProjectCustomerCenterRequest) error {
	sections := []struct {
		name string
		sent bool
	}{
		{"screens", body.Screens != nil},
		{"appearance", body.Appearance != nil},
		{"localization", body.Localization != nil},
		{"promotional_offers", body.PromotionalOffers != nil},
		{"support", body.Support != nil},
		{"change_plans", body.ChangePlans != nil},
	}
	var replaced, unchanged []string
	for _, section := range sections {
		if section.sent {
			replaced = append(replaced, section.name)
		} else {
			unchanged = append(unchanged, section.name)
		}
	}
	if len(replaced) == 0 {
		return errors.New("the config has no sections to save")
	}

	rt.Out.Title("Customer Center — " + projectID)
	rt.Out.Lead("Save changes to the in-app screen where customers manage their subscription.")
	rt.Out.Field("Replace", strings.Join(replaced, ", "))
	if body.Localization != nil && len(body.Localization.LocalizedStrings) > 0 {
		rt.Out.Field("Merge strings", pluralize(len(body.Localization.LocalizedStrings), "key"), "localized_strings merge by key and locale")
	}
	if len(unchanged) > 0 {
		rt.Out.Field("Unchanged", strings.Join(unchanged, ", "))
	}
	notices := []string{"Fields left out of a replaced section take their default values."}
	if body.Localization != nil {
		notices = append(notices, "Strings you leave out stay as they are.")
	}
	rt.Out.Notice(append(notices, "Saves go live in apps straight away.")...)
	rt.Out.Plan([]string{"Save the Customer Center configuration"})
	return confirmOrAbort(rt, "Save Customer Center now?")
}

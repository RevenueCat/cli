package cli

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

// The API's ui_config also has a colors section: named colors that a paywall
// color can point to with an alias. rc leaves it out of show and update because
// the dashboard has no editor for it. To support it, stop
// clearing it in show and update, and add it to the config schema and prompt.

func newUIConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ui-config",
		Short: "Configure shared fonts, presets and custom variables",
		Long: `The UI configuration holds what a project's paywalls and Flows share: fonts,
saved color and gradient presets, and custom variables. It is one document per
project.

To change it: rc ui-config show --json, edit the sections you need, then
rc ui-config update. Each section you send replaces the stored one; see
update --help for the details.`,
		Example: `  rc ui-config show
  rc ui-config update --config ui-config.json`,
	}
	cmd.AddCommand(newUIConfigShowCmd(), newUIConfigUpdateCmd())
	return cmd
}

func uiConfigTarget(cmd *cobra.Command) (*Runtime, *api.Client, string, error) {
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

func newUIConfigShowCmd() *cobra.Command {
	return &cobra.Command{
		Annotations: withOperations(nil, "get-project-ui-config"),
		Use:         "show", Aliases: []string{"get"}, Short: "Show the UI configuration", Args: cobra.NoArgs,
		Example: `  rc ui-config show
  rc ui-config show --json | jq '.data.custom_variables'`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt, client, projectID, err := uiConfigTarget(cmd)
			if err != nil {
				return err
			}
			config, err := client.UIConfig.Get(cmd.Context(), projectID)
			if err != nil {
				return err
			}
			config.Colors = nil
			return rt.Out.RenderJSON(config)
		},
	}
}

func newUIConfigUpdateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Use: "update", Short: "Save changes to the UI configuration", Args: cobra.NoArgs,
		Annotations: withOperations(requiresConfirmation(), "update-project-ui-config"),
		Long: `Sends the sections in the config: fonts, presets and custom_variables.
Sections it leaves out are unchanged. Each section sent replaces the whole
stored one, so a font, preset or variable you leave out of it is
removed, and {} clears fonts or custom_variables. To add or edit one
entry, start from the current section, as in the examples.

A custom variable's default_value is always a string: "true" or "false" for a
boolean, "9.99" for a number. show can return a font as a plain name; update
takes only the per-platform form ({"ios": {"type": "name", "value": "Inter"}}).

Saves go live in apps straight away, so it asks first; pass --yes to skip
that. An unknown section or a missing required field is an error, and nothing
is sent.`,
		Example: `  # Add a custom variable, keeping the others
  rc ui-config show --json | jq '{custom_variables: (.data.custom_variables + {greeting: {type: "string", default_value: "Hello"}})}' | rc ui-config update --config - --yes

  # Save a brand color, keeping the other presets
  rc ui-config show --json | jq '{presets: (.data.presets | .saved_colors += ["#F2545B"])}' | rc ui-config update --config - --yes

  rc ui-config update --config ui-config.json`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var body api.UpdateProjectUIConfigRequest
			if err := readJSONConfigForRequest(config, &body, maxConfigBytes); err != nil {
				return err
			}
			if body.Colors != nil {
				return errors.New("rc can't update colors; send fonts, presets or custom_variables (brand colors are presets.saved_colors)")
			}
			rt, client, projectID, err := uiConfigTarget(cmd)
			if err != nil {
				return err
			}
			if err := confirmUIConfigUpdate(rt, projectID, body); err != nil {
				return err
			}
			saved, err := client.UIConfig.Update(cmd.Context(), projectID, body)
			if err != nil {
				return err
			}
			rt.Out.Success("Saved the UI configuration")
			if rt.Out.IsJSON() {
				saved.Colors = nil
				return rt.Out.Render(saved)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "JSON config file, or - for stdin (up to 1 MiB)")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

// confirmUIConfigUpdate names the sections the save replaces, since a replaced
// section loses the entries it leaves out, then asks for consent.
func confirmUIConfigUpdate(rt *Runtime, projectID string, body api.UpdateProjectUIConfigRequest) error {
	sections := []struct {
		name string
		sent bool
	}{
		{"fonts", body.Fonts != nil},
		{"presets", body.Presets != nil},
		{"custom_variables", body.CustomVariables != nil},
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

	rt.Out.Title("UI configuration — " + projectID)
	rt.Out.Lead("Save the fonts, presets and custom variables that paywalls and Flows share.")
	rt.Out.Field("Replace", strings.Join(replaced, ", "))
	if len(unchanged) > 0 {
		rt.Out.Field("Unchanged", strings.Join(unchanged, ", "))
	}
	rt.Out.Notice("Entries left out of a replaced section are removed.", "Saves go live in apps straight away.")
	rt.Out.Plan([]string{"Save the UI configuration"})
	return confirmOrAbort(rt, "Save UI configuration now?")
}

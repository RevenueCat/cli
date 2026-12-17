package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newIntegrationWriteCmd(update bool) *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Use: "create", Short: "Create an integration", Args: cobra.NoArgs,
		Annotations: requiresConfirmation(),
		Long: `Send a JSON object with vendor and settings. Per-app vendors also need a
name and accept app_ids ([] selects all apps). Status defaults to active,
which can immediately send events. Use "status":"disabled" to stage setup.
Check rc integrations vendors show <vendor> for the settings schema.
Use --config - to read credentials from stdin.`,
		Example: "  rc integrations create --config integration.json --yes",
	}
	if update {
		cmd.Use = "update [id]"
		cmd.Short = "Change an integration's settings, app scope or status"
		cmd.Args = cobra.MaximumNArgs(1)
		cmd.Long = `Send vendor and only the fields to change. Settings left out are preserved.
A null secret clears it. Use --config - to read credentials from stdin.
Check rc integrations vendors show <vendor> for the settings schema.
Changing settings can redirect events. Disabling stops delivery.`
		cmd.Example = `  echo '{"vendor":"adjust","status":"disabled"}' | rc integrations update intg_x --config - --yes`
	}
	cmd.Flags().StringVar(&config, "config", "", "integration JSON file, or - for stdin")
	_ = cmd.MarkFlagRequired("config")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		data, err := readConfigBytes(config, maxConfigBytes)
		if err != nil {
			return err
		}
		// Generated union marshalers retain the original JSON. Validate the common
		// envelope here and let the API validate project-specific settings.
		var input struct {
			Vendor   api.IntegrationVendorName   `json:"vendor"`
			Name     *string                     `json:"name"`
			AppIDs   []string                    `json:"app_ids"`
			Settings map[string]json.RawMessage  `json:"settings"`
			Status   *api.IntegrationStatusInput `json:"status"`
		}
		if err := decodeConfig(data, &input); err != nil {
			return usageError{fmt.Errorf("invalid integration config, check rc schema integrations %s", cmd.Name())}
		}
		// The generated spec predates the three OAuth vendors.
		if !input.Vendor.Valid() && input.Vendor != "apple_search_ads" && input.Vendor != "admob" && input.Vendor != "intercom" {
			return usageError{fmt.Errorf("provide a vendor from rc integrations vendors list")}
		}
		if input.Status != nil && !input.Status.Valid() {
			return usageError{fmt.Errorf("status must be active or disabled")}
		}
		if !update && input.Settings == nil {
			return usageError{fmt.Errorf("provide settings for the integration")}
		}
		if update && input.Name == nil && input.AppIDs == nil && input.Status == nil && len(input.Settings) == 0 {
			return usageError{fmt.Errorf("provide a change to name, app_ids, status or settings")}
		}
		rt, s, project, err := integrationTarget(cmd)
		if err != nil {
			return err
		}
		prompt := fmt.Sprintf("Create %s integration in project %q? Active integrations send events to this vendor.", input.Vendor, project)
		var id string
		if update {
			id, err = integrationID(cmd, rt, s, project, argAt(args, 0))
			if err != nil {
				return err
			}
			prompt = fmt.Sprintf("Update %s integration %q in project %q? This can change event delivery.", input.Vendor, id, project)
		}
		if err := confirmOrAbort(rt, prompt); err != nil {
			return err
		}
		var result *api.Integration
		if update {
			var body api.UpdateIntegrationRequest
			if err := json.Unmarshal(data, &body); err != nil {
				return err
			}
			result, err = s.Update(cmd.Context(), project, id, body)
		} else {
			var body api.CreateIntegrationRequest
			if err := json.Unmarshal(data, &body); err != nil {
				return err
			}
			result, err = s.Create(cmd.Context(), project, body)
		}
		if err != nil {
			// Keep field-level feedback, but mask any submitted string settings echoed by the API.
			var e *api.APIError
			if errors.As(err, &e) && (e.Status == 400 || e.Status == 422) {
				e.Message = redactIntegrationSettings(e.Message, input.Settings)
			}
			return err
		}
		return renderIntegration(rt, project, result)
	}
	return cmd
}

// Match against the original message so overlapping values cannot expose a
// suffix or match a replacement. Ignore fragments of words and field names.
func redactIntegrationSettings(message string, settings map[string]json.RawMessage) string {
	word := func(i int) bool {
		if i < 0 || i >= len(message) {
			return false
		}
		c := message[i]
		return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	ends := make([]int, len(message))
	for _, raw := range settings {
		var value string
		if json.Unmarshal(raw, &value) != nil || value == "" {
			continue
		}
		for offset := 0; offset < len(message); {
			pos := strings.Index(message[offset:], value)
			if pos < 0 {
				break
			}
			start := offset + pos
			end := start + len(value)
			offset = start + 1
			if (word(start-1) && word(start)) || (word(end-1) && word(end)) {
				continue
			}
			ends[start] = max(ends[start], end)
		}
	}
	var out strings.Builder
	until := 0
	for i, end := range ends {
		if i >= until {
			if end == 0 {
				out.WriteByte(message[i])
			} else {
				out.WriteString("[redacted]")
			}
		}
		until = max(until, end)
	}
	return out.String()
}

func newIntegrationDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use: "delete [id]", Short: "Delete an integration and stop delivery", Args: cobra.MaximumNArgs(1),
		Annotations: withOperations(requiresConfirmation(), "delete-integration"),
		Example:     "  rc integrations delete intg_x --yes",
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, s, project, err := integrationTarget(cmd)
			if err != nil {
				return err
			}
			id, err := integrationID(cmd, rt, s, project, argAt(args, 0))
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Permanently delete integration %q in project %q and stop delivery?", id, project)); err != nil {
				return err
			}
			if err := s.Delete(cmd.Context(), project, id); err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Deleted %s", id))
			return rt.Out.Render(map[string]any{"ok": true, "id": id})
		},
	}
}

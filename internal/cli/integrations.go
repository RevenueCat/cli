package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newIntegrationsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "integrations", Short: "Manage project integrations",
		Annotations: map[string]string{annotationSurface: surfaceExperimental},
		Example:     "  rc integrations vendors list\n  rc integrations list --vendor adjust",
	}
	vendors := &cobra.Command{Use: "vendors", Short: "Discover supported vendors and their settings"}
	vendors.AddCommand(newIntegrationVendorsListCmd(), newIntegrationVendorsShowCmd())
	cmd.AddCommand(newIntegrationsListCmd(), newIntegrationsShowCmd(), vendors, newIntegrationDeliveriesCmd(),
		newIntegrationWriteCmd(false), newIntegrationWriteCmd(true), newIntegrationDeleteCmd())
	return cmd
}

func integrationTarget(cmd *cobra.Command) (*Runtime, *api.IntegrationsService, string, error) {
	rt := RuntimeFrom(cmd.Context())
	project, err := requireProject(rt)
	if err != nil {
		return nil, nil, "", err
	}
	c, err := rt.API()
	if err != nil {
		return nil, nil, "", err
	}
	return rt, c.Integrations, project, nil
}

// The API returns vendor-specific settings with secret fields replaced by presence flags.
type integrationView struct {
	SecretsURL    string         `json:"secrets_url,omitempty"`
	ConnectionURL string         `json:"connection_url,omitempty"`
	ID            string         `json:"id"`
	ProjectID     string         `json:"project_id"`
	Name          string         `json:"name,omitempty"`
	AppIDs        *[]string      `json:"app_ids,omitempty"`
	Vendor        string         `json:"vendor"`
	Status        string         `json:"status"`
	CreatedAt     *int64         `json:"created_at"`
	Settings      map[string]any `json:"settings"`
}

func viewIntegration(i api.Integration) (integrationView, error) {
	var view integrationView
	b, err := i.MarshalJSON()
	if err != nil {
		return view, err
	}
	if err := json.Unmarshal(b, &view); err != nil {
		return view, err
	}
	return view, nil
}

func integrationID(cmd *cobra.Command, rt *Runtime, s *api.IntegrationsService, project, arg string) (string, error) {
	return requireID(rt, arg, "integration", func() ([]PickerItem, error) {
		page, err := pickerPage(s.List(cmd.Context(), project, "", pickerListOptions))
		if err != nil {
			return nil, err
		}
		items := make([]PickerItem, 0, len(page.Items))
		for _, i := range page.Items {
			v, err := viewIntegration(i)
			if err != nil {
				return nil, err
			}
			items = append(items, PickerItem{ID: v.ID, Label: fmt.Sprintf("%s %s (%s)", v.Vendor, v.Name, v.ID)})
		}
		return items, nil
	})
}

func newIntegrationsListCmd() *cobra.Command {
	var opts api.ListOptions
	var vendor string
	cmd := &cobra.Command{
		Use: "list", Short: "List project integrations", Args: cobra.NoArgs,
		Example: "  rc integrations list --vendor adjust --json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt, s, project, err := integrationTarget(cmd)
			if err != nil {
				return err
			}
			page, err := s.List(cmd.Context(), project, vendor, opts)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, item := range page.Items {
				v, err := viewIntegration(item)
				if err != nil {
					return err
				}

				rows = append(rows, []string{v.ID, v.Vendor, v.Name, v.Status})
			}
			return renderList(rt, page, output.Table{Columns: []string{"ID", "VENDOR", "NAME", "STATUS"}, Rows: rows})
		},
	}
	cmd.Flags().StringVar(&vendor, "vendor", "", "filter by vendor ID from rc integrations vendors list")
	addListFlags(cmd, &opts)
	return cmd
}

func newIntegrationsShowCmd() *cobra.Command {
	return &cobra.Command{
		Use: "show [id]", Short: "Show an integration's status, app scope and settings", Args: cobra.MaximumNArgs(1),
		Long:    "Shows vendor settings and events. The API reports whether secrets are set without returning their values.",
		Example: "  rc integrations show intg_x --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, s, project, err := integrationTarget(cmd)
			if err != nil {
				return err
			}
			id, err := integrationID(cmd, rt, s, project, argAt(args, 0))
			if err != nil {
				return err
			}
			i, err := s.Get(cmd.Context(), project, id)
			if err != nil {
				return err
			}
			return renderIntegration(rt, project, i)
		},
	}
}

// Presence flags don't say which credentials are required. Offer initial setup
// only for a disabled integration with no user-supplied credentials yet.
// Webhook authentication is optional and generated secrets aren't entered here.
func (v integrationView) offerSecretSetup() bool {
	if v.Status != "disabled" || v.Vendor == "webhooks" {
		return false
	}
	missing := false
	for key, value := range v.Settings {
		set, ok := value.(bool)
		if !ok || !strings.HasPrefix(key, "has_") || key == "has_signing_secret" || key == "has_extension_function_shared_secret" {
			continue
		}
		if set {
			return false
		}
		missing = true
	}
	return missing
}

func renderIntegration(rt *Runtime, project string, i *api.Integration) error {
	v, err := viewIntegration(*i)
	if err != nil {
		return err
	}
	if v.offerSecretSetup() {
		v.SecretsURL = dashboardURL(project, "secrets", "integrations", v.ID)
	}
	if v.Status == "not_connected" || v.Status == "connection_revoked" {
		v.ConnectionURL = dashboardURL(project, "connections", "integrations", v.ID)
	}
	if rt.Out.IsJSON() {
		return rt.Out.Render(v)
	}
	fields := map[string]any{"id": v.ID, "project_id": v.ProjectID, "vendor": v.Vendor, "status": v.Status, "created_at": v.CreatedAt}
	if v.SecretsURL != "" {
		fields["secrets_url"] = v.SecretsURL
	}
	if v.ConnectionURL != "" {
		fields["connection_url"] = v.ConnectionURL
	}
	if v.Name != "" {
		fields["name"] = v.Name
	}
	if v.AppIDs != nil {
		fields["app_ids"] = strings.Join(*v.AppIDs, ", ")
	}
	for key, value := range v.Settings {
		if events, ok := value.(map[string]any); key == "events" && ok {
			for name, event := range events {
				if attrs, ok := event.(map[string]any); ok && len(attrs) > 0 {
					for attr, v := range attrs {
						fields["events."+name+"."+attr] = v
					}
				} else {
					fields["events."+name] = event
				}
			}
		} else {
			fields["settings."+key] = value
		}
	}
	return rt.Out.Render(fields)
}

func newIntegrationVendorsListCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use: "list", Short: "List available integration vendors", Args: cobra.NoArgs,
		Example: "  rc integrations vendors list",
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt, s, project, err := integrationTarget(cmd)
			if err != nil {
				return err
			}
			page, err := s.ListVendors(cmd.Context(), project, opts)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, v := range page.Items {
				rows = append(rows, []string{string(v.Vendor), v.DisplayName})
			}
			return renderList(rt, page, output.Table{Columns: []string{"VENDOR", "NAME"}, Rows: rows})
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

func newIntegrationVendorsShowCmd() *cobra.Command {
	return &cobra.Command{
		Use: "show <vendor>", Short: "Show a vendor's settings schema for this project", Args: cobra.ExactArgs(1),
		Example: "  rc integrations vendors show adjust --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, s, project, err := integrationTarget(cmd)
			if err != nil {
				return err
			}
			v, err := s.Vendor(cmd.Context(), project, args[0])
			if err != nil {
				return err
			}
			return rt.Out.RenderJSON(v)
		},
	}
}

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
	cmd.AddCommand(newIntegrationsListCmd(), newIntegrationsShowCmd(), vendors)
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

// Integration is an open union. Settings can include private URLs and vendor
// tokens even outside secret fields, so only expose switches and event toggles.
type integrationView struct {
	ID        string         `json:"id"`
	ProjectID string         `json:"project_id"`
	Name      string         `json:"name,omitempty"`
	AppIDs    *[]string      `json:"app_ids,omitempty"`
	Vendor    string         `json:"vendor"`
	Status    string         `json:"status"`
	CreatedAt *int64         `json:"created_at"`
	Settings  map[string]any `json:"settings"`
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
	for key, value := range view.Settings {
		if _, ok := value.(bool); ok {
			continue
		}
		if events, ok := value.(map[string]any); key == "events" && ok {
			for name, event := range events {
				fields, _ := event.(map[string]any)
				if enabled, ok := fields["enabled"].(bool); ok {
					events[name] = map[string]bool{"enabled": enabled}
				} else {
					delete(events, name)
				}
			}
			continue
		}
		delete(view.Settings, key)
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
			safe := api.Page[integrationView]{Items: make([]integrationView, len(page.Items)), Object: page.Object, URL: page.URL, NextPage: page.NextPage}
			rows := make([][]string, 0, len(page.Items))
			for index, item := range page.Items {
				v, err := viewIntegration(item)
				if err != nil {
					return err
				}
				safe.Items[index] = v
				rows = append(rows, []string{v.ID, v.Vendor, v.Name, v.Status})
			}
			return renderList(rt, &safe, output.Table{Columns: []string{"ID", "VENDOR", "NAME", "STATUS"}, Rows: rows})
		},
	}
	cmd.Flags().StringVar(&vendor, "vendor", "", "filter by vendor ID from rc integrations vendors list")
	addListFlags(cmd, &opts)
	return cmd
}

func newIntegrationsShowCmd() *cobra.Command {
	return &cobra.Command{
		Use: "show [id]", Short: "Show an integration's status, app scope and settings flags", Args: cobra.MaximumNArgs(1),
		Long:    "Shows settings switches and event toggles only. URLs, tokens and other setting values are omitted.",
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
			return renderIntegration(rt, i)
		},
	}
}

func renderIntegration(rt *Runtime, i *api.Integration) error {
	v, err := viewIntegration(*i)
	if err != nil {
		return err
	}
	if rt.Out.IsJSON() {
		return rt.Out.Render(v)
	}
	fields := map[string]any{"id": v.ID, "project_id": v.ProjectID, "vendor": v.Vendor, "status": v.Status, "created_at": v.CreatedAt}
	if v.Name != "" {
		fields["name"] = v.Name
	}
	if v.AppIDs != nil {
		fields["app_ids"] = strings.Join(*v.AppIDs, ", ")
	}
	for key, value := range v.Settings {
		if events, ok := value.(map[string]any); ok {
			for name, event := range events {
				if flags, ok := event.(map[string]bool); ok {
					fields["events."+name+".enabled"] = flags["enabled"]
				}
			}
		} else if enabled, ok := value.(bool); ok {
			fields["settings."+key] = enabled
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

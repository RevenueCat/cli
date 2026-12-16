package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newVirtualCurrenciesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "virtual-currencies",
		Short: "Manage In-App Currencies and their product grants",
		Long:  "Manage In-App Currencies by code. For a customer's balances, use rc customers balances.",
	}
	cmd.AddCommand(
		newCurrenciesListCmd(), newCurrencyShowCmd(), newCurrencyCreateCmd(), newCurrencyUpdateCmd(),
		newCurrencyActionCmd("archive", "Archive an In-App Currency"),
		newCurrencyActionCmd("restore", "Restore an archived In-App Currency"),
		newCurrencyActionCmd("delete", "Permanently delete an unused In-App Currency"),
	)
	return cmd
}

func currencyTarget(cmd *cobra.Command) (*Runtime, *api.CurrenciesService, string, error) {
	rt := RuntimeFrom(cmd.Context())
	project, err := requireProject(rt)
	if err != nil {
		return nil, nil, "", err
	}
	c, err := rt.API()
	if err != nil {
		return nil, nil, "", err
	}
	return rt, c.Currencies, project, nil
}

func currencyCode(cmd *cobra.Command, rt *Runtime, svc *api.CurrenciesService, project string, args []string) (string, error) {
	return requireID(rt, argAt(args, 0), "currency", func() ([]PickerItem, error) {
		page, err := pickerPage(svc.List(cmd.Context(), project, pickerListOptions))
		if err != nil {
			return nil, err
		}
		items := make([]PickerItem, 0, len(page.Items))
		for _, v := range page.Items {
			items = append(items, PickerItem{ID: v.Code, Label: fmt.Sprintf("%s (%s, %s)", v.Name, v.Code, v.State)})
		}
		return items, nil
	})
}

func newCurrenciesListCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use: "list", Short: "List active and archived In-App Currencies", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, svc, project, err := currencyTarget(cmd)
			if err != nil {
				return err
			}
			page, err := svc.List(cmd.Context(), project, opts)
			if err != nil {
				return err
			}
			table := output.Table{Columns: []string{"CODE", "NAME", "STATE"}}
			for _, v := range page.Items {
				table.Rows = append(table.Rows, []string{v.Code, v.Name, string(v.State)})
			}
			return renderList(rt, page, table)
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

func newCurrencyShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "show [code]",
		Aliases: []string{"get"},
		Short:   "Show an In-App Currency and its product grants",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, svc, project, err := currencyTarget(cmd)
			if err != nil {
				return err
			}
			code, err := currencyCode(cmd, rt, svc, project, args)
			if err != nil {
				return err
			}
			v, err := svc.Get(cmd.Context(), project, code)
			if err != nil {
				return err
			}
			return renderCurrency(rt, v)
		},
	}
}

func newCurrencyCreateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Use: "create", Short: "Create an In-App Currency", Args: cobra.NoArgs,
		Long: `Provide a unique code (1-10 letters, digits or underscores) and a display name. Optionally include a description and
product_grants. Each grant requires product_ids and amount and can include
trial_amount and expire_at_cycle_end.`,
		Example: `  echo '{"code":"GLD","name":"Gold","product_grants":[{"product_ids":["prod_abc"],"amount":100}]}' | rc virtual-currencies create --config -`,
		RunE: func(cmd *cobra.Command, args []string) error {
			var body api.CreateVirtualCurrencyRequest
			if err := readJSONConfigForRequest(config, &body, maxConfigBytes); err != nil {
				return usageError{err}
			}
			if strings.TrimSpace(body.Code) == "" || strings.TrimSpace(body.Name) == "" {
				return usageError{fmt.Errorf("code and name are required")}
			}
			rt, svc, project, err := currencyTarget(cmd)
			if err != nil {
				return err
			}
			v, err := svc.Create(cmd.Context(), project, body)
			if err != nil {
				return err
			}
			rt.Out.Success("Created In-App Currency")
			return renderCurrency(rt, v)
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "currency JSON file, or - for stdin")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

func newCurrencyUpdateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Use: "update [code]", Short: "Edit an In-App Currency", Args: cobra.MaximumNArgs(1),
		Annotations: requiresConfirmation(),
		Long: `Send only the name, description or product_grants to change. The code is fixed.
Omit name or description to keep it. A description cannot be cleared.
Omit product_grants for a metadata-only edit. Sending an array replaces all
product grants and resets custom schedules. Use [] or null to remove all grants.`,
		Example: `  echo '{"name":"Gold coins"}' | rc virtual-currencies update GLD --config - --yes`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// An omitted field keeps its initial pointer. JSON null sets it to nil.
			input := struct {
				Name          **string                                `json:"name,omitempty"`
				Description   **string                                `json:"description,omitempty"`
				ProductGrants *[]api.VirtualCurrencyProductGrantInput `json:"product_grants,omitempty"`
			}{new(*string), new(*string), new([]api.VirtualCurrencyProductGrantInput)}
			if err := readJSONConfigForRequest(config, &input, maxConfigBytes); err != nil {
				return usageError{err}
			}
			if input.Name == nil {
				return usageError{fmt.Errorf("name cannot be null")}
			}
			if input.Description == nil {
				return usageError{fmt.Errorf("the API cannot clear a description with null, omit description to keep it")}
			}
			body := api.UpdateVirtualCurrencyRequest{
				Name: *input.Name, Description: *input.Description, ProductGrants: input.ProductGrants,
			}
			if body.Name != nil && strings.TrimSpace(*body.Name) == "" {
				return usageError{fmt.Errorf("name cannot be blank")}
			}
			if body.Description != nil && strings.TrimSpace(*body.Description) == "" {
				return usageError{fmt.Errorf("description cannot be blank")}
			}
			if body.ProductGrants == nil {
				body.ProductGrants = new([]api.VirtualCurrencyProductGrantInput)
			} else if *body.ProductGrants == nil {
				body.ProductGrants = nil
			}
			if body == (api.UpdateVirtualCurrencyRequest{}) {
				return usageError{fmt.Errorf("provide name, description or product_grants")}
			}
			rt, svc, project, err := currencyTarget(cmd)
			if err != nil {
				return err
			}
			code, err := currencyCode(cmd, rt, svc, project, args)
			if err != nil {
				return err
			}
			prompt := fmt.Sprintf("Update currency %q in project %q?", code, project)
			if body.ProductGrants != nil {
				prompt = fmt.Sprintf("Update currency %q in project %q, replace all product grants (new count: %d) and reset custom schedules?", code, project, len(*body.ProductGrants))
			}
			if err := confirmOrAbort(rt, prompt); err != nil {
				return err
			}
			v, err := svc.Update(cmd.Context(), project, code, body)
			if err != nil {
				return err
			}
			rt.Out.Success("Updated In-App Currency")
			return renderCurrency(rt, v)
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "currency changes as a JSON file, or - for stdin")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

func newCurrencyActionCmd(verb, short string) *cobra.Command {
	return &cobra.Command{
		Use: verb + " [code]", Short: short, Args: cobra.MaximumNArgs(1),
		Annotations: requiresConfirmation(),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, svc, project, err := currencyTarget(cmd)
			if err != nil {
				return err
			}
			code, err := currencyCode(cmd, rt, svc, project, args)
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("%s %q in project %q?", short, code, project)); err != nil {
				return err
			}
			var result any
			switch verb {
			case "archive":
				result, err = svc.Archive(cmd.Context(), project, code)
			case "restore":
				result, err = svc.Restore(cmd.Context(), project, code)
			case "delete":
				result, err = svc.Delete(cmd.Context(), project, code)
			}
			if err != nil {
				return err
			}
			if v, ok := result.(*api.VirtualCurrency); ok {
				return renderCurrency(rt, v)
			}
			return rt.Out.Render(result)
		},
	}
}

func renderCurrency(rt *Runtime, v *api.VirtualCurrency) error {
	if rt.Out.IsJSON() || v.ProductGrants == nil || len(*v.ProductGrants) == 0 {
		return rt.Out.Render(v)
	}
	summary := *v
	summary.ProductGrants = nil
	if err := rt.Out.Render(summary); err != nil {
		return err
	}
	table := output.CardTable{Columns: []string{"PRODUCTS", "AMOUNT", "TRIAL AMOUNT", "EXPIRE AT CYCLE END"}}
	for _, grant := range *v.ProductGrants {
		table.Rows = append(table.Rows, []string{strings.Join(grant.ProductIds, ", "), fmt.Sprint(grant.Amount), fmt.Sprint(grant.TrialAmount), fmt.Sprint(grant.ExpireAtCycleEnd)})
	}
	return rt.Out.RenderCard(output.Card{Sections: []output.CardSection{{Heading: "Product grants", Table: &table}}})
}

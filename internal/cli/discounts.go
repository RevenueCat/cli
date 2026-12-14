package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newDiscountsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "discounts",
		Short:   "Manage Web Billing discounts and redemption codes",
		Example: "  rc discounts list\n  rc discounts show discnt123 --json",
	}
	codes := &cobra.Command{
		Use:   "codes",
		Short: "Manage codes for a Web Billing discount",
	}
	codes.AddCommand(newDiscountCodesListCmd(), newDiscountCodesCreateCmd(), newDiscountCodesDeleteCmd())
	cmd.AddCommand(newDiscountsListCmd(), newDiscountsShowCmd(),
		newDiscountsCreateCmd(), newDiscountsUpdateCmd(),
		newDiscountStatusCmd(true), newDiscountStatusCmd(false), codes)
	return cmd
}

func discountTarget(cmd *cobra.Command) (*Runtime, *api.DiscountsService, string, error) {
	rt := RuntimeFrom(cmd.Context())
	project, err := requireProject(rt)
	if err != nil {
		return nil, nil, "", err
	}
	client, err := rt.API()
	if err != nil {
		return nil, nil, "", err
	}
	return rt, client.Discounts, project, nil
}

func discountID(cmd *cobra.Command, rt *Runtime, s *api.DiscountsService, project, arg string) (string, error) {
	return requireID(rt, arg, "discount", func() ([]PickerItem, error) {
		page, err := pickerPage(s.List(cmd.Context(), project, pickerListOptions))
		if err != nil {
			return nil, err
		}
		items := make([]PickerItem, 0, len(page.Items))
		for _, d := range page.Items {
			summary, err := summarizeDiscount(d)
			if err != nil {
				return nil, err
			}
			items = append(items, PickerItem{ID: summary.id, Label: fmt.Sprintf("%s (%s)", summary.identifier, summary.name)})
		}
		return items, nil
	})
}

type discountSummary struct {
	id, identifier, name, discount, status string
}

func summarizeDiscount(d api.Discount) (discountSummary, error) {
	value, err := d.ValueByDiscriminator()
	if err != nil {
		return discountSummary{}, err
	}
	status := "enabled"
	switch v := value.(type) {
	case api.DiscountFixedAmountVariant:
		if v.DisabledAt != nil {
			status = "disabled"
		}
		return discountSummary{id: v.ID, identifier: v.Identifier, name: v.CustomerFacingName, discount: string(v.Type), status: status}, nil
	case api.DiscountPercentageVariant:
		if v.DisabledAt != nil {
			status = "disabled"
		}
		return discountSummary{id: v.ID, identifier: v.Identifier, name: v.CustomerFacingName, discount: fmt.Sprintf("%d%%", v.Percentage), status: status}, nil
	}
	return discountSummary{}, fmt.Errorf("unexpected discount type %T", value)
}

func newDiscountsListCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List Web Billing discounts",
		Args:    cobra.NoArgs,
		Example: "  rc discounts list --json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt, s, project, err := discountTarget(cmd)
			if err != nil {
				return err
			}
			page, err := s.List(cmd.Context(), project, opts)
			if err != nil {
				return err
			}
			table := output.Table{Columns: []string{"ID", "IDENTIFIER", "NAME", "DISCOUNT", "STATUS"}}
			if !rt.Out.IsJSON() {
				for _, d := range page.Items {
					summary, err := summarizeDiscount(d)
					if err != nil {
						return err
					}
					table.Rows = append(table.Rows, []string{summary.id, summary.identifier, summary.name, summary.discount, summary.status})
				}
			}
			return renderList(rt, page, table)
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

func newDiscountsShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "show [discount-id]",
		Short:   "Show a Web Billing discount",
		Args:    cobra.MaximumNArgs(1),
		Example: "  rc discounts show discnt123",
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, s, project, err := discountTarget(cmd)
			if err != nil {
				return err
			}
			id, err := discountID(cmd, rt, s, project, argAt(args, 0))
			if err != nil {
				return err
			}
			d, err := s.Get(cmd.Context(), project, id)
			if err != nil {
				return err
			}
			return rt.Out.Render(d)
		},
	}
}

func newDiscountCodesListCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use:     "list [discount-id]",
		Short:   "List redemption codes for a discount",
		Args:    cobra.MaximumNArgs(1),
		Example: "  rc discounts codes list discnt123 --limit 10",
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, s, project, err := discountTarget(cmd)
			if err != nil {
				return err
			}
			id, err := discountID(cmd, rt, s, project, argAt(args, 0))
			if err != nil {
				return err
			}
			page, err := s.ListCodes(cmd.Context(), project, id, opts)
			if err != nil {
				return err
			}
			table := output.Table{Columns: []string{"CODE", "CREATED"}}
			for _, c := range page.Items {
				table.Rows = append(table.Rows, []string{c.Code, formatMillis(c.CreatedAt)})
			}
			return renderList(rt, page, table)
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

func newDiscountsCreateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a Web Billing discount",
		Args:  cobra.NoArgs,
		Long: `Read a JSON object with identifier, customer_facing_name, type, duration_mode
and eligibility. Use type "percentage" with percentage (1 to 100) or
"fixed_amount" with fixed_amounts such as {"USD":{"currency":"USD","amount":5}}.
Duration is one_time, forever, or time_window with a time_window like "P1M".
Eligibility is everyone, never_purchased, never_subscribed or
never_subscribed_to_the_same_product. Set product_identifiers to limit products.
Add redemption codes separately with rc discounts codes.`,
		Example: `  echo '{"identifier":"spring","customer_facing_name":"Spring sale","type":"percentage","percentage":20,"duration_mode":"one_time","eligibility":"everyone"}' | rc discounts create --config - --json`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var body api.CreateDiscountRequest
			if err := readJSONConfigForRequest(config, &body, maxConfigBytes); err != nil {
				return err
			}
			if body.Identifier == "" || body.CustomerFacingName == "" || !body.Type.Valid() || !body.DurationMode.Valid() || !body.Eligibility.Valid() {
				return fmt.Errorf("check identifier, customer_facing_name, type, duration_mode and eligibility in --config")
			}
			if body.Type == "percentage" && (body.Percentage == nil || *body.Percentage < 1 || *body.Percentage > 100 || body.FixedAmounts != nil) {
				return fmt.Errorf("percentage discounts require percentage from 1 to 100 and no fixed_amounts")
			}
			if body.Type == "fixed_amount" && (body.FixedAmounts == nil || len(*body.FixedAmounts) == 0 || body.Percentage != nil) {
				return fmt.Errorf("fixed discounts require fixed_amounts and no percentage")
			}
			if body.TimeWindow != nil && body.DurationMode != "time_window" {
				return fmt.Errorf("time_window requires duration_mode time_window")
			}
			if body.DurationMode == "time_window" && (body.TimeWindow == nil || *body.TimeWindow == "") {
				return fmt.Errorf("time_window duration requires a time_window such as P1M")
			}
			rt, s, project, err := discountTarget(cmd)
			if err != nil {
				return err
			}
			d, err := s.Create(cmd.Context(), project, body)
			if err != nil {
				return err
			}
			rt.Out.Success("Created discount")
			return rt.Out.Render(d)
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "discount JSON file, or - for stdin")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

func newDiscountsUpdateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Use:         "update [discount-id]",
		Short:       "Edit a Web Billing discount",
		Args:        cobra.MaximumNArgs(1),
		Annotations: requiresConfirmation(),
		Long: `Send only the fields to change. Use the same JSON fields as create except
identifier. Include type when updating percentage or fixed_amounts and
duration_mode when updating time_window. Omit product_identifiers to keep
the current products, pass [] to remove restrictions, or send a replacement list.
Confirm the change or pass --yes.`,
		Example: `  echo '{"customer_facing_name":"Summer sale"}' | rc discounts update discnt123 --config - --yes`,
		RunE: func(cmd *cobra.Command, args []string) error {
			var body api.UpdateDiscountOfferRequest
			if err := readJSONConfigForRequest(config, &body, maxConfigBytes); err != nil {
				return err
			}
			if body == (api.UpdateDiscountOfferRequest{}) {
				return fmt.Errorf("provide at least one discount field in --config")
			}
			if body.Percentage != nil && (body.Type == nil || *body.Type != "percentage" || *body.Percentage < 1 || *body.Percentage > 100) {
				return fmt.Errorf("percentage requires type percentage and a value from 1 to 100")
			}
			if body.FixedAmounts != nil && (body.Type == nil || *body.Type != "fixed_amount") {
				return fmt.Errorf("fixed_amounts requires type fixed_amount")
			}
			if body.TimeWindow != nil && (body.DurationMode == nil || *body.DurationMode != "time_window") {
				return fmt.Errorf("time_window requires duration_mode time_window")
			}
			rt, s, project, err := discountTarget(cmd)
			if err != nil {
				return err
			}
			id, err := discountID(cmd, rt, s, project, argAt(args, 0))
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Update discount %q in project %q?", id, project)); err != nil {
				return err
			}
			d, err := s.Update(cmd.Context(), project, id, body)
			if err != nil {
				return err
			}
			rt.Out.Success("Updated discount")
			return rt.Out.Render(d)
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "discount changes as a JSON file, or - for stdin")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

func newDiscountStatusCmd(enable bool) *cobra.Command {
	verb, action := "disable", "Disable"
	if enable {
		verb, action = "enable", "Enable"
	}
	return &cobra.Command{
		Use:         verb + " [discount-id]",
		Short:       action + " a Web Billing discount",
		Args:        cobra.MaximumNArgs(1),
		Annotations: requiresConfirmation(),
		Example:     "  rc discounts " + verb + " discnt123 --yes",
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, s, project, err := discountTarget(cmd)
			if err != nil {
				return err
			}
			id, err := discountID(cmd, rt, s, project, argAt(args, 0))
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("%s discount %q in project %q?", action, id, project)); err != nil {
				return err
			}
			setStatus := s.Disable
			if enable {
				setStatus = s.Enable
			}
			d, err := setStatus(cmd.Context(), project, id)
			if err != nil {
				return err
			}
			return rt.Out.Render(d)
		},
	}
}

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
	codes.AddCommand(newDiscountCodesListCmd())
	cmd.AddCommand(newDiscountsListCmd(), newDiscountsShowCmd(), codes)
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

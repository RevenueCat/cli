package cli

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func validateDiscountCodes(codes []string) error {
	if len(codes) == 0 || len(codes) > 10000 {
		return fmt.Errorf("provide 1 to 10,000 discount codes")
	}
	pattern := regexp.MustCompile(`^[A-Za-z0-9_]{1,255}$`)
	seen := make(map[string]bool, len(codes))
	for i, c := range codes {
		if !pattern.MatchString(c) {
			return fmt.Errorf("code %d must contain 1 to 255 letters, digits or underscores (ASCII)", i+1)
		}
		key := strings.ToUpper(c)
		if seen[key] {
			return fmt.Errorf("code %d duplicates an earlier code", i+1)
		}
		seen[key] = true
	}
	return nil
}

func newDiscountCodesCreateCmd() *cobra.Command {
	var config string
	var codes []string
	cmd := &cobra.Command{
		Use:   "create [discount-id]",
		Short: "Attach redemption codes to a Web Billing discount",
		Long: `Pass --code multiple times or supply a JSON object with a codes array.
Send up to 10,000 distinct codes in one request. Each code must contain
1 to 255 ASCII letters, digits or underscores. Confirm or pass --yes.`,
		Args:        cobra.MaximumNArgs(1),
		Annotations: requiresConfirmation(),
		Example: `  rc discounts codes create discnt123 --code SPRING_1 --code SPRING_2 --yes
  echo '{"codes":["SPRING_3","SPRING_4"]}' | rc discounts codes create discnt123 --config - --yes --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			body := api.CreateDiscountCodesRequest{Codes: codes}
			if cmd.Flags().Changed("config") {
				if err := readJSONConfigForRequest(config, &body, 4<<20); err != nil {
					return err
				}
			}
			if err := validateDiscountCodes(body.Codes); err != nil {
				return err
			}
			rt, s, project, err := discountTarget(cmd)
			if err != nil {
				return err
			}
			id, err := discountID(cmd, rt, s, project, argAt(args, 0))
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Add %d redemption code(s) to discount %q in project %q?", len(body.Codes), id, project)); err != nil {
				return err
			}
			saved, err := s.CreateCodes(cmd.Context(), project, id, body)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Added %d redemption code(s)", len(*saved)))
			if rt.Out.IsJSON() {
				return rt.Out.Render(saved)
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&codes, "code", nil, "redemption code (repeatable)")
	cmd.Flags().StringVar(&config, "config", "", "JSON file containing a codes array, or - for stdin (up to 4 MiB)")
	cmd.MarkFlagsMutuallyExclusive("config", "code")
	cmd.MarkFlagsOneRequired("config", "code")
	CreateDiscountCodesFlags{Codes: Handwritten("code", "config")}.Register(cmd)
	return cmd
}

func newDiscountCodesDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "delete <discount-id> <code>",
		Short:       "Remove one code without deleting its discount",
		Example:     "  rc discounts codes delete discnt123 SPRING_1 --yes",
		Args:        cobra.ExactArgs(2),
		Annotations: withOperations(requiresConfirmation(), "delete-discount-code"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateDiscountCodes(args[1:]); err != nil {
				return err
			}
			rt, s, project, err := discountTarget(cmd)
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Delete code %q from discount %q in project %q?", args[1], args[0], project)); err != nil {
				return err
			}
			deleted, err := s.DeleteCode(cmd.Context(), project, args[0], args[1])
			if err != nil {
				return err
			}
			rt.Out.Success("Removed discount code")
			return rt.Out.Render(deleted)
		},
	}
}

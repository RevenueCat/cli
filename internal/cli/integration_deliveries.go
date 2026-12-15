package cli

import (
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/oapi-codegen/runtime/types"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newIntegrationDeliveriesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "deliveries", Short: "Inspect integration delivery history"}
	cmd.AddCommand(newIntegrationDeliveriesListCmd(), newIntegrationDeliveriesShowCmd())
	return cmd
}

func newIntegrationDeliveriesListCmd() *cobra.Command {
	var opts api.ListOptions
	var status, template, eventID, start, end string
	cmd := &cobra.Command{
		Use: "list [id]", Short: "List recent deliveries for an integration", Args: cobra.MaximumNArgs(1),
		Long:    "Lists newest activity first. Defaults to the last seven days. Choose up to 31 days in the last 18 months, in UTC.",
		Example: "  rc integrations deliveries list intg_x --status failed --limit 10",
		RunE: func(cmd *cobra.Command, args []string) error {
			var filters api.ListIntegrationEventDeliveriesParams
			if status != "" {
				v := api.ListIntegrationEventDeliveriesParamsStatus(status)
				if !v.Valid() {
					return usageError{fmt.Errorf("--status must be succeeded, failed, retrying or skipped")}
				}
				filters.Status = &v
			}
			if template != "" {
				filters.Template = &template
			}
			if eventID != "" {
				v, err := uuid.Parse(eventID)
				if err != nil {
					return usageError{fmt.Errorf("--event-id must be a UUID")}
				}
				filters.EventID = &v
			}
			var err error
			filters.StartDate, err = deliveryDate("--start-date", start)
			if err != nil {
				return err
			}
			filters.EndDate, err = deliveryDate("--end-date", end)
			if err != nil {
				return err
			}
			rt, s, project, err := integrationTarget(cmd)
			if err != nil {
				return err
			}
			id, err := integrationID(cmd, rt, s, project, argAt(args, 0))
			if err != nil {
				return err
			}
			page, err := s.ListDeliveries(cmd.Context(), project, id, opts, filters)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, d := range page.Items {
				rows = append(rows, []string{d.EventID.String(), d.Template, string(d.Status), strconv.Itoa(d.AttemptCount), formatMillis(d.LastAttemptAt)})
			}
			return renderList(rt, page, output.Table{Columns: []string{"EVENT", "TEMPLATE", "STATUS", "ATTEMPTS", "LAST ATTEMPT"}, Rows: rows})
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "succeeded, failed, retrying or skipped")
	cmd.Flags().StringVar(&template, "template", "", "vendor template")
	cmd.Flags().StringVar(&eventID, "event-id", "", "event UUID (cannot be combined with dates or a cursor)")
	cmd.Flags().StringVar(&start, "start-date", "", "first day in UTC (YYYY-MM-DD)")
	cmd.Flags().StringVar(&end, "end-date", "", "last day in UTC (YYYY-MM-DD)")
	addListFlags(cmd, &opts)
	return cmd
}

func newIntegrationDeliveriesShowCmd() *cobra.Command {
	var includeResponseBody bool
	cmd := &cobra.Command{
		Use: "show <integration-id> <event-id>", Short: "Inspect delivery attempts for one event", Args: cobra.ExactArgs(2),
		Long:    "Shows each delivery attempt across templates. Requires customer read permission. Request bodies and headers are omitted. Use --include-response-body to inspect vendor replies, which may contain sensitive data.",
		Example: "  rc integrations deliveries show intg_x 3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01",
		RunE: func(cmd *cobra.Command, args []string) error {
			event, err := uuid.Parse(args[1])
			if err != nil {
				return usageError{fmt.Errorf("event ID must be a UUID")}
			}
			rt, s, project, err := integrationTarget(cmd)
			if err != nil {
				return err
			}
			page, err := s.EventDeliveries(cmd.Context(), project, args[0], event)
			if err != nil {
				return err
			}
			if !includeResponseBody {
				for _, delivery := range page.Items {
					for i := range delivery.Attempts {
						delivery.Attempts[i].ResponseBody = nil
					}
				}
			}
			return rt.Out.RenderJSON(page)
		},
	}
	cmd.Flags().BoolVar(&includeResponseBody, "include-response-body", false, "include potentially sensitive vendor response text")
	return cmd
}

func deliveryDate(flag, value string) (*types.Date, error) {
	if value == "" {
		return nil, nil
	}
	date, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return nil, usageError{fmt.Errorf("%s must be YYYY-MM-DD", flag)}
	}
	return &types.Date{Time: date}, nil
}

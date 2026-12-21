package cli

import (
	"fmt"
	"strconv"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newIntegrationDeliveriesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "deliveries", Short: "Inspect integration delivery history"}
	cmd.AddCommand(newIntegrationDeliveriesListCmd(), newIntegrationDeliveriesShowCmd())
	return cmd
}

func newIntegrationDeliveriesListCmd() *cobra.Command {
	var status, template, eventID string
	var filters api.ListIntegrationEventDeliveriesParams
	list := filteredList(ListIntegrationEventDeliveriesBinding, func(t operationTarget, opts api.ListOptions) (*api.Page[api.IntegrationEventDelivery], error) {
		return t.client.Integrations.ListDeliveries(t.Ctx, t.project, t.id, opts, filters)
	}).WithPicker("list [id]", resourcePicker("integration", integrationPickerItems))
	cmd := list.Command
	cmd.Short = "List recent deliveries for an integration"
	cmd.Long = "Lists newest activity first. Defaults to the last seven days. Choose up to 31 days in the last 18 months, in UTC."
	cmd.Example = "  rc integrations deliveries list intg_x --status failed --limit 10"
	cmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		filters = api.ListIntegrationEventDeliveriesParams{}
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
		filters.StartDate, err = parseDateFlag(cmd, "start-date")
		if err != nil {
			return err
		}
		filters.EndDate, err = parseDateFlag(cmd, "end-date")
		return err
	}
	list.SetRows([]string{"EVENT", "TEMPLATE", "STATUS", "ATTEMPTS", "LAST ATTEMPT"}, func(d api.IntegrationEventDelivery) []string {
		return []string{d.EventID.String(), d.Template, string(d.Status), strconv.Itoa(d.AttemptCount), formatMillis(d.LastAttemptAt)}
	})
	cmd.Flags().StringVar(&status, "status", "", "succeeded, failed, retrying or skipped")
	cmd.Flags().StringVar(&template, "template", "", "vendor template")
	cmd.Flags().StringVar(&eventID, "event-id", "", "event UUID (cannot be combined with dates or a cursor)")
	cmd.Flags().String("start-date", "", "first day in UTC (YYYY-MM-DD)")
	cmd.Flags().String("end-date", "", "last day in UTC (YYYY-MM-DD)")
	return cmd
}

func newIntegrationDeliveriesShowCmd() *cobra.Command {
	var includeResponseBody bool
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "get-integration-event-deliveries"),
		Use:         "show <integration-id> <event-id>", Short: "Inspect delivery attempts for one event", Args: cobra.ExactArgs(2),
		Long:    "Shows each delivery attempt across templates. Requires customer read permission. Request bodies and headers are omitted. Use --include-response-body to inspect vendor replies, which may contain sensitive data.",
		Example: "  rc integrations deliveries show intg_x 3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01",
		RunE: func(cmd *cobra.Command, args []string) error {
			event, err := uuid.Parse(args[1])
			if err != nil {
				return usageError{fmt.Errorf("event ID must be a UUID")}
			}
			rt, client, project, err := integrationTarget(cmd)
			if err != nil {
				return err
			}
			page, err := client.Integrations.EventDeliveries(cmd.Context(), project, args[0], event)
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

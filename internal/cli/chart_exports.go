package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/config"
)

func chartExportTarget(cmd *cobra.Command, name string) (*Runtime, *api.ChartsService, string, error) {
	// The export API also accepts names absent from the static chart browser.
	if !api.CreateChartSubscriberListExportParamsChartName(name).Valid() {
		return nil, nil, "", usageError{fmt.Errorf("invalid chart name %q", name)}
	}
	rt := RuntimeFrom(cmd.Context())
	project, err := requireProject(rt)
	if err != nil {
		return nil, nil, "", err
	}
	client, err := rt.API()
	if err != nil {
		return nil, nil, "", err
	}
	return rt, client.Charts, project, nil
}

func newChartsExportCmd() *cobra.Command {
	var configPath string
	annotations := requiresConfirmation()
	annotations[annotationSurface] = surfaceExperimental
	cmd := &cobra.Command{
		Use:   "export <chart-name>",
		Short: "Export a chart's subscribers and email a download link",
		Long: `Queue a ZIP containing a CSV of customers contributing to a realtime chart.
With OAuth or a developer API key, the signed-in developer receives the email.
With a project API key or service account, the project owner receives it.
Confirm or pass --yes.

Without --config the chart defaults apply. Use a JSON object with optional
start_date, end_date (YYYY-MM-DD), resolution, filters, segment and selectors.
Run 'rc charts options <chart-name>' for chart-specific choices.
Check progress with 'rc charts export-status <chart-name> <export-id>'.`,
		Example: `  rc charts export revenue --yes --json
  echo '{"start_date":"2026-01-01","end_date":"2026-01-31","filters":[{"name":"store","values":["app_store"]}]}' | rc charts export revenue --config - --yes`,
		Args:        cobra.ExactArgs(1),
		Annotations: withOperations(annotations, "create-chart-subscriber-list-export"),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			params := &api.CreateChartSubscriberListExportParams{}
			if cmd.Flags().Changed("config") {
				if err := readJSONConfigForRequest(configPath, &params, maxConfigBytes); err != nil {
					return usageError{err}
				}
				if params == nil {
					return usageError{fmt.Errorf("--config requires a JSON object")}
				}
			}
			rt, charts, project, err := chartExportTarget(cmd, name)
			if err != nil {
				return err
			}
			token, source := rt.Config.Credential()
			recipient := "the project owner for project credentials or the authenticated developer for developer credentials"
			switch {
			case source == config.SourceOAuth || strings.HasPrefix(token, "dk_"):
				recipient = "the authenticated developer"
			case strings.HasPrefix(token, "sk_"):
				recipient = "the project owner"
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Export subscriber data for chart %q in project %q and email the link to %s?", name, project, recipient)); err != nil {
				return err
			}
			job, err := charts.ExportSubscribers(cmd.Context(), project, name, *params)
			if err != nil {
				return err
			}
			rt.Out.Hint(fmt.Sprintf("Check progress: rc charts export-status %s %s", name, job.ID))
			job.DownloadURL = nil
			return rt.Out.Render(job)
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "chart parameters as a JSON file, or - for stdin")
	return cmd
}

func newChartsExportStatusCmd() *cobra.Command {
	var wait time.Duration
	var showURL bool
	cmd := &cobra.Command{
		Use:   "export-status <chart-name> <export-id>",
		Short: "Check a subscriber export and optionally reveal the private download URL",
		Long: `Check once or poll until succeeded or failed with --wait. A failed job includes
error_message. Use --show-url only in a private session. Anyone with the URL can
read customer data until it expires. Check again to refresh the URL. If a
successful job no longer has a file, queue a new export.`,
		Example:     `  rc charts export-status revenue 3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01 --wait 2m --json`,
		Args:        cobra.ExactArgs(2),
		Annotations: withOperations(map[string]string{annotationSurface: surfaceExperimental}, "get-chart-subscriber-list-export"),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[1])
			if err != nil {
				return usageError{fmt.Errorf("export ID must be a UUID")}
			}
			if wait < 0 {
				return usageError{fmt.Errorf("--wait cannot be negative")}
			}
			rt, charts, project, err := chartExportTarget(cmd, args[0])
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			if wait > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, wait)
				defer cancel()
			}
			finalPoll := false
			for {
				job, err := charts.SubscriberExport(ctx, project, args[0], id)
				if err != nil {
					return err
				}
				if wait == 0 || (job.Status != api.ChartSubscriberListExportStatusPending && job.Status != api.ChartSubscriberListExportStatusRunning) {
					if !showURL && job.DownloadURL != nil {
						job.DownloadURL = nil
						rt.Out.Hint("Use --show-url in a private session to reveal the download link.")
					}
					return rt.Out.Render(job)
				}
				if finalPoll {
					<-ctx.Done()
					return ctx.Err()
				}
				// Charts share a 25 request/minute budget. Near the deadline,
				// split the remaining time between waiting and the request.
				// Allow only one retry inside the last interval.
				const interval = 5 * time.Second
				deadline, _ := ctx.Deadline()
				remaining := time.Until(deadline)
				delay := min(interval, remaining/2)
				finalPoll = remaining <= interval
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(delay):
				}
			}
		},
	}
	cmd.Flags().DurationVar(&wait, "wait", 0, "poll up to this duration, e.g. 2m (default checks once)")
	cmd.Flags().BoolVar(&showURL, "show-url", false, "include the private subscriber download link in output")
	return cmd
}

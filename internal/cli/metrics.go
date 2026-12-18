package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newMetricsCmd() *cobra.Command {
	cmd := bindOperation("metrics", GetOverviewMetricsBinding, operationPolicy{})
	cmd.Command.Args = nil
	cmd.Command.Short = "Show the project Overview metrics"
	cmd.Command.Long = `Shows the project Overview: the headline metrics — Active Trials, Active Subscriptions, MRR, and Revenue — each with its current value and period. For time series with filters and segments, use 'rc charts'.`
	cmd.Command.Example = "  rc metrics\n  rc metrics --json | jq '.data.metrics[] | {id, value}'"
	cmd.Render = func(t operationTarget, overview *api.OverviewMetrics) error {
		rows := make([][]string, 0, len(overview.Metrics))
		for _, m := range overview.Metrics {
			rows = append(rows, []string{m.ID, m.Name, fmt.Sprintf("%v", m.Value), m.Unit, string(m.Period)})
		}
		return t.Out.RenderTable(output.Table{
			Columns: []string{"ID", "NAME", "VALUE", "UNIT", "PERIOD"},
			Rows:    rows,
			Raw:     overview,
		})
	}
	GetOverviewMetricsFlags{Currency: Ignore()}.Register(cmd.Command)
	return cmd.Command
}

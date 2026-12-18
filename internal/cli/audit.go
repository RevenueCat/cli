package cli

import (
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newAuditCmd() *cobra.Command {
	op := ListAuditLogsFlags{
		StartDate: Default().Help("first day to include (YYYY-MM-DD)"),
		EndDate:   Default().Help("last day to include (YYYY-MM-DD)"),
	}.Binding()
	op.Validate = func(input api.ListAuditLogsParams) error { return dateRange(input.StartDate, input.EndDate) }
	cmd := fromAPI(op)
	cmd.Command.Use = "audit"
	cmd.Command.Short = "List recent audit log entries"
	cmd.Command.Long = `Lists audit log entries for the project, newest first. Each entry
records the actor (user or API key), action type, and target. Useful for
compliance review and debugging "who changed this?" questions.`
	cmd.Command.Example = `  rc audit --limit 50
  rc audit --start-date 2026-01-01 --end-date 2026-01-31 --json
  rc audit --json | jq '.data.items[] | select(.action_type | contains("delete"))'
  rc audit --cursor log_abc --limit 100`
	cmd.SetRows([]string{"OCCURRED", "ACTION", "ACTOR", "TARGET TYPE", "TARGET"}, func(log api.AuditLog) []string {
		return []string{formatMillis(log.OccurredAt), log.ActionType, log.ActorIdentifier, log.TargetType, log.TargetIdentifier}
	})
	return cmd.Command
}

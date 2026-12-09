package cli

import (
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newAuditCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "List recent audit log entries",
		Long: `Lists audit log entries for the project, newest first. Each entry
records the actor (user or API key), action type, and target. Useful for
compliance review and debugging "who changed this?" questions.`,
		Example: `  rc audit --limit 50
  rc audit --json | jq '.data.items[] | select(.action_type | contains("delete"))'
  rc audit --cursor log_abc --limit 100`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			page, err := client.Audit.List(cmd.Context(), projectID, opts)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, log := range page.Items {
				rows = append(rows, []string{
					formatMillis(log.OccurredAt),
					log.ActionType,
					log.ActorIdentifier,
					log.TargetType,
					log.TargetIdentifier,
				})
			}
			return renderList(rt, page, output.Table{
				Columns: []string{"OCCURRED", "ACTION", "ACTOR", "TARGET TYPE", "TARGET"},
				Rows:    rows,
			})
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

package cli

import (
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newCheckpointsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "checkpoints",
		Aliases: []string{"checkpoint"},
		// Hidden from --help until Checkpoint rules roll out.
		Annotations: map[string]string{annotationSurface: surfaceExperimental},
		Short:       "View Checkpoints",
		Long: `A Checkpoint is a point in your app, such as app open or after onboarding,
where Checkpoint rules decide which Flow a customer sees.`,
		Example: `  rc checkpoints list`,
	}
	cmd.AddCommand(newCheckpointsListCmd())
	return cmd
}

func newCheckpointsListCmd() *cobra.Command {
	cmd := fromAPI(ListCheckpointsBinding)
	cmd.Command.Short = "List Checkpoints"
	cmd.Command.Long = `Lists the project's Checkpoints with the identifier your app uses for each one.`
	cmd.Command.Example = `  rc checkpoints list
  rc checkpoints list --json | jq '.data.items[] | {id, identifier}'`
	cmd.SetRows([]string{"ID", "IDENTIFIER", "CREATED VIA", "CREATED"}, func(c api.Checkpoint) []string {
		return []string{c.ID, c.Identifier, nonEmpty(string(c.CreatedVia), "—"), formatMillis(c.CreatedAt)}
	})
	return cmd.Command
}

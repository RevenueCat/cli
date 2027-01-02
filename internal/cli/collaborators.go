package cli

import (
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newCollaboratorsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "collaborators",
		Aliases: []string{"collaborator"},
		Short:   "See who has access to a project",
		Long: `Collaborators are the people with access to a project. Each one has a role
that decides what they can see and change.`,
		Example: `  rc collaborators list`,
	}
	cmd.AddCommand(newCollaboratorsListCmd())
	return cmd
}

func newCollaboratorsListCmd() *cobra.Command {
	cmd := fromAPI(ListCollaboratorsBinding)
	cmd.Command.Short = "List a project's collaborators"
	cmd.Command.Long = `Lists the people with access to the project, including its owner, with each
person's role and whether they use two-factor authentication. Invitations that
haven't been accepted yet are listed as pending.`
	cmd.Command.Example = `  rc collaborators list
  rc collaborators list --json | jq '.data.items[] | select(.has_mfa | not) | .email'`
	cmd.SetRows([]string{"ID", "EMAIL", "NAME", "ROLE", "STATUS", "2FA"}, func(c api.Collaborator) []string {
		return []string{c.ID, string(c.Email), nonEmpty(derefStr(c.Name), "—"), string(c.Role), collaboratorStatus(c), yesNo(c.HasMfa)}
	})
	return cmd.Command
}

// The API leaves the owner's accepted_at empty too, so null alone doesn't mean pending.
func collaboratorStatus(c api.Collaborator) string {
	if c.AcceptedAt == nil && c.Role != api.CollaboratorRoleOwner {
		return "pending"
	}
	return "active"
}

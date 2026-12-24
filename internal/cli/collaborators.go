package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

// collaboratorRoles starts from the role with the least access.
var collaboratorRoles = []string{"read_only", "customer_support", "operations", "growth_specialist", "developer", "admin"}

const collaboratorKeyNote = `Needs a browser login (rc auth login) or a developer API key: a project's secret
API key is refused.`

func newCollaboratorsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "collaborators",
		Aliases: []string{"collaborator"},
		Short:   "Manage who has access to a project",
		Long: `Collaborators are the people with access to a project. Each one has a role
that decides what they can see and change.`,
		Example: `  rc collaborators list
  rc collaborators invite --email ana@example.com --role developer`,
	}
	cmd.AddCommand(
		newCollaboratorsListCmd(),
		newCollaboratorsInviteCmd(),
		newCollaboratorsUpdateCmd(),
		newCollaboratorsRemoveCmd(),
	)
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

func newCollaboratorsInviteCmd() *cobra.Command {
	var email, role string
	cmd := &cobra.Command{
		Annotations: withOperations(requiresConfirmation(), "invite-collaborator"),
		Use:         "invite",
		Short:       "Invite someone to a project",
		Long: `Emails someone an invitation to join the project. They have no access until they
accept it. Prompts for the email and role when run interactively.

Inviting an address that already has a pending invitation sends it again and
keeps its role. Use rc collaborators update to change the role.

` + collaboratorKeyNote + `

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc collaborators invite --email ana@example.com --role developer
  rc collaborators invite --email ana@example.com --role read_only --yes --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if email == "" {
				if !rt.CanPrompt() {
					return usageError{fmt.Errorf("--email is required")}
				}
				if err := tui.Form(false).Field(huh.NewInput().Title("Email").Value(&email).Validate(tui.Required("email"))).Run(); err != nil {
					return err
				}
			}
			role, err := chooseCollaboratorRole(rt, role)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Invite %s to project %q as %s?", output.SanitizeLine(email), projectID, role)); err != nil {
				return err
			}
			c, err := client.Collaborators.Invite(cmd.Context(), projectID, api.InviteCollaboratorRequest{
				Email: email,
				Role:  api.InviteCollaboratorRequestRole(role),
			})
			if err != nil {
				return withCollaboratorKeyHint(rt, err)
			}
			if string(c.Role) == role {
				rt.Out.Success(fmt.Sprintf("Invited %s as %s", c.Email, c.Role))
			} else {
				rt.Out.Success(fmt.Sprintf("Sent the invitation to %s again", c.Email))
				rt.Out.AlwaysWarn(fmt.Sprintf("The invitation was already pending, so it keeps its role %s, not %s. To change it: rc collaborators update %s --role %s", c.Role, role, c.ID, role))
			}
			return rt.Out.Render(c)
		},
	}
	cmd.Flags().StringVar(&email, "email", "", "email address to invite (required)")
	cmd.Flags().StringVar(&role, "role", "", "role they get on accepting: "+strings.Join(collaboratorRoles, ", ")+" (required)")
	return cmd
}

func newCollaboratorsUpdateCmd() *cobra.Command {
	var role string
	cmd := &cobra.Command{
		Annotations: withOperations(requiresConfirmation(), "update-collaborator"),
		Use:         "update [id]",
		Short:       "Change a collaborator's role",
		Long: `Changes the role of a collaborator or of a pending invitation. You can't change
your own role or the owner's. Omit the ID in a terminal to pick from a list.

` + collaboratorKeyNote + `

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc collaborators update collab_x --role admin
  rc collaborators update collab_x --role read_only --yes`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			current, err := resolveCollaborator(cmd.Context(), rt, client, projectID, argAt(args, 0))
			if err != nil {
				return err
			}
			role, err := chooseCollaboratorRole(rt, role)
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Change %s in project %q to %s?", collaboratorLabel(current), projectID, role)); err != nil {
				return err
			}
			c, err := client.Collaborators.Update(cmd.Context(), projectID, current.ID, api.UpdateCollaboratorRequest{Role: api.UpdateCollaboratorRequestRole(role)})
			if err != nil {
				return withCollaboratorKeyHint(rt, err)
			}
			rt.Out.Success(fmt.Sprintf("Changed %s to %s", c.Email, c.Role))
			return rt.Out.Render(c)
		},
	}
	cmd.Flags().StringVar(&role, "role", "", "new role: "+strings.Join(collaboratorRoles, ", ")+" (required)")
	return cmd
}

func newCollaboratorsRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Annotations: withOperations(requiresConfirmation(), "remove-collaborator"),
		Use:         "remove [id]",
		Short:       "Remove a collaborator or cancel an invitation",
		Long: `Ends someone's access to the project, or cancels their invitation if they haven't
accepted it yet. The owner can't be removed. Omit the ID in a terminal to pick
from a list.

Reversibility: invite them again to give access back.

` + collaboratorKeyNote + `

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc collaborators remove collab_x
  rc collaborators remove collab_x --yes`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			c, err := resolveCollaborator(cmd.Context(), rt, client, projectID, argAt(args, 0))
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Remove %s from project %q? They lose access right away.", collaboratorLabel(c), projectID)
			success := "Removed " + nonEmpty(string(c.Email), c.ID)
			if c.Email != "" && collaboratorStatus(c) == "pending" {
				question = fmt.Sprintf("Cancel the invitation for %s to project %q?", collaboratorLabel(c), projectID)
				success = "Cancelled the invitation for " + string(c.Email)
			}
			if err := confirmOrAbort(rt, question); err != nil {
				return err
			}
			removed, err := client.Collaborators.Remove(cmd.Context(), projectID, c.ID)
			if err != nil {
				return withCollaboratorKeyHint(rt, err)
			}
			rt.Out.Success(success)
			return rt.Out.Render(removed)
		},
	}
}

// A project's secret key can list collaborators but not change them, and the API
// answers "Invalid API key", which reads as if the key were broken.
func withCollaboratorKeyHint(rt *Runtime, err error) error {
	var apiErr *api.APIError
	token, _ := rt.Config.Credential()
	if errors.As(err, &apiErr) && apiErr.Status == 401 && strings.HasPrefix(token, "sk_") {
		return WithHint(err, "A project's secret API key (sk_...) can't manage collaborators. Use rc auth login or a developer API key.")
	}
	return err
}

// chooseCollaboratorRole returns the --role value, or asks for one in a terminal.
func chooseCollaboratorRole(rt *Runtime, flag string) (string, error) {
	var preset *string
	if flag != "" {
		if !api.InviteCollaboratorRequestRole(flag).Valid() {
			return "", usageError{fmt.Errorf("--role must be one of: %s", strings.Join(collaboratorRoles, ", "))}
		}
		preset = &flag
	}
	var choices []Choice[string]
	for _, role := range collaboratorRoles {
		choices = append(choices, Choice[string]{Value: role, Label: role, Flag: "--role " + role})
	}
	return decide(rt, "Role", preset, choices)
}

// resolveCollaborator finds who an ID belongs to, so the confirmation can name
// them. An ID that isn't in the list is passed on for the API to refuse.
func resolveCollaborator(ctx context.Context, rt *Runtime, client *api.Client, projectID, arg string) (api.Collaborator, error) {
	list := sync.OnceValues(func() (*api.Page[api.Collaborator], error) {
		return client.Collaborators.List(ctx, projectID, api.ListOptions{All: true})
	})
	id, err := requireID(rt, arg, "collaborator", func() ([]PickerItem, error) {
		page, err := list()
		if err != nil {
			return nil, err
		}
		var items []PickerItem
		for _, c := range page.Items {
			if c.Role != api.CollaboratorRoleOwner {
				items = append(items, PickerItem{ID: c.ID, Label: collaboratorLabel(c)})
			}
		}
		return items, nil
	})
	if err != nil {
		return api.Collaborator{}, err
	}
	page, err := list()
	if err != nil {
		return api.Collaborator{}, err
	}
	for _, c := range page.Items {
		if c.ID == id {
			if c.Role == api.CollaboratorRoleOwner {
				return c, fmt.Errorf("%s owns the project, so they can't be changed or removed", c.Email)
			}
			return c, nil
		}
	}
	return api.Collaborator{ID: id}, nil
}

// collaboratorLabel names the person and their role, such as "ana@example.com (admin, pending)".
func collaboratorLabel(c api.Collaborator) string {
	if c.Email == "" {
		return c.ID
	}
	return output.SanitizeLine(fmt.Sprintf("%s (%s, %s)", c.Email, c.Role, collaboratorStatus(c)))
}

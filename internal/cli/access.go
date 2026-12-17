package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newBillingCmd() *cobra.Command {
	const auth = "Use an OAuth access token or a developer API key. Project secret keys cannot access account billing."
	cmd := &cobra.Command{Use: "billing", Short: "Inspect account billing and invoices"}
	show := apiRead("show", api.GetAccountBillingOperation)
	show.Long = show.Short + ". " + auth
	invoices := fromAPI(api.ListAccountBillingInvoicesOperation)
	invoices.Use = "invoices"
	invoices.Long = invoices.Short + ". " + auth
	invoices.Table = func(items []api.AccountBillingInvoice) (output.Table, error) {
		t := output.Table{Columns: []string{"ID", "ISSUED", "STATUS", "AMOUNT DUE (CENTS)"}, Empty: "no invoices"}
		for _, i := range items {
			t.Rows = append(t.Rows, []string{i.ID, formatMillis(i.IssuedAt), i.Status, strconv.Itoa(i.AmountDueCents)})
		}
		return t, nil
	}
	cmd.AddCommand(show, invoices.Command)
	return cmd
}

func newCollaboratorsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "collaborators", Short: "See who has access to the project"}
	list := fromAPI(api.ListCollaboratorsOperation)
	list.Table = func(items []api.Collaborator) (output.Table, error) {
		t := output.Table{Columns: []string{"ID", "EMAIL", "ROLE", "STATUS"}, Empty: "no collaborators"}
		for _, c := range items {
			status := "accepted"
			if c.AcceptedAt == nil {
				status = "pending"
			}
			t.Rows = append(t.Rows, []string{c.ID, string(c.Email), string(c.Role), status})
		}
		return t, nil
	}
	cmd.AddCommand(list.Command)
	return cmd
}

func newAPIKeysCmd() *cobra.Command {
	const auth = "Returns metadata only. Use a secret or developer API key with explicit project_configuration:api_keys:read permission. OAuth tokens and wildcard permissions are not accepted."
	cmd := &cobra.Command{Use: "api-keys", Short: "Inspect project secret key metadata and permissions"}
	show := apiRead("show", api.GetSecretAPIKeyOperation)
	show.Long = show.Short + ". " + auth
	list := fromAPI(api.ListSecretAPIKeysOperation)
	list.Long = list.Short + ". " + auth
	list.Table = func(items []api.SecretAPIKey) (output.Table, error) {
		t := output.Table{Columns: []string{"ID", "LABEL", "API VERSION", "CREATED"}, Empty: "no active secret keys"}
		for _, k := range items {
			t.Rows = append(t.Rows, []string{k.ID, k.Label, string(k.APIVersion), formatMillis(k.CreatedAt)})
		}
		return t, nil
	}
	cmd.AddCommand(list.Command, show)
	return cmd
}

func newIAMCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "iam", Short: "Inspect identity settings and customer attribute permissions"}
	cmd.AddCommand(apiRead("settings", api.GetIamSettingsOperation), apiTable("permissions", api.GetIamAttributePermissionsOperation, func(p *api.IAMAttributePermissions) output.CardTable {
		t := output.CardTable{Columns: []string{"ATTRIBUTE", "EFFECTIVE READ", "EFFECTIVE WRITE"}, Rows: [][]string{
			{"Reserved defaults", string(p.ReservedDefaults.EffectiveReadPermission), ""},
			{"Custom defaults", string(p.CustomDefaults.EffectiveReadPermission), string(p.CustomDefaults.EffectiveWritePermission)},
		}}
		for _, v := range p.CustomOverrides {
			t.Rows = append(t.Rows, []string{v.Key, string(v.EffectiveReadPermission), string(v.EffectiveWritePermission)})
		}
		return t
	}))
	return cmd
}

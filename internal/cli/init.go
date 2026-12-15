package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/config"
)

func newInitCmd() *cobra.Command {
	var claimable bool
	var name string

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Start a test project without an account, and claim it later",
		Long: `Creates a Test Store project with no RevenueCat account behind it, so an
agent can start building right away with the usual commands (rc products,
rc entitlements, rc offerings, rc apps list).

The project is a test project: nothing reaches a real store before it is
claimed, and it is deleted when it expires unless claimed. When your human is
ready, run ` + "`rc auth claim`" + `: it prints a link and a code for them, and the
project moves to their account. This profile's access ends at the claim.

The project's identity is stored in the active profile
(~/.config/revenuecat/<profile>.json, mode 0600) and never printed. The
profile must not already hold a credential; use --profile for a fresh one.`,
		Example: `  # Agent: start a project and read its ID and expiry
  rc init --claimable --name "Habit Tracker" --json

  # Keep an existing login untouched by using a separate profile
  rc init --claimable --profile sandbox`,
		Annotations: map[string]string{annotationSurface: surfaceExperimental},
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			if !claimable {
				return usageError{fmt.Errorf("rc init needs --claimable; to work in an existing account, run `rc auth login`")}
			}
			if present := rt.Config.PresentCredentialSources(); len(present) > 0 {
				return WithHint(
					fmt.Errorf("this profile already has a credential (%s)", rt.Config.DescribeSource(present[0])),
					"Start the project in a fresh profile:  rc init --claimable --profile <name>",
				)
			}
			name = strings.TrimSpace(name)
			if name == "" {
				name = defaultProjectName()
			}

			rt.Out.Info("Creating a test project…")
			identity, err := rt.agentAuth().CreateIdentity(cmd.Context(), api.AgentIdentityRequest{Type: "anonymous", ProjectName: name})
			if err != nil {
				return fmt.Errorf("could not create the project: %w", err)
			}
			expiresAt, _ := time.Parse(time.RFC3339, identity.ExpiresAt)
			rt.Config.Claimable = &config.ClaimableIdentity{
				ProjectID:          identity.ProjectID,
				ProjectName:        name,
				Status:             config.ClaimStatusUnclaimed,
				ExpiresAt:          expiresAt,
				TestStorePublicKey: identity.TestStorePublicKey,
				IdentityAssertion:  identity.IdentityAssertion,
				ClaimToken:         identity.ClaimToken,
			}
			rt.Config.UseProjectID(identity.ProjectID)
			// Save before the first exchange so the identity survives a failure.
			if err := config.Save(rt.Globals.Profile, rt.Config); err != nil {
				return err
			}
			if err := rt.refreshClaimableToken(); err != nil {
				return fmt.Errorf("project %s was created, but getting its first access token failed: %w", identity.ProjectID, err)
			}

			profileName := config.ProfileName(rt.Globals.Profile)
			if rt.Out.IsJSON() {
				return rt.Out.Render(map[string]any{
					"project_id":            identity.ProjectID,
					"project_name":          name,
					"status":                config.ClaimStatusUnclaimed,
					"expires_at":            identity.ExpiresAt,
					"test_store_public_key": identity.TestStorePublicKey,
					"profile":               profileName,
				})
			}

			deletion := identity.ExpiresAt
			if !expiresAt.IsZero() {
				deletion = expiresAt.UTC().Format("2006-01-02 15:04 UTC") + " (in " + untilText(expiresAt) + ")"
			}
			rt.Out.Success(fmt.Sprintf("Created test project %s (%s)", name, identity.ProjectID))
			rt.Out.Field("Status", "unclaimed")
			rt.Out.Field("Deleted", deletion, "unless claimed")
			rt.Out.Field("Test Store public key", identity.TestStorePublicKey, "for the SDK")
			rt.Out.Field("Profile", profileName)
			rt.Out.Notice(
				"This is a test project with no account behind it.",
				"It is deleted when it expires unless your human claims it.",
				"Nothing reaches a real store before the claim.",
			)
			rt.Out.Hint("Build with the usual commands:  rc products create, rc entitlements create, rc offerings create")
			rt.Out.Hint("When your human is ready:  rc auth claim")
			if identity.TermsURL != "" {
				rt.Out.Hint("Terms: " + identity.TermsURL)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&claimable, "claimable", false, "create a test project with no account; a human claims it later with `rc auth claim`")
	cmd.Flags().StringVar(&name, "name", "", "project name (default: the current directory's name)")
	return cmd
}

func defaultProjectName() string {
	if wd, err := os.Getwd(); err == nil {
		if base := filepath.Base(wd); base != "/" && base != "." {
			return base
		}
	}
	return "My App"
}

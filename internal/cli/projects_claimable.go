package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/config"
)

// claimRequirementLabels gives readable text for the server's
// requires_claim_for values; claimRequirementsText falls back to the raw
// value so a new one still shows without a CLI release.
var claimRequirementLabels = map[string]string{
	"app_store_apps":    "App Store apps",
	"play_store_apps":   "Play Store apps",
	"store_credentials": "store credentials",
	"webhooks":          "webhooks",
	"integrations":      "integrations",
}

func claimRequirementsText(values []string) string {
	labels := make([]string, 0, len(values))
	for _, v := range values {
		label, ok := claimRequirementLabels[v]
		if !ok {
			label = strings.ReplaceAll(v, "_", " ")
		}
		labels = append(labels, label)
	}
	return strings.Join(labels, ", ")
}

// notLoggedInHint is what every logged-out failure suggests, so an agent with
// no account sees both ways in and when each fits.
const notLoggedInHint = "Have an account? Run `rc auth login` or set RC_API_KEY. No account yet? `rc auth signup` makes one now (your human agrees to the Terms first), or `rc projects create --claimable --name <name>` starts without one and your human claims it later."

// noAccountHelp is the same choice for help screens and the home screen.
const noAccountHelp = `No account yet?
  rc auth signup                                 make one now (your human agrees to the Terms first)
  rc projects create --claimable --name <name>   start without one, your human claims it later`

// createClaimableProject creates a Test Store project with no account behind
// it (rc projects create --claimable), stores its identity in the profile and
// makes it the active project. Its access token goes in the OAuth slot, marked
// AuthOriginClaimable, so every command uses and renews it like a login.
func createClaimableProject(rt *Runtime, name string) error {
	if present := rt.Config.PresentCredentialSources(); len(present) > 0 {
		return WithHint(
			fmt.Errorf("this profile already has a credential (%s)", rt.Config.DescribeSource(present[0])),
			"Start the project in a fresh profile:  rc projects create --claimable --name <name> --profile <profile>",
		)
	}
	rt.Out.Info("Creating a test project…")
	identity, err := rt.oauthService().CreateIdentity(rt.Ctx, api.AgentIdentityRequest{Type: "anonymous", ProjectName: name})
	if err != nil {
		return fmt.Errorf("could not create the project: %w", err)
	}
	expiresAt, _ := time.Parse(time.RFC3339, identity.ExpiresAt)
	rt.Config.Claimable = &config.ClaimableIdentity{
		ProjectID:          identity.ProjectID,
		ExpiresAt:          expiresAt,
		TestStorePublicKey: identity.TestStorePublicKey,
		IdentityAssertion:  identity.IdentityAssertion,
		ClaimToken:         identity.ClaimToken,
	}
	rt.Config.ClaimedProjectID = ""
	rt.Config.SetOAuthTokens("", "", time.Time{})
	rt.Config.AuthSource = config.AuthOriginClaimable
	rt.Config.UseProjectID(identity.ProjectID)
	// Save before the first exchange so the identity survives a failure; the
	// next command retries it.
	if err := config.Save(rt.Globals.Profile, rt.Config); err != nil {
		return err
	}
	if err := rt.refreshToken(); err != nil {
		return fmt.Errorf("project %s was created, but getting its first access token failed: %w", identity.ProjectID, err)
	}

	profileName := config.ProfileName(rt.Globals.Profile)
	if rt.Out.IsJSON() {
		out := map[string]any{
			"project_id":            identity.ProjectID,
			"project_name":          name,
			"status":                claimUnclaimed,
			"expires_at":            identity.ExpiresAt,
			"test_store_public_key": identity.TestStorePublicKey,
			"profile":               profileName,
		}
		if len(identity.RequiresClaimFor) > 0 {
			out["requires_claim_for"] = identity.RequiresClaimFor
		}
		return rt.Out.Render(out)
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
	notice := []string{
		"This is a test project with no account behind it.",
		"It is deleted when it expires unless your human claims it.",
		"Nothing reaches a real store before the claim.",
	}
	if len(identity.RequiresClaimFor) > 0 {
		notice = append(notice, "Needs a claim first:  "+claimRequirementsText(identity.RequiresClaimFor))
	}
	rt.Out.Notice(notice...)
	rt.Out.Hint("Build with the usual commands:  rc products create, rc entitlements create, rc offerings create")
	rt.Out.Hint("Try a Test Store purchase:  rc customers simulate-purchase --app-id <test store app> --product <product> --app-user-id <user> --public-api-key " + identity.TestStorePublicKey + " --yes")
	rt.Out.Hint("When your human is ready:  rc auth claim")
	if identity.TermsURL != "" {
		rt.Out.Hint("Terms: " + identity.TermsURL)
	}
	return nil
}

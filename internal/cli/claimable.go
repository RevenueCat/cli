package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/config"
)

// ErrProjectClaimed means the profile's project was claimed by a human, so the
// identity this profile held no longer works.
var ErrProjectClaimed = errors.New("project was claimed")

const claimedHint = "Ask the project owner for a secret API key, then run `rc auth login --api-key <key>`."

func errClaimedNoCredential(projectID string) error {
	return WithHint(fmt.Errorf("%w: %s now belongs to its owner and this profile's access has ended", ErrProjectClaimed, projectID), claimedHint)
}

func (r *Runtime) agentAuth() *api.AgentAuthService {
	return api.NewAgentAuthService(api.AgentAuthOptions{
		BaseURL:      oauthBaseURL(),
		UserAgent:    userAgent(r.Globals.Version),
		ExtraHeaders: requestHeaders(r.Globals),
	})
}

// refreshClaimableToken swaps the stored identity assertion for a fresh
// access token and saves it. A project_claimed answer means the human claimed
// the project, so the profile drops its pre-claim secrets.
func (r *Runtime) refreshClaimableToken() error {
	ci := r.Config.Claimable
	tok, err := r.agentAuth().ExchangeAssertion(r.Ctx, ci.IdentityAssertion)
	if err != nil {
		if api.IsProjectClaimed(err) {
			r.markClaimed()
		}
		return err
	}
	ci.AccessToken = tok.AccessToken
	ci.AccessTokenExpiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	r.client = nil
	return config.Save(r.Globals.Profile, r.Config)
}

func (r *Runtime) markClaimed() {
	if !r.Config.HasClaimableIdentity() {
		return
	}
	r.Config.Claimable.MarkClaimed()
	r.client = nil
	_ = config.Save(r.Globals.Profile, r.Config)
}

// untilText renders the time left before t, e.g. "71 hours" or "10 minutes".
func untilText(t time.Time) string {
	d := time.Until(t)
	switch {
	case d <= 0:
		return "no time"
	case d >= 2*time.Hour:
		return fmt.Sprintf("%d hours", int(d.Hours()))
	case d >= time.Hour:
		return "1 hour"
	case d >= 2*time.Minute:
		return fmt.Sprintf("%d minutes", int(d.Round(time.Minute).Minutes()))
	default:
		return "1 minute"
	}
}

// userCodeText groups a 6-digit claim code as "482 913" so a human can read it
// aloud; other lengths are left as they are.
func userCodeText(code string) string {
	if len(code) == 6 {
		return code[:3] + " " + code[3:]
	}
	return code
}

// claimableStatus reports a project started with `rc projects create --claimable`. It
// exchanges the assertion once so a claim made since the last command shows up
// as claimed (the server answers project_claimed).
func claimableStatus(rt *Runtime, profileName string) error {
	ci := rt.Config.Claimable
	confirmed := true
	if rt.Config.HasClaimableIdentity() {
		if err := rt.refreshClaimableToken(); err != nil && !api.IsProjectClaimed(err) {
			confirmed = false
		}
	}
	unclaimed := ci.Status == config.ClaimStatusUnclaimed

	if rt.Out.IsJSON() {
		out := map[string]any{
			"profile":           profileName,
			"authenticated":     unclaimed,
			"method":            "claimable",
			"credential_source": string(config.SourceNone),
			"project_id":        ci.ProjectID,
			"claim_status":      ci.Status,
			"status_confirmed":  confirmed,
		}
		if unclaimed {
			out["credential_source"] = string(config.SourceClaimable)
			if !ci.ExpiresAt.IsZero() {
				out["expires_at"] = ci.ExpiresAt.UTC().Format(time.RFC3339)
				out["expires_in_seconds"] = max(0, int(time.Until(ci.ExpiresAt).Seconds()))
			}
			out["claim_pending"] = ci.PendingClaim != nil && time.Now().Before(ci.PendingClaim.ExpiresAt)
		}
		return rt.Out.Render(out)
	}

	if !unclaimed {
		rt.Out.Success(fmt.Sprintf("Project %s: claimed", ci.ProjectID))
		rt.Out.Field("Profile", profileName)
		rt.Out.Info("This profile's access ended at the claim.")
		rt.Out.Hint(claimedHint)
		return nil
	}
	if ci.ExpiresAt.IsZero() {
		rt.Out.Success(fmt.Sprintf("Project %s: unclaimed", ci.ProjectID))
	} else if time.Until(ci.ExpiresAt) > 0 {
		rt.Out.Success(fmt.Sprintf("Project %s: unclaimed, deleted in %s unless claimed", ci.ProjectID, untilText(ci.ExpiresAt)))
	} else {
		rt.Out.Warn(fmt.Sprintf("Project %s: unclaimed and past its deletion time", ci.ProjectID))
	}
	rt.Out.Field("Profile", profileName)
	if p := ci.PendingClaim; p != nil && time.Now().Before(p.ExpiresAt) {
		rt.Out.Field("Claim", "open "+p.VerificationURIComplete+" and enter "+userCodeText(p.UserCode), "valid "+untilText(p.ExpiresAt))
	}
	if !confirmed {
		rt.Out.Info("Could not reach RevenueCat to confirm the claim status.")
	}
	rt.Out.Hint("When your human is ready:  rc auth claim")
	return nil
}

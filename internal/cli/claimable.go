package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/revenuecat/cli/internal/config"
)

// ErrProjectClaimed means the profile's project was claimed by a human, so the
// identity this profile held no longer works.
var ErrProjectClaimed = errors.New("project was claimed")

// afterClaimLogin is how the agent regains access once its human owns the
// project: browser login runs without prompts and waits for their approval.
const afterClaimLogin = "rc auth login --oauth"

const claimedHint = "To keep working on it, run `" + afterClaimLogin + "` (the owner approves in the browser), or `rc auth login --api-key <key>` with a secret key from them."

func errClaimedNoCredential(projectID string) error {
	return WithHint(fmt.Errorf("%w: %s now belongs to its owner and this profile's access has ended", ErrProjectClaimed, projectID), claimedHint)
}

// resolveClaim asks RevenueCat whether a human has claimed this profile's
// unclaimed project since the last command, by exchanging its identity
// assertion once (refreshToken switches the profile to claimed on a
// project_claimed answer). Commands that act on the claim state call it
// first: login and signup, setup, and auth status.
func (r *Runtime) resolveClaim() error {
	if r.Config.Claimable == nil {
		return nil
	}
	return r.refreshToken()
}

// markClaimed switches the profile to claimed. The identity and its token
// stop working at the claim, so only the project ID is kept, for the login
// that follows (clearProjectBinding).
func (r *Runtime) markClaimed() error {
	c := r.Config
	c.ClaimedProjectID = c.Claimable.ProjectID
	c.Claimable = nil
	c.TokenType, c.AccessToken, c.RefreshToken, c.TokenExpiresAt, c.AuthSource = "", "", "", time.Time{}, ""
	r.client = nil
	return config.Save(r.Globals.Profile, c)
}

// Claim states, as rc auth claim streams them and rc auth status nests the
// current one under "claim".
const (
	claimUnclaimed = "unclaimed"
	claimPending   = "pending"
	claimClaimed   = "claimed"
	claimExpired   = "expired"
)

// claimReport is one state of a project started without an account.
type claimReport struct {
	Status             string `json:"status"`
	ProjectID          string `json:"project_id"`
	TestStorePublicKey string `json:"test_store_public_key,omitempty"`
	// ProjectExpiresAt is when an unclaimed project is deleted.
	ProjectExpiresAt time.Time `json:"project_expires_at,omitzero"`
	// The claim code a human enters, while pending.
	UserCode                string    `json:"user_code,omitempty"`
	VerificationURIComplete string    `json:"verification_uri_complete,omitempty"`
	ExpiresAt               time.Time `json:"expires_at,omitzero"`
	// Next is the command to run from here.
	Next string `json:"next,omitempty"`
}

// currentClaim reports where the profile's claim stands; ok is false when the
// profile holds no project started without an account.
func currentClaim(cfg *config.Config) (report claimReport, ok bool) {
	if id := cfg.ClaimedProjectID; id != "" {
		return claimReport{Status: claimClaimed, ProjectID: id, Next: afterClaimLogin}, true
	}
	ci := cfg.Claimable
	if ci == nil {
		return claimReport{}, false
	}
	report = claimReport{
		Status:             claimUnclaimed,
		ProjectID:          ci.ProjectID,
		TestStorePublicKey: ci.TestStorePublicKey,
		ProjectExpiresAt:   jsonTime(ci.ExpiresAt),
		Next:               "rc auth claim",
	}
	if p := ci.PendingClaim; p != nil && time.Now().Before(p.ExpiresAt) {
		report.Status = claimPending
		report.UserCode = p.UserCode
		report.VerificationURIComplete = p.VerificationURIComplete
		report.ExpiresAt = jsonTime(p.ExpiresAt)
		report.Next = "rc auth claim --wait"
	}
	return report, true
}

// jsonTime drops what RFC 3339 output should not carry (sub-seconds, the
// local zone), so "2099-01-01T00:00:00Z" stays exactly that.
func jsonTime(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC().Truncate(time.Second)
}

// writeClaim renders a claim state for a human.
func writeClaim(rt *Runtime, r claimReport) {
	switch r.Status {
	case claimUnclaimed, claimPending:
		deletion := "unclaimed"
		if !r.ProjectExpiresAt.IsZero() {
			deletion += ", deleted in " + untilText(r.ProjectExpiresAt) + " unless claimed"
		}
		rt.Out.Field("Project", r.ProjectID, deletion)
		if r.TestStorePublicKey != "" {
			rt.Out.Field("Test Store public key", r.TestStorePublicKey, "for the SDK")
		}
		if r.Status == claimPending {
			rt.Out.Field("Claim", "open "+r.VerificationURIComplete+" and enter "+r.UserCode,
				"valid "+untilText(r.ExpiresAt)+"; if it expires, run `rc auth claim` again")
			return
		}
		rt.Out.Hint("When your human is ready:  rc auth claim")
	case claimClaimed:
		rt.Out.Success(fmt.Sprintf("Project %s was claimed.", r.ProjectID))
		rt.Out.Notice(
			"The project is now owned by your human, and this profile's access has ended.",
			"To keep working on it, run `"+afterClaimLogin+"`: it opens their browser to approve,",
			"and this project stays active in this profile.",
		)
		rt.Out.Hint("Or, with a secret API key from them:  rc auth login --api-key <key>")
	case claimExpired:
		rt.Out.Error("The claim code expired before the project was claimed.")
		rt.Out.Hint("Start a new one:  " + r.Next)
	}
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

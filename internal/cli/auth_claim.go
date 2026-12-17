package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/config"
	"github.com/revenuecat/cli/internal/output"
)

const (
	defaultClaimInterval = 5 * time.Second
	slowDownStep         = 5 * time.Second
)

// claimPollSleep waits between claim polls; tests swap it to avoid real waits.
var claimPollSleep = func(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func newAuthClaimCmd() *cobra.Command {
	var email string
	var noWait, wait bool

	cmd := &cobra.Command{
		Use:   "claim",
		Short: "Experimental: hand a project started with `rc projects create --claimable` to a human",
		Long: `Starts a claim for the unclaimed project in this profile and prints a link
and a code. Your human opens the link, signs in or creates an account, and
enters the code; the project then moves to their account.

By default the command waits until the project is claimed or the code expires.
With --no-wait it prints the link and code and exits; run it again with
--wait to resume waiting for the same code.

With --json, each state change is one JSON object on its own line:
  {"status":"pending","project_id":"...","user_code":"...","verification_uri_complete":"...","expires_at":"..."}
  {"status":"claimed","project_id":"..."}
  {"status":"expired","project_id":"...","next":"rc auth claim"}  (exit 1)

After the claim this profile's access ends. To keep working, the owner can give
you a secret API key (` + "`rc auth login --api-key <key>`" + `).`,
		Example: `  rc auth claim
  rc auth claim --email dev@example.com
  rc auth claim --no-wait --json
  rc auth claim --wait`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			if noWait && wait {
				return usageError{errors.New("pass either --wait or --no-wait, not both")}
			}
			if !rt.Config.HasClaimableIdentity() {
				if ci := rt.Config.Claimable; ci != nil && ci.Status == config.ClaimStatusClaimed {
					return errClaimedNoCredential(ci.ProjectID)
				}
				return WithHint(errors.New("this profile has no unclaimed project"), "Start one:  rc projects create --claimable --name <name>")
			}
			ci := rt.Config.Claimable

			pending := ci.PendingClaim
			if wait {
				if pending == nil || time.Now().After(pending.ExpiresAt) {
					return WithHint(errors.New("no claim code is waiting"), "Start one:  rc auth claim")
				}
			} else {
				attempt, err := rt.agentAuth().StartClaim(cmd.Context(), ci.ClaimToken, email)
				if err != nil {
					return fmt.Errorf("could not start the claim: %w", err)
				}
				pending = &config.PendingClaim{
					UserCode:                attempt.UserCode,
					VerificationURIComplete: attempt.VerificationURIComplete,
					ExpiresAt:               time.Now().Add(time.Duration(attempt.ExpiresIn) * time.Second),
					IntervalSeconds:         attempt.Interval,
				}
				ci.PendingClaim = pending
				if err := config.Save(rt.Globals.Profile, rt.Config); err != nil {
					return err
				}
			}

			// Under --json every state change is one JSON line on stdout, so an
			// agent can relay the link and code while this waits.
			if rt.Out.IsJSON() {
				if err := rt.Out.Event(claimEvent(ci.ProjectID, "pending", pending)); err != nil {
					return err
				}
			} else {
				fmt.Fprintln(rt.Out.Stderr(), output.SanitizeLine(claimInstructions(pending)))
			}
			if noWait {
				rt.Out.Hint("Wait for it later:  rc auth claim --wait")
				return nil
			}

			rt.Out.Info("Waiting for the claim...")
			status, err := waitForClaim(cmd.Context(), rt.agentAuth(), ci.ClaimToken, pending)
			if err != nil {
				return err
			}
			if status == api.ClaimExpired {
				ci.PendingClaim = nil
				_ = config.Save(rt.Globals.Profile, rt.Config)
				if rt.Out.IsJSON() {
					if err := rt.Out.Event(map[string]any{"status": "expired", "project_id": ci.ProjectID, "next": "rc auth claim"}); err != nil {
						return err
					}
					return &SilentExitError{Code: 1}
				}
				return WithHint(errors.New("the claim code expired before the project was claimed"), "Start a new one:  rc auth claim")
			}

			ci.MarkClaimed()
			rt.client = nil
			if err := config.Save(rt.Globals.Profile, rt.Config); err != nil {
				return err
			}
			if rt.Out.IsJSON() {
				return rt.Out.Event(claimEvent(ci.ProjectID, config.ClaimStatusClaimed, nil))
			}
			rt.Out.Success(fmt.Sprintf("Project %s was claimed.", ci.ProjectID))
			rt.Out.Notice(
				"Your access to this project has ended.",
				"The owner can give you a secret API key to keep working.",
			)
			rt.Out.Hint("With a key:  rc auth login --api-key <key>")
			return nil
		},
	}
	cmd.Flags().StringVar(&email, "email", "", "your human's email address, to prefill the claim page")
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "print the link and code, then exit without waiting")
	cmd.Flags().BoolVar(&wait, "wait", false, "wait for a claim already started with --no-wait instead of starting a new one")
	return cmd
}

// claimInstructions is the line a human acts on. The code stays unspaced so
// it can be copied as one token.
func claimInstructions(p *config.PendingClaim) string {
	return fmt.Sprintf("Open %s and enter %s (valid %s; if it expires, run `rc auth claim` again for a new code).",
		p.VerificationURIComplete, p.UserCode, untilText(p.ExpiresAt))
}

func claimEvent(projectID, status string, pending *config.PendingClaim) map[string]any {
	out := map[string]any{"status": status, "project_id": projectID}
	if pending != nil {
		out["user_code"] = pending.UserCode
		out["verification_uri_complete"] = pending.VerificationURIComplete
		out["expires_at"] = pending.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return out
}

// waitForClaim polls at the server's interval, adding slowDownStep on each
// slow_down, until the project is claimed or the code expires.
func waitForClaim(ctx context.Context, svc *api.AgentAuthService, claimToken string, pending *config.PendingClaim) (api.ClaimPollStatus, error) {
	interval := time.Duration(pending.IntervalSeconds) * time.Second
	if interval <= 0 {
		interval = defaultClaimInterval
	}
	for {
		if time.Now().After(pending.ExpiresAt) {
			return api.ClaimExpired, nil
		}
		if err := claimPollSleep(ctx, interval); err != nil {
			return "", err
		}
		status, err := svc.PollClaim(ctx, claimToken)
		if err != nil {
			return "", fmt.Errorf("checking the claim: %w", err)
		}
		switch status {
		case api.ClaimPending:
		case api.ClaimSlowDown:
			interval += slowDownStep
		default:
			return status, nil
		}
	}
}

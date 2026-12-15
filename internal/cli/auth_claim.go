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
		Short: "Hand a project started with `rc projects create --claimable` to a human",
		Long: `Starts a claim for the unclaimed project in this profile and prints a link
and a code. Your human opens the link, signs in or creates an account, and
enters the code; the project then moves to their account.

By default the command waits until the project is claimed or the code expires.
With --no-wait it prints the link and code and exits; run it again with
--wait to resume waiting for the same code.

After the claim this profile's access ends. To keep working, the owner can give
you a secret API key (` + "`rc auth login --api-key <key>`" + `).`,
		Example: `  rc auth claim
  rc auth claim --email dev@example.com
  rc auth claim --no-wait --json
  rc auth claim --wait`,
		Annotations: map[string]string{annotationSurface: surfaceExperimental},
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

			instructions := fmt.Sprintf("Open %s and enter %s (valid %s).",
				pending.VerificationURIComplete, userCodeText(pending.UserCode), untilText(pending.ExpiresAt))

			if noWait {
				if rt.Out.IsJSON() {
					return rt.Out.Render(claimResult(ci.ProjectID, "pending", pending))
				}
				writeClaimInstructions(rt, instructions)
				rt.Out.Hint("Wait for it later:  rc auth claim --wait")
				return nil
			}

			// The human needs the link while this waits, so it goes to stderr in
			// every mode, --json included; stdout gets only the final result.
			writeClaimInstructions(rt, instructions)
			rt.Out.Info("Waiting for the claim...")
			status, err := waitForClaim(cmd.Context(), rt.agentAuth(), ci.ClaimToken, pending)
			if err != nil {
				return err
			}
			if status == api.ClaimExpired {
				ci.PendingClaim = nil
				_ = config.Save(rt.Globals.Profile, rt.Config)
				return WithHint(errors.New("the claim code expired before the project was claimed"), "Start a new one:  rc auth claim")
			}

			ci.MarkClaimed()
			rt.client = nil
			if err := config.Save(rt.Globals.Profile, rt.Config); err != nil {
				return err
			}
			if rt.Out.IsJSON() {
				return rt.Out.Render(claimResult(ci.ProjectID, config.ClaimStatusClaimed, nil))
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

func writeClaimInstructions(rt *Runtime, line string) {
	fmt.Fprintln(rt.Out.Stderr(), output.SanitizeLine(line))
}

func claimResult(projectID, status string, pending *config.PendingClaim) map[string]any {
	out := map[string]any{"project_id": projectID, "status": status}
	if pending != nil {
		out["verification_uri_complete"] = pending.VerificationURIComplete
		out["user_code"] = pending.UserCode
		out["expires_at"] = pending.ExpiresAt.UTC().Format(time.RFC3339)
		out["expires_in"] = int(time.Until(pending.ExpiresAt).Seconds())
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

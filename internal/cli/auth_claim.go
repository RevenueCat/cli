package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/config"
)

const (
	defaultClaimInterval = 5 * time.Second
	slowDownStep         = 5 * time.Second
)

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

With --json, each state change is one {data, schema_version} envelope on its
own line, so you can relay the link and code while it waits:
  {"data":{"status":"pending","project_id":"...","project_expires_at":"...","user_code":"...","verification_uri_complete":"...","expires_at":"...","next":"rc auth claim --wait"},"schema_version":1}
  {"data":{"status":"claimed","project_id":"...","next":"rc auth login --oauth"},"schema_version":1}
  {"data":{"status":"expired","project_id":"...","next":"rc auth claim"},"schema_version":1}  (exit 1)

After the claim this profile's access ends. To keep working on the project,
run ` + "`rc auth login --oauth`" + ` (your human approves in the browser); the claimed
project stays active in this profile.`,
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
			ci := rt.Config.Claimable
			if ci == nil {
				if id := rt.Config.ClaimedProjectID; id != "" {
					return errClaimedNoCredential(id)
				}
				return WithHint(errors.New("this profile has no unclaimed project"), "Start one:  rc projects create --claimable --name <name>")
			}

			if wait {
				if p := ci.PendingClaim; p == nil || time.Now().After(p.ExpiresAt) {
					return WithHint(errors.New("no claim code is waiting"), "Start one:  rc auth claim")
				}
			} else {
				attempt, err := rt.oauthService().StartClaim(cmd.Context(), ci.ClaimToken, email)
				if err != nil {
					return fmt.Errorf("could not start the claim: %w", err)
				}
				ci.PendingClaim = &config.PendingClaim{
					UserCode:                attempt.UserCode,
					VerificationURIComplete: attempt.VerificationURIComplete,
					ExpiresAt:               time.Now().Add(time.Duration(attempt.ExpiresIn) * time.Second),
					IntervalSeconds:         attempt.Interval,
				}
				if err := config.Save(rt.Globals.Profile, rt.Config); err != nil {
					return err
				}
			}
			report, _ := currentClaim(rt.Config)
			if err := reportClaim(rt, report); err != nil {
				return err
			}
			if noWait {
				rt.Out.Hint("Wait for it later:  rc auth claim --wait")
				return nil
			}

			rt.Out.Info("Waiting for the claim...")
			status, err := waitForClaim(cmd.Context(), rt.oauthService(), ci.ClaimToken, ci.PendingClaim)
			if err != nil {
				return err
			}
			if status == api.ClaimExpired {
				ci.PendingClaim = nil
				_ = config.Save(rt.Globals.Profile, rt.Config)
				if err := reportClaim(rt, claimReport{Status: claimExpired, ProjectID: ci.ProjectID, Next: "rc auth claim"}); err != nil {
					return err
				}
				return &SilentExitError{Code: 1}
			}
			if err := rt.markClaimed(); err != nil {
				return err
			}
			report, _ = currentClaim(rt.Config)
			return reportClaim(rt, report)
		},
	}
	cmd.Flags().StringVar(&email, "email", "", "your human's email address, to prefill the claim page")
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "print the link and code, then exit without waiting")
	cmd.Flags().BoolVar(&wait, "wait", false, "wait for a claim already started with --no-wait instead of starting a new one")
	return cmd
}

// reportClaim writes one claim state: under --json a one-line envelope
// (Renderer.Event), so an agent can relay the link and code while this waits;
// otherwise the lines a human reads.
func reportClaim(rt *Runtime, r claimReport) error {
	if rt.Out.IsJSON() {
		return rt.Out.Event(r)
	}
	writeClaim(rt, r)
	return nil
}

// sleepKey lets tests run the claim wait without real delays: a sleepFunc in
// the context passed to Execute replaces the timer.
type sleepKey struct{}

// sleepFunc waits for d, or returns early with ctx's error.
type sleepFunc func(ctx context.Context, d time.Duration) error

func pollSleep(ctx context.Context, d time.Duration) error {
	if sleep, ok := ctx.Value(sleepKey{}).(sleepFunc); ok {
		return sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// waitForClaim polls at the server's interval, adding slowDownStep on each
// slow_down, until the project is claimed or the code expires.
func waitForClaim(ctx context.Context, svc *api.OAuthService, claimToken string, pending *config.PendingClaim) (api.ClaimPollStatus, error) {
	interval := time.Duration(pending.IntervalSeconds) * time.Second
	if interval <= 0 {
		interval = defaultClaimInterval
	}
	for {
		if time.Now().After(pending.ExpiresAt) {
			return api.ClaimExpired, nil
		}
		if err := pollSleep(ctx, interval); err != nil {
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

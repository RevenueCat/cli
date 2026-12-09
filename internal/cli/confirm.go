package cli

import (
	"fmt"
	"testing"

	"github.com/revenuecat/cli/internal/tui"
)

// Every command that reaches confirmOrAbort carries the requires_confirmation
// annotation, so `rc schema` and `rc commands --json` tell agents up front to
// get human approval and re-run with --yes. TestConfirmationAnnotationMatchesInventory
// keeps the annotated set equal to the consent inventory.
const (
	annotationRequiresConfirmation       = "requires_confirmation"
	annotationRequiresConfirmationReason = "requires_confirmation_reason"
)

// requiresConfirmation annotates a command that always asks before acting.
func requiresConfirmation() map[string]string {
	return map[string]string{annotationRequiresConfirmation: "true"}
}

// requiresConfirmationWhen annotates a command whose gate only fires in some
// cases; reason says when, so the static field can read as "may ask".
func requiresConfirmationWhen(reason string) map[string]string {
	return map[string]string{
		annotationRequiresConfirmation:       "true",
		annotationRequiresConfirmationReason: reason,
	}
}

// confirmOrAbort is the one way a command asks consent before acting. It owns
// the full contract in one place — --yes skips it, --no-input without --yes
// fails it, declining aborts with a uniform error — so no command can
// reimplement consent slightly differently. The design-boundaries test keeps
// rt.Globals.AssumeYes out of command files to enforce this.
func confirmOrAbort(rt *Runtime, msg string, declineDetail ...string) error {
	// Under go test only, fail any command that reaches the gate without the
	// annotation, so a new gate can't ship invisible to `rc schema`. Checked
	// before --yes so happy-path tests catch it too. Group dispatch
	// (paywalls.go, setup.go) runs a subcommand's RunE with the group as cmd;
	// no test reaches a gate that way today.
	if testing.Testing() && rt.cmd != nil && rt.cmd.Annotations[annotationRequiresConfirmation] != "true" {
		return fmt.Errorf("%s reaches confirmOrAbort but lacks the requires_confirmation annotation", rt.cmd.CommandPath())
	}
	if rt.Globals.AssumeYes {
		return nil
	}
	ok, err := tui.Confirm(!rt.CanPrompt(), msg)
	if err != nil {
		return err
	}
	if !ok {
		if len(declineDetail) > 0 && declineDetail[0] != "" {
			rt.Out.Hint(declineDetail[0])
		}
		return fmt.Errorf("aborted")
	}
	return nil
}

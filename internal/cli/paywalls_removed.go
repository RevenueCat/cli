package cli

import (
	"errors"

	"github.com/spf13/cobra"
)

// newRemovedPaywallsCmd answers old callers of rc paywalls with where to go,
// whatever subcommand and flags they pass.
func newRemovedPaywallsCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "paywalls",
		Aliases: []string{"paywall"},
		Short:   "Removed: use rc flows",
		Hidden:  true,
		// help_only keeps it out of the listed capabilities.
		Annotations:        map[string]string{"removed": "true", "help_only": "true"},
		Args:               cobra.ArbitraryArgs,
		FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
		RunE: func(*cobra.Command, []string) error {
			return WithHint(usageError{errors.New("rc paywalls was removed")}, "Use rc flows instead: rc flows --help")
		},
	}
}

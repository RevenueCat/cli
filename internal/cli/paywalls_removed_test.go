package cli_test

import (
	"strings"
	"testing"
)

func TestRemovedPaywallsCommandPointsToFlows(t *testing.T) {
	for _, args := range [][]string{
		{"paywalls"},
		{"paywalls", "list"},
		{"paywall", "list"},
		{"paywalls", "create", "--offering", "ofrng1", "--json"},
	} {
		_, _, err := runCmd(t, args...)
		if err == nil || !strings.Contains(err.Error(), "rc paywalls was removed") {
			t.Errorf("rc %s error = %v", strings.Join(args, " "), err)
		}
	}
}

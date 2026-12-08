package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
)

func TestSubcommandHelp_CollapsesGlobalFlags(t *testing.T) {
	out, _, err := runCmd(t, "products", "--help", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Available Commands:", "prices",
		"Global flags: ", "--api-key", "--json",
		"Run `rc --help` for what each global flag does.",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("subcommand help missing %q:\n%s", want, out)
		}
	}
	// collapsed subcommands don't repeat the full global-flag descriptions
	for _, unwanted := range []string{"RevenueCat API key", "emit machine-readable JSON output"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("subcommand help should not repeat global-flag descriptions, found %q:\n%s", unwanted, out)
		}
	}
}

func TestNestedSubcommandHelp_KeepsMidLevelInheritedFlags(t *testing.T) {
	root := cli.NewRootCmd("test")
	prices, _, err := root.Find([]string{"products", "prices"})
	if err != nil {
		t.Fatal(err)
	}
	prices.PersistentFlags().String("storefront", "", "price storefront")
	var stdout bytes.Buffer
	root.SetOut(&stdout)
	root.SetArgs([]string{"products", "prices", "set", "--help", "--no-color"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	out := stdout.String()
	if !strings.Contains(out, "--storefront") || !strings.Contains(out, "price storefront") {
		t.Fatalf("nested help dropped the mid-level inherited flag description:\n%s", out)
	}
	if !strings.Contains(out, "Inherited flags:") {
		t.Fatalf("mid-level inherited flags need a header, not an unlabeled block:\n%s", out)
	}
	// Root globals are still collapsed.
	if !strings.Contains(out, "Global flags: ") {
		t.Fatalf("nested help missing the global-flags summary:\n%s", out)
	}
}

func TestRootHelp_KeepsFullGlobalFlagDescriptions(t *testing.T) {
	out, _, err := runCmd(t, "--help", "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	// At the root these flags are local, so their full descriptions stay.
	for _, want := range []string{"--api-key string", "RevenueCat API key", "emit machine-readable JSON output"} {
		if !strings.Contains(out, want) {
			t.Fatalf("root help missing %q:\n%s", want, out)
		}
	}
	// Root commands render in labeled groups, not one flat "Available Commands" list.
	for _, want := range []string{"Get started", "Manage customers & revenue", "Advanced"} {
		if !strings.Contains(out, want) {
			t.Fatalf("root help missing command group %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Available Commands:") {
		t.Fatalf("root help should use groups, not a flat Available Commands list:\n%s", out)
	}
}

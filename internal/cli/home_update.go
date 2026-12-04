package cli

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/revenuecat/cli/internal/update"
)

func maybeShowHomeUpdate(rt *Runtime) {
	if rt.Globals.Quiet || !rt.CanPrompt() || !term.IsTerminal(int(os.Stderr.Fd())) {
		return
	}
	installed := update.StableVersion(rt.Globals.Version)
	if installed == "" {
		return
	}
	check, err := update.Open()
	if err != nil {
		return
	}
	if available := check.Available(installed); available != "" {
		writeHomeUpdate(rt, check.Install, installed, available)
	}
}

func writeHomeUpdate(rt *Runtime, install update.Install, installed, available string) {
	from := strings.TrimPrefix(installed, "v")
	to := strings.TrimPrefix(available, "v")
	rt.Out.Blank()
	rt.Out.Lead(fmt.Sprintf("Update available · %s → %s", from, to))
	rt.Out.LinkLine(update.ReleaseNotes(available))
	if command := install.UpgradeCommand(); command != "" {
		rt.Out.Hint("Run " + command)
	}

	invocation := "rc"
	if install == update.NPX || install == update.NPMLocal {
		invocation = "npx @revenuecat/cli"
	}
	rt.Out.Hint("Skip this version with " + invocation + " --skip-update " + to)
}

func skipHomeUpdate(rt *Runtime, version string) error {
	version = update.StableVersion(version)
	if version == "" {
		return usageError{fmt.Errorf("--skip-update requires a release version, for example 1.2.3")}
	}
	check, err := update.Open()
	if err != nil {
		return err
	}
	if err := check.Skip(version); err != nil {
		return err
	}
	if rt.Globals.JSON {
		return rt.Out.RenderJSON(map[string]string{"skipped_version": version})
	}
	rt.Out.Success("Skipped the update notice for " + strings.TrimPrefix(version, "v"))
	return nil
}

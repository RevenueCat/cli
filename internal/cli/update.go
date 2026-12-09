package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/update"
)

const noUpdateNotifierEnv = "RC_NO_UPDATE_NOTIFIER"

type updateStatus struct {
	InstalledVersion string         `json:"installed_version"`
	LatestVersion    string         `json:"latest_version"`
	InstallChannel   update.Install `json:"install_channel"`
	UpdateAvailable  bool           `json:"update_available"`
	CanUpdate        bool           `json:"can_update"`
	ReleaseNotesURL  string         `json:"release_notes_url"`
	Updated          bool           `json:"updated"`
	Hint             string         `json:"hint,omitempty"`
}

func cliUpdateStatus(install update.Install, installed, latest string) updateStatus {
	status := updateStatus{
		InstalledVersion: installed,
		LatestVersion:    latest,
		InstallChannel:   install,
		UpdateAvailable:  update.Newer(latest, installed),
		CanUpdate:        install.UpgradeCommand(latest) != "",
		ReleaseNotesURL:  update.ReleaseNotes(latest),
	}
	if status.UpdateAvailable {
		status.Hint = updateHint(install, latest)
	}
	return status
}

func newUpdateCmd() *cobra.Command {
	var checkOnly bool
	cmd := &cobra.Command{
		Use:         "update",
		Annotations: requiresConfirmationWhen("Only when an update is available and --check isn't set."),
		Short:       "Check for or install an rc update",
		Example: `  rc update --check --json
  rc update --yes --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			installed := update.StableVersion(rt.Globals.Version)
			if installed == "" {
				return errors.New("build has no release version to check")
			}
			checker, err := update.Open()
			if err != nil {
				return err
			}
			latest, err := resolveUpdateTarget(cmd.Context(), checker)
			if err != nil {
				return fmt.Errorf("check for an rc update: %w", err)
			}
			status := cliUpdateStatus(checker.Install, installed, latest)
			if !status.UpdateAvailable || checkOnly {
				return renderUpdateStatus(rt, status)
			}
			if !status.CanUpdate {
				return WithHint(errors.New("this installation requires a manual update"), status.Hint)
			}
			writeHomeUpdate(rt, status)
			if err := confirmOrAbort(rt, "Update rc now?"); err != nil {
				return err
			}
			return applyCLIUpdate(rt, checker, status)
		},
	}
	cmd.Flags().BoolVar(&checkOnly, "check", false, "check for an update")
	return cmd
}

func resolveUpdateTarget(ctx context.Context, checker update.Checker) (string, error) {
	if runtime.GOOS == "windows" && os.Getenv(update.WindowsExecutableEnv) != "" {
		version := update.StableVersion(os.Getenv(update.WindowsVersionEnv))
		if version == "" {
			return "", errors.New("missing approved Windows update version")
		}
		return version, nil
	}
	return checker.Latest(ctx)
}

func maybeHintAgentUpdate(rt *Runtime) {
	path := rt.Globals.CommandPath
	if updateNotifierDisabled(rt) || rt.CanPrompt() || path == "" || path == "update" ||
		path == "help" || path == "completion" || strings.HasPrefix(path, "completion.") ||
		strings.HasPrefix(path, "__complete") {
		return
	}
	installed := update.StableVersion(rt.Globals.Version)
	if installed == "" {
		return
	}
	checker, err := update.Open()
	if err != nil {
		return
	}
	latest := checker.Available(installed)
	checker.RefreshInBackground()
	if latest == "" {
		return
	}
	hint := updateHint(checker.Install, latest)
	if rt.Globals.JSON {
		rt.Out.SetUpdateAdvisory(&output.UpdateAdvisory{
			InstalledVersion: installed,
			LatestVersion:    latest,
			ReleaseNotesURL:  update.ReleaseNotes(latest),
			Hint:             hint,
		})
		return
	}
	rt.Out.Hint(fmt.Sprintf("Update available · %s → %s. %s", displayVersion(installed), displayVersion(latest), hint))
}

func updateHint(install update.Install, latest string) string {
	switch install {
	case update.NPMGlobal, update.Homebrew:
		return "Run rc update --yes --json to update."
	case update.ProjectPackage:
		return "Update @revenuecat/cli to " + displayVersion(latest) + " with your project's package manager."
	case update.NPX:
		return "Use npx --yes @revenuecat/cli@" + displayVersion(latest) + " for the next command."
	default:
		return "Download the newer version from " + update.ReleaseNotes(latest)
	}
}

func maybeShowHomeUpdate(rt *Runtime) error {
	if updateNotifierDisabled(rt) || !rt.CanPrompt() || !term.IsTerminal(int(os.Stderr.Fd())) {
		return nil
	}
	installed := update.StableVersion(rt.Globals.Version)
	if installed == "" {
		return nil
	}
	check, err := update.Open()
	if err != nil {
		return nil
	}
	status := cliUpdateStatus(check.Install, installed, check.Available(installed))
	if !status.UpdateAvailable {
		check.RefreshInBackground()
		return nil
	}
	writeHomeUpdate(rt, status)
	if !status.CanUpdate || os.Getenv("TERM") == "dumb" {
		check.RefreshInBackground()
		return nil
	}
	choice, err := decide(rt, "Update rc?", nil, []Choice[string]{
		{Value: "update", Label: "Update now", Flag: "rc update --yes"},
		{Value: "skip", Label: "Skip for now", Flag: "--no-input"},
	})
	if errors.Is(err, huh.ErrUserAborted) {
		check.RefreshInBackground()
		return nil
	}
	if err != nil || choice != "update" {
		check.RefreshInBackground()
		return err
	}
	return applyCLIUpdate(rt, check, status)
}

func updateNotifierDisabled(rt *Runtime) bool {
	return rt.Globals.Quiet || os.Getenv(noUpdateNotifierEnv) == "1"
}

func writeHomeUpdate(rt *Runtime, status updateStatus) {
	rt.Out.Blank()
	rt.Out.Lead(fmt.Sprintf("Update available · %s → %s", displayVersion(status.InstalledVersion), displayVersion(status.LatestVersion)))
	rt.Out.LinkLine(status.ReleaseNotesURL)
	if command := status.InstallChannel.UpgradeCommand(status.LatestVersion); command != "" {
		rt.Out.Hint("Update with " + command)
	} else if status.InstallChannel != update.Standalone {
		rt.Out.Hint(status.Hint)
	}
}

func applyCLIUpdate(rt *Runtime, checker update.Checker, status updateStatus) error {
	command := status.InstallChannel.UpgradeCommand(status.LatestVersion)
	if deferred, err := deferWindowsUpdate(rt, status.LatestVersion); deferred || err != nil {
		return WithHint(err, command)
	}
	rt.Out.Info("Updating rc…")
	var logs io.Writer
	if !rt.Globals.JSON && !rt.Globals.Quiet {
		logs = rt.Out.Stderr()
	}
	result, err := checker.Upgrade(rt.Ctx, status.LatestVersion, logs)
	if err != nil {
		return WithHint(err, command)
	}
	if result.Updated && !update.Newer(result.Version, status.InstalledVersion) {
		return WithHint(fmt.Errorf("rc is still on version %s", displayVersion(result.Version)), command)
	}
	status = cliUpdateStatus(status.InstallChannel, result.Version, status.LatestVersion)
	status.Updated = result.Updated
	return renderUpdateStatus(rt, status)
}

func renderUpdateStatus(rt *Runtime, status updateStatus) error {
	switch {
	case rt.Globals.JSON:
		return rt.Out.RenderJSON(status)
	case status.Updated:
		rt.Out.Success("Updated rc to " + displayVersion(status.InstalledVersion))
	case status.UpdateAvailable:
		writeHomeUpdate(rt, status)
	default:
		rt.Out.Success("rc " + displayVersion(status.InstalledVersion) + " is up to date")
	}
	return nil
}

func displayVersion(version string) string { return strings.TrimPrefix(version, "v") }

func deferWindowsUpdate(rt *Runtime, version string) (bool, error) {
	if runtime.GOOS != "windows" || os.Getenv(update.WindowsExecutableEnv) != "" {
		return false, nil
	}
	request := os.Getenv(update.WindowsRequestEnv)
	if request == "" {
		return false, errors.New("run rc through the npm launcher to update on Windows")
	}
	args := []string{"update", "--yes", "--no-input"}
	if rt.Globals.JSON {
		args = append(args, "--json", "--format="+rt.Globals.Format)
	}
	if rt.Globals.Quiet {
		args = append(args, "--quiet")
	}
	if rt.Globals.NoColor {
		args = append(args, "--no-color")
	}
	if rt.Globals.Profile != "" {
		args = append(args, "--profile="+rt.Globals.Profile)
	}
	if rt.Globals.ProjectID != "" {
		args = append(args, "--project-id="+rt.Globals.ProjectID)
	}
	f, err := os.OpenFile(request, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, err
	}
	requestData := struct {
		Args    []string `json:"args"`
		Version string   `json:"version"`
	}{Args: args, Version: version}
	if err := json.NewEncoder(f).Encode(requestData); err != nil {
		_ = f.Close()
		_ = os.Remove(request)
		return false, err
	}
	return true, f.Close()
}

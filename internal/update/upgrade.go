package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type UpgradeResult struct {
	Version string
	Updated bool
}

func (c Checker) Upgrade(ctx context.Context, version string, logs io.Writer) (UpgradeResult, error) {
	args := c.Install.upgradeArgs(version)
	if len(args) == 0 {
		return UpgradeResult{}, errors.New("this installation can't be updated through a package manager")
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return UpgradeResult{}, err
	}
	lock, err := os.OpenFile(filepath.Join(c.dir, "upgrade.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return UpgradeResult{}, err
	}
	defer lock.Close()
	if !tryLock(lock) {
		return UpgradeResult{}, errors.New("an rc update is already running")
	}

	executable, err := filepath.EvalSymlinks(c.installPath)
	if err != nil {
		return UpgradeResult{}, err
	}
	manager := args[0]
	if c.Install == Homebrew {
		brew := filepath.Join(filepath.Dir(executable), "..", "..", "..", "..", "bin", "brew")
		if info, err := os.Stat(brew); err == nil && info.Mode().IsRegular() {
			manager = brew
		}
	}
	cmd := exec.CommandContext(ctx, manager, args[1:]...)
	var launcher string
	var installed string
	if c.Install == NPMGlobal {
		modules := npmModulesDir(executable)
		prefix := globalNPMPrefix(modules)
		if prefix == "" {
			return UpgradeResult{}, errors.New("could not verify the global npm installation")
		}
		cmd.Env = append(os.Environ(), "npm_config_prefix="+prefix)
		launcher = npmLauncher(modules)
		// The installed version may have changed while the picker was open.
		installed, err = commandVersion(exec.CommandContext(ctx, "node", launcher, "--version"))
		if err != nil {
			return UpgradeResult{}, fmt.Errorf("check the installed npm version: %w", err)
		}
		if !Newer(version, installed) {
			return UpgradeResult{Version: installed}, nil
		}
	}
	if c.Install == Homebrew {
		if err := runPackageManager(exec.CommandContext(ctx, cmd.Path, "update"), logs); err != nil {
			return UpgradeResult{}, fmt.Errorf("refresh Homebrew metadata: %w", err)
		}
	}
	if err := runPackageManager(cmd, logs); err != nil {
		return UpgradeResult{}, err
	}

	if c.Install == Homebrew {
		prefix, err := exec.CommandContext(ctx, cmd.Path, "--prefix", "revenuecat/tap/rc").Output()
		if err != nil {
			return UpgradeResult{}, fmt.Errorf("find the updated Homebrew installation: %w", err)
		}
		executable := filepath.Join(strings.TrimSpace(string(prefix)), "bin", "rc")
		actual, err := commandVersion(exec.CommandContext(ctx, executable, "--version"))
		return UpgradeResult{Version: actual, Updated: err == nil}, err
	}
	// npm can move a platform binary between nested and hoisted dependencies.
	actual, err := commandVersion(exec.CommandContext(ctx, "node", launcher, "--version"))
	if err != nil {
		return UpgradeResult{}, err
	}
	if !Newer(actual, installed) {
		return UpgradeResult{}, fmt.Errorf("rc is still on version %s", strings.TrimPrefix(actual, "v"))
	}
	return UpgradeResult{Version: actual, Updated: true}, nil
}

func runPackageManager(cmd *exec.Cmd, logs io.Writer) error {
	var err error
	if logs == nil {
		_, err = cmd.Output()
	} else {
		cmd.Stdout, cmd.Stderr = logs, logs
		err = cmd.Run()
	}
	if err != nil {
		return commandError(cmd, err)
	}
	return nil
}

func commandVersion(cmd *exec.Cmd) (string, error) {
	out, err := cmd.Output()
	if err != nil {
		return "", commandError(cmd, err)
	}
	fields := strings.Fields(string(out))
	if len(fields) > 0 {
		if version := StableVersion(fields[len(fields)-1]); version != "" {
			return version, nil
		}
	}
	return "", errors.New("could not read the installed rc version after updating")
}

func commandError(cmd *exec.Cmd, err error) error {
	var exited *exec.ExitError
	if errors.As(err, &exited) {
		if detail := strings.TrimSpace(string(exited.Stderr)); detail != "" {
			return fmt.Errorf("%s: %w: %s", filepath.Base(cmd.Path), err, detail)
		}
	}
	return fmt.Errorf("run %s: %w", filepath.Base(cmd.Path), err)
}

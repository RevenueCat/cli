package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func (c Checker) Upgrade(ctx context.Context, version string, logs io.Writer) (string, error) {
	args := c.Install.upgradeArgs(version)
	if len(args) == 0 {
		return "", errors.New("this installation can't be updated through a package manager")
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return "", err
	}
	lock, err := os.OpenFile(filepath.Join(c.dir, "upgrade.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if !tryLock(lock) {
		return "", errors.New("an rc update is already running")
	}

	executable, err := filepath.EvalSymlinks(c.installPath)
	if err != nil {
		return "", err
	}
	manager := args[0]
	if c.Install == Homebrew {
		brew := filepath.Join(filepath.Dir(executable), "..", "..", "..", "..", "bin", "brew")
		if info, err := os.Stat(brew); err == nil && info.Mode().IsRegular() {
			manager = brew
		}
	}
	cmd := exec.CommandContext(ctx, manager, args[1:]...)
	modulesDir := npmModulesDir(executable)
	pkgRoot := filepath.Dir(modulesDir)
	switch c.Install {
	case NPMGlobal:
		prefix := pkgRoot
		if runtime.GOOS != "windows" {
			prefix = filepath.Dir(prefix)
		}
		cmd.Env = append(os.Environ(), "npm_config_prefix="+prefix)
	case NPMLocal:
		cmd.Dir = pkgRoot
		cmd.Env = append(os.Environ(), "npm_config_global=false")
	}

	if c.Install == NPX {
		return commandVersion(cmd, logs)
	}
	if logs != nil {
		cmd.Stdout, cmd.Stderr = logs, logs
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("run %s: %w", args[0], err)
		}
	} else if _, err := cmd.Output(); err != nil {
		return "", commandError(cmd, err)
	}

	if c.Install == Homebrew {
		prefix, err := exec.CommandContext(ctx, cmd.Path, "--prefix", "revenuecat/tap/rc").Output()
		if err != nil {
			return "", fmt.Errorf("find the updated Homebrew installation: %w", err)
		}
		executable := filepath.Join(strings.TrimSpace(string(prefix)), "bin", "rc")
		return commandVersion(exec.CommandContext(ctx, executable, "--version"), nil)
	}
	// npm can move a platform binary between nested and hoisted dependencies.
	launcher := filepath.Join(modulesDir, "@revenuecat", "cli", "bin", "rc.js")
	return commandVersion(exec.CommandContext(ctx, "node", launcher, "--version"), nil)
}

func commandVersion(cmd *exec.Cmd, logs io.Writer) (string, error) {
	cmd.Stderr = logs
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

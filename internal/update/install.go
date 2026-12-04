package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Install string

const (
	Standalone Install = "github"
	Homebrew   Install = "homebrew"
	NPMGlobal  Install = "npm-global"
	NPMLocal   Install = "npm-local"
	NPX        Install = "npx"
)

func detectInstall(executable string) Install {
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	binDir := filepath.Dir(executable)
	if filepath.Base(binDir) != "bin" {
		return Standalone
	}

	pkgDir := filepath.Dir(binDir)
	scopeDir := filepath.Dir(pkgDir)
	modulesDir := filepath.Dir(scopeDir)
	if filepath.Base(scopeDir) == "@revenuecat" && filepath.Base(modulesDir) == "node_modules" &&
		strings.HasPrefix(filepath.Base(pkgDir), "cli-") {
		prefix := filepath.Dir(npmModulesDir(executable))
		switch {
		case filepath.Base(filepath.Dir(prefix)) == "_npx":
			return NPX
		case isGlobalNPM(prefix):
			return NPMGlobal
		default:
			return NPMLocal
		}
	}

	if filepath.Base(scopeDir) == "rc" && filepath.Base(modulesDir) == "Cellar" {
		// The receipt distinguishes the RevenueCat tap from other formulae named rc.
		var receipt struct {
			Source struct {
				Tap string `json:"tap"`
			} `json:"source"`
		}
		if b, err := os.ReadFile(filepath.Join(pkgDir, "INSTALL_RECEIPT.json")); err == nil &&
			json.Unmarshal(b, &receipt) == nil && strings.EqualFold(receipt.Source.Tap, "revenuecat/tap") {
			return Homebrew
		}
	}
	return Standalone
}

func npmModulesDir(executable string) string {
	binDir := filepath.Dir(executable)
	scopeDir := filepath.Dir(filepath.Dir(binDir))
	modules := filepath.Dir(scopeDir)
	launcher := filepath.Dir(modules)
	outerScope := filepath.Dir(launcher)
	outerModules := filepath.Dir(outerScope)
	if filepath.Base(launcher) == "cli" && filepath.Base(outerScope) == "@revenuecat" &&
		filepath.Base(outerModules) == "node_modules" {
		return outerModules
	}
	return modules
}

func isGlobalNPM(prefix string) bool {
	if runtime.GOOS == "windows" {
		// npm puts its global shims next to node_modules on Windows.
		_, err := os.Stat(filepath.Join(prefix, "rc.cmd"))
		return err == nil
	}
	return filepath.Base(prefix) == "lib"
}

func (i Install) source() string {
	switch i {
	case NPMGlobal, NPMLocal, NPX:
		return "npm"
	default:
		return string(i)
	}
}

func (i Install) upgradeArgs(version string) []string {
	npmPackage := "@revenuecat/cli@" + strings.TrimPrefix(version, "v")
	switch i {
	case Homebrew:
		return []string{"brew", "upgrade", "revenuecat/tap/rc"}
	case NPMGlobal:
		return []string{"npm", "i", "-g", npmPackage}
	case NPMLocal:
		return []string{"npm", "i", npmPackage}
	case NPX:
		return []string{"npx", "--yes", npmPackage, "--version"}
	}
	return nil
}

func (i Install) UpgradeCommand(version string) string {
	return strings.Join(i.upgradeArgs(version), " ")
}

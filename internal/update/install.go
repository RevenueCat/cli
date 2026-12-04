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
	Standalone     Install = "github"
	Homebrew       Install = "homebrew"
	NPMGlobal      Install = "npm-global"
	ProjectPackage Install = "project-package"
	NPX            Install = "npx"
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
		modules := npmModulesDir(executable)
		switch {
		case filepath.Base(filepath.Dir(filepath.Dir(modules))) == "_npx":
			return NPX
		case globalNPMPrefix(modules) != "":
			return NPMGlobal
		default:
			return ProjectPackage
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

func npmLauncher(modules string) string {
	return filepath.Join(modules, "@revenuecat", "cli", "bin", "rc.js")
}

func globalNPMPrefix(modules string) string {
	root := filepath.Dir(modules)
	// A project can link a local CLI from a sibling bin directory.
	if _, err := os.Lstat(filepath.Join(root, "package.json")); !os.IsNotExist(err) {
		return ""
	}
	launcher, err := os.Stat(npmLauncher(modules))
	if err != nil || !launcher.Mode().IsRegular() {
		return ""
	}
	if runtime.GOOS == "windows" {
		// npm puts its global shims next to node_modules on Windows.
		for _, alias := range []string{"rc.cmd", "revenuecat.cmd"} {
			body, err := os.ReadFile(filepath.Join(root, alias))
			if err == nil && strings.Contains(strings.ToLower(string(body)), `%dp0%\node_modules\@revenuecat\cli\bin\rc.js"`) {
				return root
			}
		}
		return ""
	}
	if filepath.Base(root) != "lib" {
		return ""
	}
	prefix := filepath.Dir(root)
	for _, alias := range []string{"rc", "revenuecat"} {
		if shim, err := os.Stat(filepath.Join(prefix, "bin", alias)); err == nil && os.SameFile(shim, launcher) {
			return prefix
		}
	}
	return ""
}

func (i Install) source() string {
	switch i {
	case NPMGlobal, ProjectPackage, NPX:
		return "npm"
	default:
		return string(i)
	}
}

func (i Install) upgradeArgs(version string) []string {
	switch i {
	case Homebrew:
		return []string{"brew", "upgrade", "revenuecat/tap/rc"}
	case NPMGlobal:
		return []string{"npm", "i", "-g", "@revenuecat/cli@" + strings.TrimPrefix(version, "v")}
	}
	return nil
}

func (i Install) UpgradeCommand(version string) string {
	command := strings.Join(i.upgradeArgs(version), " ")
	if i == Homebrew {
		return "brew update && " + command
	}
	return command
}

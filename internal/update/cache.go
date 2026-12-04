package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"golang.org/x/mod/semver"

	"github.com/revenuecat/cli/internal/config"
)

const (
	WorkerArg            = "--internal-refresh-update-cache"
	WindowsRequestEnv    = "RC_INTERNAL_UPDATE_REQUEST"
	WindowsExecutableEnv = "RC_INTERNAL_UPDATE_EXECUTABLE"
	WindowsVersionEnv    = "RC_INTERNAL_UPDATE_VERSION"
	cacheTTL             = 24 * time.Hour
	retryDelay           = time.Hour
	checkTimeout         = 5 * time.Second
)

type Checker struct {
	Install     Install
	executable  string
	installPath string
	dir         string
}

func Open() (Checker, error) {
	executable, err := os.Executable()
	if err != nil {
		return Checker{}, err
	}
	dir, err := config.Dir()
	if err != nil {
		return Checker{}, err
	}
	installPath := executable
	if runtime.GOOS == "windows" {
		if original := os.Getenv(WindowsExecutableEnv); original != "" {
			installPath = original
		}
	}
	install := detectInstall(installPath)
	return Checker{Install: install, executable: executable, installPath: installPath, dir: filepath.Join(dir, "updates", install.source())}, nil
}

type cachedRelease struct {
	Version       string    `json:"version"`
	NextCheck     time.Time `json:"next_check"`
	RefreshFailed bool      `json:"refresh_failed,omitempty"`
}

func (r cachedRelease) checkDue(now time.Time) bool {
	return !r.NextCheck.After(now) || r.NextCheck.After(now.Add(cacheTTL))
}

func (c Checker) readCache() cachedRelease {
	body, err := os.ReadFile(filepath.Join(c.dir, "latest.json"))
	if err != nil {
		return cachedRelease{}
	}
	var release cachedRelease
	if json.Unmarshal(body, &release) != nil {
		return cachedRelease{}
	}
	if release.Version != "" && StableVersion(release.Version) != release.Version {
		return cachedRelease{}
	}
	return release
}

// Available uses the last successful lookup, including when a refresh fails.
func (c Checker) Available(installed string) string {
	release := c.readCache()
	if !Newer(release.Version, installed) {
		return ""
	}
	return release.Version
}

// The worker has its own lifetime so cold starts need not wait on the network.
func (c Checker) RefreshInBackground() {
	if !c.readCache().checkDue(time.Now()) {
		return
	}
	cmd := exec.Command(c.executable, WorkerArg)
	detach(cmd)
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

func Newer(version, installed string) bool {
	return semver.Compare(version, installed) > 0
}

// Latest uses a fresh successful result or performs an explicit lookup.
func (c Checker) Latest(ctx context.Context) (string, error) {
	return c.latest(ctx, http.DefaultClient, time.Now())
}

func (c Checker) latest(ctx context.Context, client *http.Client, now time.Time) (string, error) {
	if release := c.readCache(); !release.checkDue(now) && !release.RefreshFailed && release.Version != "" {
		return release.Version, nil
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	return latestVersion(ctx, client, c.Install)
}

func (c Checker) Refresh() {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return
	}
	lock, err := os.OpenFile(filepath.Join(c.dir, "refresh.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return
	}
	defer lock.Close()
	if !tryLock(lock) {
		return
	}
	c.refresh(http.DefaultClient, time.Now)
}

func (c Checker) refresh(client *http.Client, now func() time.Time) {
	release := c.readCache()
	if !release.checkDue(now()) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	version, err := latestVersion(ctx, client, c.Install)
	if err != nil {
		release.NextCheck = now().Add(retryDelay)
		release.RefreshFailed = true
	} else {
		release = cachedRelease{Version: version, NextCheck: now().Add(cacheTTL)}
	}
	body, err := json.Marshal(release)
	if err == nil {
		_ = writeFile(filepath.Join(c.dir, "latest.json"), body)
	}
}

func writeFile(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".update-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(body)
	closeErr := f.Close()
	if writeErr != nil {
		return fmt.Errorf("write update state: %w", writeErr)
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/mod/semver"

	"github.com/revenuecat/cli/internal/config"
)

const (
	WorkerArg    = "--internal-refresh-update-cache"
	cacheTTL     = 24 * time.Hour
	retryDelay   = time.Hour
	checkTimeout = 5 * time.Second
)

type Checker struct {
	Install    Install
	executable string
	dir        string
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
	install := detectInstall(executable)
	return Checker{Install: install, executable: executable, dir: filepath.Join(dir, "updates", install.source())}, nil
}

type cachedRelease struct {
	Version   string    `json:"version"`
	NextCheck time.Time `json:"next_check"`
}

func (r cachedRelease) fresh(now time.Time) bool {
	return r.NextCheck.After(now) && !r.NextCheck.After(now.Add(cacheTTL))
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
// The worker has its own lifetime so cold starts need not wait on the network.
func (c Checker) Available(installed string) string {
	release := c.readCache()
	if !release.fresh(time.Now()) {
		cmd := exec.Command(c.executable, WorkerArg)
		detach(cmd)
		if cmd.Start() == nil {
			_ = cmd.Process.Release()
		}
	}
	if semver.Compare(release.Version, installed) <= 0 {
		return ""
	}
	skipped, _ := os.ReadFile(filepath.Join(c.dir, "skipped"))
	if string(skipped) == release.Version {
		return ""
	}
	return release.Version
}

func (c Checker) Skip(version string) error {
	return writeFile(filepath.Join(c.dir, "skipped"), []byte(version))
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
	if release.fresh(now()) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	version, err := latestVersion(ctx, client, c.Install)
	if err != nil {
		release.NextCheck = now().Add(retryDelay)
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

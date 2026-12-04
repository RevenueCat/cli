package update

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDetectInstall(t *testing.T) {
	root := t.TempDir()
	platformPackage := filepath.Join("node_modules", "@revenuecat", "cli-darwin-arm64", "bin", "rc")
	globalRoot := filepath.Join(root, "npm", "lib")
	if runtime.GOOS == "windows" {
		globalRoot = root
		if err := os.WriteFile(filepath.Join(globalRoot, "rc.cmd"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keg := filepath.Join(root, "Cellar", "rc", "1.2.3")
	brewExe := filepath.Join(keg, "bin", "rc")
	if err := os.MkdirAll(filepath.Dir(brewExe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keg, "INSTALL_RECEIPT.json"), []byte(`{"source":{"tap":"RevenueCat/tap"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	executables := map[string]Install{
		filepath.Join(globalRoot, platformPackage):                           NPMGlobal,
		filepath.Join(root, "_npx", "hash", platformPackage):                 NPX,
		filepath.Join(root, "project", platformPackage):                      NPMLocal,
		filepath.Join(root, "bin", "rc"):                                     Standalone,
		filepath.Join(root, "Cellar", "rc", "2.0.0", "bin", "rc"):            Standalone,
		filepath.Join(root, "node_modules", "@other", "cli-rc", "bin", "rc"): Standalone,
		brewExe: Homebrew,
	}
	for exe, want := range executables {
		if got := detectInstall(exe); got != want {
			t.Errorf("detectInstall(%q) = %q, want %q", exe, got, want)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(brewExe, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, "revenuecat")
		if err := os.Symlink(brewExe, link); err != nil {
			t.Fatal(err)
		}
		if got := detectInstall(link); got != Homebrew {
			t.Errorf("Homebrew alias channel = %q", got)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestLatestVersionByInstall(t *testing.T) {
	cases := []struct {
		install Install
		url     string
		body    string
		want    string
	}{
		{NPMGlobal, "https://registry.npmjs.org/@revenuecat%2fcli/latest", `{"version":"1.10.0"}`, "v1.10.0"},
		{NPX, "https://registry.npmjs.org/@revenuecat%2fcli/latest", `{"version":"1.2.0-rc.1"}`, ""},
		{Homebrew, "https://raw.githubusercontent.com/RevenueCat/homebrew-tap/main/rc.rb", "class Rc < Formula\n  version \"1.3.0\"\nend\n", "v1.3.0"},
		{Standalone, "https://api.github.com/repos/RevenueCat/cli/releases/latest", `{"tag_name":"v1.5.0"}`, "v1.5.0"},
	}
	for _, tc := range cases {
		t.Run(string(tc.install), func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet || req.URL.String() != tc.url {
					t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			got, err := latestVersion(context.Background(), client, tc.install)
			if got != tc.want || (err == nil) != (tc.want != "") {
				t.Errorf("latestVersion() = %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestCachedReleaseAndSkip(t *testing.T) {
	check := Checker{Install: NPMGlobal, dir: t.TempDir()}
	now := time.Now()
	count := 0
	response := `{"version":"1.10.0"}`
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		count++
		if response == "" {
			return nil, errors.New("offline")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	refresh := func() { check.refresh(client, func() time.Time { return now }) }
	refresh()
	refresh()
	if cached := check.readCache(); count != 1 || !cached.NextCheck.Equal(now.Add(cacheTTL)) {
		t.Fatalf("successful lookups = %d, cache = %+v", count, cached)
	}
	if got := check.Available("v1.9.0"); got != "v1.10.0" {
		t.Fatalf("available version = %q", got)
	}
	if got := check.Available("v1.10.0"); got != "" {
		t.Fatalf("up-to-date install saw %q", got)
	}

	now = now.Add(cacheTTL)
	response = ""
	refresh()
	refresh()
	cached := check.readCache()
	if count != 2 || !cached.NextCheck.Equal(now.Add(retryDelay)) || cached.Version != "v1.10.0" {
		t.Fatalf("lookups after failure = %d, cache = %+v", count, cached)
	}
	// Use real-time timestamps for the home screen's local reads.
	cacheLatest := func(version string) {
		t.Helper()
		body, err := json.Marshal(cachedRelease{Version: version, NextCheck: time.Now().Add(cacheTTL)})
		if err != nil {
			t.Fatal(err)
		}
		if err := writeFile(filepath.Join(check.dir, "latest.json"), body); err != nil {
			t.Fatal(err)
		}
	}
	cacheLatest(cached.Version)
	if err := check.Skip(cached.Version); err != nil {
		t.Fatal(err)
	}
	if got := check.Available("v1.9.0"); got != "" {
		t.Fatalf("skipped version resurfaced: %q", got)
	}
	cacheLatest("v1.11.0")
	if got := check.Available("v1.9.0"); got != "v1.11.0" {
		t.Fatalf("skip hid a later version: %q", got)
	}
}

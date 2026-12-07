package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/mod/semver"
)

const releasesURL = "https://github.com/RevenueCat/cli/releases"

func ReleaseNotes(version string) string {
	return releasesURL + "/tag/" + version
}

func StableVersion(version string) string {
	v := "v" + strings.TrimPrefix(version, "v")
	if !semver.IsValid(v) || semver.Prerelease(v) != "" {
		return ""
	}
	return semver.Canonical(v)
}

func latestVersion(ctx context.Context, client *http.Client, install Install) (string, error) {
	source := install.source()
	var url string
	switch source {
	case "npm":
		url = "https://registry.npmjs.org/@revenuecat%2fcli/latest"
	case "homebrew":
		url = "https://raw.githubusercontent.com/RevenueCat/homebrew-tap/main/rc.rb"
	default:
		url = "https://api.github.com/repos/RevenueCat/cli/releases/latest"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("update check returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}

	var latest string
	if source == "homebrew" {
		// The tap publishes its version in the GoReleaser-generated formula.
		formulaVersion := regexp.MustCompile(`(?m)^  version "([^"]+)"$`)
		if match := formulaVersion.FindSubmatch(body); match != nil {
			latest = string(match[1])
		}
	} else {
		var release struct {
			NPMVersion string `json:"version"`
			GitHubTag  string `json:"tag_name"`
		}
		if err := json.Unmarshal(body, &release); err != nil {
			return "", err
		}
		latest = release.GitHubTag
		if source == "npm" {
			latest = release.NPMVersion
		}
	}
	if version := StableVersion(latest); version != "" {
		return version, nil
	}
	return "", fmt.Errorf("update check returned an invalid release version")
}

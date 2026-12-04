package update

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestHomebrewRefreshesMetadataBeforeUpgrade(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Homebrew uses POSIX executables")
	}
	for _, tc := range []struct {
		name      string
		fail      string
		wantCalls string
	}{
		{"refresh then upgrade", "", "update\nupgrade revenuecat/tap/rc\n--prefix revenuecat/tap/rc\n"},
		{"refresh failure stops upgrade", "1", "update\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			installed := filepath.Join(root, "Cellar", "rc", "1.0.0", "bin", "rc")
			updated := filepath.Join(root, "opt", "rc")
			brew := filepath.Join(root, "bin", "brew")
			calls := filepath.Join(root, "calls")
			t.Setenv("RC_BREW_TEST_CALLS", calls)
			t.Setenv("RC_BREW_TEST_PREFIX", updated)
			t.Setenv("RC_BREW_TEST_FAIL_UPDATE", tc.fail)
			t.Setenv("RC_BREW_TEST_REFRESHED", filepath.Join(root, "refreshed"))
			t.Setenv("HOMEBREW_NO_AUTO_UPDATE", "1")
			for path, body := range map[string]string{
				installed:                           "",
				filepath.Join(updated, "bin", "rc"): "#!/bin/sh\nprintf 'rc version 1.1.0\\n'\n",
				brew: `#!/bin/sh
printf '%s\n' "$*" >> "$RC_BREW_TEST_CALLS"
case "$*" in
  "update")
    if [ -n "$RC_BREW_TEST_FAIL_UPDATE" ]; then
      echo "tap unavailable" >&2
      exit 1
    fi
    : > "$RC_BREW_TEST_REFRESHED" ;;
  "upgrade revenuecat/tap/rc") test -f "$RC_BREW_TEST_REFRESHED" ;;
  "--prefix revenuecat/tap/rc") printf '%s\n' "$RC_BREW_TEST_PREFIX" ;;
  *) exit 2 ;;
esac
`,
			} {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
					t.Fatal(err)
				}
			}

			checker := Checker{Install: Homebrew, installPath: installed, dir: filepath.Join(root, "cache")}
			result, err := checker.Upgrade(context.Background(), "v1.1.0", nil)
			if tc.fail != "" {
				if err == nil || !strings.Contains(err.Error(), "tap unavailable") {
					t.Fatalf("expected metadata refresh error, got %v", err)
				}
			} else if err != nil || result != (UpgradeResult{Version: "v1.1.0", Updated: true}) {
				t.Fatalf("upgrade returned %+v, %v", result, err)
			}
			got, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.wantCalls {
				t.Fatalf("brew calls = %q, want %q", got, tc.wantCalls)
			}
		})
	}
}

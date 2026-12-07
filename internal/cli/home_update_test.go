package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/revenuecat/cli/internal/config"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/update"
)

func TestUpdateCheckJSON(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RC_CONFIG_DIR", dir)
	t.Setenv(noUpdateNotifierEnv, "1")
	cache := filepath.Join(dir, "updates", string(update.Standalone))
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"version": "v1.11.0", "next_check": time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "latest.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}

	var out, stderr strings.Builder
	cmd := NewRootCmd("1.10.0")
	cmd.SetArgs([]string{"update", "--check", "--json", "--no-input"})
	cmd.SetOut(&out)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Data          updateStatus `json:"data"`
		SchemaVersion int          `json:"schema_version"`
	}
	if err := json.Unmarshal([]byte(out.String()), &result); err != nil {
		t.Fatal(err)
	}
	if want := cliUpdateStatus(update.Standalone, "v1.10.0", "v1.11.0"); result.Data != want || result.SchemaVersion != 1 || stderr.Len() != 0 {
		t.Fatalf("update check returned %+v, stderr %q", result, stderr.String())
	}
}

func TestAgentUpdateAdvisory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RC_CONFIG_DIR", dir)
	cache := filepath.Join(dir, "updates", string(update.Standalone))
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"version": "v1.11.0", "next_check": time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "latest.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name        string
		args        []string
		version     string
		notifierEnv string
		wantUpdate  bool
	}{
		{"outdated", []string{"version", "--json"}, "1.10.0", "", true},
		{"current", []string{"version", "--json"}, "1.11.0", "", false},
		{"quiet", []string{"version", "--json", "--quiet"}, "1.10.0", "", false},
		{"notifier disabled", []string{"version", "--json"}, "1.10.0", "1", false},
		{"explicit check", []string{"update", "--check", "--json"}, "1.10.0", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(noUpdateNotifierEnv, tc.notifierEnv)
			var out, stderr strings.Builder
			cmd := NewRootCmd(tc.version)
			cmd.SetArgs(tc.args)
			cmd.SetOut(&out)
			cmd.SetErr(&stderr)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			var result struct {
				Data          json.RawMessage        `json:"data"`
				SchemaVersion int                    `json:"schema_version"`
				Update        *output.UpdateAdvisory `json:"update"`
			}
			if err := json.Unmarshal([]byte(out.String()), &result); err != nil {
				t.Fatal(err)
			}
			if result.SchemaVersion != 1 || len(result.Data) == 0 || (result.Update != nil) != tc.wantUpdate || stderr.Len() != 0 {
				t.Fatalf("unexpected output %s, stderr %q", out.String(), stderr.String())
			}
			if tc.wantUpdate && (result.Update.LatestVersion != "v1.11.0" ||
				result.Update.InstalledVersion != "v1.10.0" ||
				!strings.Contains(result.Update.Hint, "Download the newer version")) {
				t.Fatalf("unexpected advisory %+v", result.Update)
			}
		})
	}
}

func TestOutputSnapshotsHomeUpdate(t *testing.T) {
	var terminal strings.Builder
	rt := &Runtime{
		Config: &config.Config{},
		Out:    output.NewRenderer(&terminal, &terminal, false, true, false, ""),
	}
	terminal.WriteString("$ rc\n")
	writeHomeScreen(&terminal, rt)
	writeHomeUpdate(rt, cliUpdateStatus(update.NPMGlobal, "v1.2.0", "v1.10.0"))

	golden := filepath.Join("testdata", "snapshots", "home-update.golden")
	if os.Getenv("UPDATE_SNAPSHOTS") != "" {
		if err := os.WriteFile(golden, []byte(terminal.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got := terminal.String(); got != string(want) {
		t.Errorf("output changed vs %s\n--- want\n%s\n--- got\n%s", golden, want, got)
	}
}

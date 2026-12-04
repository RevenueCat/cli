package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/config"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/update"
)

func TestOutputSnapshotsHomeUpdate(t *testing.T) {
	var terminal strings.Builder
	rt := &Runtime{
		Config: &config.Config{},
		Out:    output.NewRenderer(&terminal, &terminal, false, true, false, ""),
	}
	terminal.WriteString("$ rc\n")
	writeHomeScreen(&terminal, rt)
	writeHomeUpdate(rt, update.NPMGlobal, "v1.2.0", "v1.10.0")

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

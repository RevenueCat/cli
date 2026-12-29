package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// rc setup must never put a credential on the agent's command line, because
// every local user can read another process's arguments in /proc/<pid>/cmdline.
func TestConfigureAgentMCP_ClaudeArgsCarryNoCredential(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as a fake claude binary")
	}
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "args.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + argsLog + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("RC_API_KEY", "sk_should_never_reach_argv")

	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	claude := agentByToolkitKey(t, "claude-code")

	res := configureAgentMCP(cmd, &claude)
	if res.warn != "" {
		t.Fatalf("unexpected warning: %s", res.warn)
	}

	data, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	log := string(data)
	if !strings.Contains(log, "mcp add") || !strings.Contains(log, revenueCatMCPURL) {
		t.Fatalf("claude mcp add was not run with the server URL:\n%s", log)
	}
	for _, leak := range []string{"--header", "Authorization", "Bearer", "sk_should_never_reach_argv"} {
		if strings.Contains(log, leak) {
			t.Errorf("claude was run with %q on its command line:\n%s", leak, log)
		}
	}
}

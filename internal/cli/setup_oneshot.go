package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

const revenueCatMCPURL = "https://mcp.revenuecat.ai/mcp"

var (
	pbxprojBundleIDPattern = regexp.MustCompile(`PRODUCT_BUNDLE_IDENTIFIER = ([A-Za-z0-9.\-]+);`)
	tuistBundleIDPattern   = regexp.MustCompile(`bundleId:\s*"([A-Za-z0-9.\-]+)"`)
)

// detectBundleID pulls the app's bundle identifier out of the Xcode or Tuist
// project so the App Store app record can be created without asking.
func detectBundleID(dir string) string {
	matches, _ := filepath.Glob(filepath.Join(dir, "*.xcodeproj", "project.pbxproj"))
	for _, path := range matches {
		if id := firstBundleID(path, pbxprojBundleIDPattern); id != "" {
			return id
		}
	}
	if id := firstBundleID(filepath.Join(dir, "Project.swift"), tuistBundleIDPattern); id != "" {
		return id
	}
	return ""
}

func firstBundleID(path string, pattern *regexp.Regexp) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, m := range pattern.FindAllStringSubmatch(string(data), -1) {
		id := m[1]
		if strings.HasSuffix(id, "Tests") || strings.HasSuffix(id, "UITests") {
			continue
		}
		return id
	}
	return ""
}

// mcpResult reports how MCP configuration went so the caller can render it on
// the rail; warn is set (non-fatal) when configuration failed.
type mcpResult struct {
	note string
	hint string
	warn string
}

// configureAgentMCP registers the RevenueCat MCP server for the chosen agent
// and leaves authentication to the agent's own OAuth, so no credential ever
// lands on a command line other local users can read.
func configureAgentMCP(cmd *cobra.Command, agent *agentClient) mcpResult {
	switch agent.Binary {
	case "claude":
		// An entry with our URL is kept, unless older rc versions wrote an
		// Authorization header into it: Claude Code skips OAuth while one is set.
		// An entry with a different URL is the user's own config; leave it alone.
		existing, _ := exec.CommandContext(cmd.Context(), "claude", "mcp", "get", "RevenueCat").CombinedOutput()
		if strings.Contains(string(existing), "mcp.revenuecat.ai") {
			if !strings.Contains(string(existing), "Authorization") {
				return mcpResult{note: "already registered", hint: "if it isn't authenticated yet, run inside Claude Code:  /mcp"}
			}
			_ = exec.CommandContext(cmd.Context(), "claude", "mcp", "remove", "--scope", "user", "RevenueCat").Run()
		} else if strings.Contains(string(existing), "http") {
			return mcpResult{note: "left your custom entry untouched"}
		}
		run := exec.CommandContext(cmd.Context(), "claude", "mcp", "add", "--scope", "user", "--transport", "http", "RevenueCat", revenueCatMCPURL)
		if out, err := run.CombinedOutput(); err != nil {
			return mcpResult{warn: "Couldn't configure the RevenueCat MCP for Claude Code: " + strings.TrimSpace(string(out))}
		}
		return mcpResult{note: "registered", hint: "authenticate it once inside Claude Code with:  /mcp"}
	case "codex":
		// Codex owns its own OAuth store, so registration and auth are
		// separate: register if missing, then hint login only when needed.
		list, _ := exec.CommandContext(cmd.Context(), "codex", "mcp", "list").CombinedOutput()
		if strings.Contains(string(list), "RevenueCat") {
			return mcpResult{note: "already registered", hint: "if it shows as not logged in:  codex mcp login RevenueCat"}
		}
		run := exec.CommandContext(cmd.Context(), "codex", "mcp", "add", "RevenueCat", "--url", revenueCatMCPURL)
		if out, err := run.CombinedOutput(); err != nil {
			return mcpResult{warn: "Couldn't register the RevenueCat MCP for Codex: " + strings.TrimSpace(string(out))}
		}
		return mcpResult{note: "registered", hint: "authenticate it once with:  codex mcp login RevenueCat"}
	default:
		return mcpResult{note: "connect it manually", hint: "connect the RevenueCat MCP in " + agent.Name + " settings:  " + revenueCatMCPURL}
	}
}

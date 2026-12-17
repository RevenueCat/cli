package cli

// Design-system boundary enforcement. The design system only works if its
// layers cannot be bypassed, so this test turns the rules in
// docs/design-system.md into compile-adjacent failures:
//
//   - colors exist only in internal/output (brand.go) and internal/tui
//   - forms are built only through tui.Form / tui.Confirm (theme + spacing)
//   - consent is asked only through confirmOrAbort (--yes/--no-input contract)
//
// A new command that hand-rolls any of these fails here with a pointer to the
// primitive it should use. Deliberate exceptions are listed with reasons.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type boundaryRule struct {
	name    string
	needle  string
	roots   []string          // directories the needle is allowed in
	allow   map[string]string // extra file basename → reason
	useThis string
}

func TestDesignSystemBoundaries(t *testing.T) {
	rules := []boundaryRule{
		{
			name:    "colors only in the token/theme layers",
			needle:  "charmbracelet/lipgloss",
			roots:   []string{"internal/output", "internal/tui"},
			useThis: "use output.Style* / brand tokens instead of picking colors",
		},
		{
			name:    "forms only through the themed tui layer",
			needle:  "huh.NewForm(",
			roots:   []string{"internal/tui"},
			useThis: "use tui.Form(...).Run() so theme and spacing apply",
		},
		{
			name:   "consent only through confirmOrAbort",
			needle: "Globals.AssumeYes",
			roots:  []string{},
			allow: map[string]string{
				"root.go":         "flag definition",
				"confirm.go":      "the primitive itself",
				"skills.go":       "install-consent policy check, not a prompt",
				"apps_apple.go":   "guided-flow prompt-eligibility checks",
				"setup_google.go": "guided-flow prompt-eligibility checks",
				"setup.go":        "guided-flow launch gate; --yes skips it on the rail",
			},
			useThis: "use confirmOrAbort(rt, msg) so --yes/--no-input behave uniformly",
		},
		{
			// API values must reach a terminal only through the output
			// renderer / tui components, which keep them to visible text.
			// A direct print of a decoded API string bypasses that.
			name:   "terminal writes only through the renderer",
			needle: "fmt.Print",
			roots:  []string{"internal/output", "internal/tui"},
			allow: map[string]string{
				"scrub.go": "testdata generator, not shipped output",
			},
			useThis: "use rt.Out (Render*/Info/Warn/...) — or sanitize explicitly and add an allow entry",
		},
		{
			name:   "no raw writes to the process streams",
			needle: "fmt.Fprintln(os.Std",
			roots:  []string{"internal/output", "internal/tui"},
			allow: map[string]string{
				"run.go":          "top-level error printer; sanitizes explicitly",
				"scrub.go":        "testdata generator, not shipped output",
				"setup_google.go": "JSON-mode sign-in URL fallback; locally composed URL",
			},
			useThis: "use rt.Out (Render*/Info/Warn/...) — or sanitize explicitly and add an allow entry",
		},
		{
			name:   "prompt-gate only through rt.CanPrompt",
			needle: "tui.IsInteractive(",
			roots:  []string{"internal/tui"},
			allow: map[string]string{
				"runtime.go":     "CanPrompt is the one true prompt-gate",
				"apps_apple.go":  "output-only gates, suppressed under --json",
				"paywalls_ai.go": "self-gating requireProject/requireID branch",
				"open.go":        "guarded by an IsJSON early-return above",
			},
			useThis: "use rt.CanPrompt() instead of hand-rolling the --json/--no-input/TTY check",
		},
		{
			name:   "API lists render only through renderList",
			needle: "RenderTable(",
			roots:  []string{"internal/output"},
			allow: map[string]string{
				"pagination.go":      "renderList itself",
				"apps.go":            "API keys table, not a list endpoint",
				"charts.go":          "chart data, not a list endpoint",
				"customers_block.go": "blocked customers are a single map keyed by ID with no pagination",
				"ads.go":             "joins both ad reward kinds; a project has at most 100",
				"metrics.go":         "overview metrics, not a list endpoint",
				"experiments.go":     "experiment results tables",
				"flows_authoring.go": "flow validation issues",
				"packages.go":        "joins every offering's packages and reads all on purpose",
				"products.go":        "prices of one product",
				"products_store.go":  "result of one store-state plan",
				"profiles.go":        "local profiles, no API",
				"api_docs.go":        "offline spec indexes, no API",
			},
			useThis: "render API list pages with renderList so --limit/--cursor and pagination apply",
		},
		{
			name:    "list endpoints only through the paging helper",
			needle:  "client.List",
			roots:   []string{"internal/api"},
			useThis: "call the service's List method (e.g. client.Flows.List) so listPages handles --limit/--cursor",
		},
	}

	repoRoot := filepath.Join("..", "..")
	for _, rule := range rules {
		t.Run(rule.name, func(t *testing.T) {
			err := filepath.Walk(filepath.Join(repoRoot, "internal"), func(path string, info os.FileInfo, err error) error {
				if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
					return err
				}
				rel, _ := filepath.Rel(repoRoot, path)
				for _, root := range rule.roots {
					if strings.HasPrefix(filepath.ToSlash(rel), root+"/") {
						return nil
					}
				}
				if _, ok := rule.allow[filepath.Base(path)]; ok {
					return nil
				}
				data, readErr := os.ReadFile(path)
				if readErr != nil {
					return readErr
				}
				if strings.Contains(string(data), rule.needle) {
					t.Errorf("%s: contains %q — %s (deliberate exceptions go in the allow list with a reason)", rel, rule.needle, rule.useThis)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

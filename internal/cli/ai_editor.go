package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/config"
	"github.com/revenuecat/cli/internal/paywallai"
	"github.com/revenuecat/cli/internal/tui"
)

const paywallSessionSuffix = ".paywall.json"

func screenshotBase(sessionPath string) string {
	if strings.HasSuffix(sessionPath, paywallSessionSuffix) {
		return strings.TrimSuffix(sessionPath, paywallSessionSuffix)
	}
	return strings.TrimSuffix(sessionPath, filepath.Ext(sessionPath))
}

func defaultPaywallSessionPath(projectID, paywallID string) (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	sessionDir := filepath.Join(dir, "paywalls", projectID, paywallID)
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(sessionDir, "session"+paywallSessionSuffix), nil
}

const minimalUIConfig = `{"fonts": {}, "presets": {"saved_colors": []}}`

type paywallAIOptions struct {
	context     string
	attachments []string
	prompt      string
	sessionPath string
	images      []string
	baseURL     string
	timeout     time.Duration
}

// Must stay above the editor service's 900s route timeout so the server's deadline fires first.
const aiEditTimeout = 16 * time.Minute

// aiSaveTimeout bounds the final draft save, which runs after the editor run's own deadline may have passed.
const aiSaveTimeout = 30 * time.Second

// addAIEditorFlags registers the editor flags for flows edit.
func addAIEditorFlags(cmd *cobra.Command, opts *paywallAIOptions) {
	cmd.Flags().StringVar(&opts.prompt, "prompt", opts.prompt, "natural-language direction (or RC_PAYWALL_PROMPT)")
	cmd.Flags().StringVar(&opts.context, "context", "", "product/audience/brand context sent alongside the direction")
	cmd.Flags().StringArrayVar(&opts.attachments, "attachment", nil, "design reference file: images (png/jpeg/webp) attach visually, text files (DESIGN.md, style guides) travel with the direction")
	cmd.Flags().StringArrayVar(&opts.images, "image", nil, "reference image to attach (png/jpeg/webp, max 3)")
	cmd.Flags().StringVar(&opts.baseURL, "base-url", opts.baseURL, "RevenueCat's AI Editor endpoint (or RC_PAYWALL_AI_BASE_URL)")
	cmd.Flags().DurationVar(&opts.timeout, "timeout", opts.timeout, "maximum time to wait")
}

// removePaywallScreenshots deletes the session's previews so a stale png never
// survives a run that returns none. A session that owns its directory
// (ownDir) loses every step-keyed preview (<base>.<step>.<scheme>.png), which
// catches steps deleted since the last run; otherwise only the previews of
// stepIDs are removed, leaving other sessions sharing the directory untouched.
func removePaywallScreenshots(sessionPath string, ownDir bool, stepIDs []string) {
	base := screenshotBase(sessionPath)
	if ownDir {
		dir, prefix := filepath.Split(base)
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, prefix+".") && (strings.HasSuffix(name, ".light.png") || strings.HasSuffix(name, ".dark.png")) {
				os.Remove(filepath.Join(dir, name))
			}
		}
		return
	}
	for _, scheme := range []string{"light", "dark"} {
		os.Remove(base + "." + scheme + ".png")
		for _, id := range stepIDs {
			os.Remove(base + "." + id + "." + scheme + ".png")
		}
	}
}

// savePaywallScreenshots writes the run's rendered previews next to the
// session file (<base>.light.png / .dark.png) and returns the paths by color
// scheme. Best-effort: a decode or write failure warns, never fails the turn.
func savePaywallScreenshots(rt *Runtime, sessionPath string, shots []paywallai.ResultScreenshot) map[string]string {
	paths := map[string]string{}
	base := screenshotBase(sessionPath)
	for _, shot := range shots {
		data, err := base64.StdEncoding.DecodeString(shot.DataBase64)
		if err == nil {
			path := base + "." + shot.ColorScheme + ".png"
			if err = os.WriteFile(path, data, 0o600); err == nil {
				paths[shot.ColorScheme] = path
				continue
			}
		}
		rt.Out.Warn("Could not save the " + shot.ColorScheme + " preview screenshot: " + err.Error())
	}
	// A light screenshot without a dark one means the design has no dark
	// mode; drop a stale dark.png from an earlier turn so it doesn't lie.
	if _, ok := paths["light"]; ok {
		if _, ok := paths["dark"]; !ok {
			os.Remove(base + ".dark.png")
		}
	}
	return paths
}

// reportPaywallAIActivity prints activity items not yet shown; snapshots carry
// the full list each time, so it resumes from the previous count.
func reportPaywallAIActivity(rt *Runtime, activity []paywallai.ToolActivity, alreadyReported int) int {
	for _, item := range activity[min(alreadyReported, len(activity)):] {
		switch item.Type {
		case "assistant_message":
			rt.Out.Info("AI Editor: " + item.Content)
		default:
			text := item.Display.Text
			if text == "" {
				text = item.ToolName
			}
			if item.Status == "error" {
				rt.Out.Warn("⚙ " + text + "  (errored — RevenueCat's AI Editor retries these itself)")
			} else {
				rt.Out.Info("⚙ " + text)
			}
		}
	}
	if len(activity) > alreadyReported {
		return len(activity)
	}
	return alreadyReported
}

func writeJSONFile(path string, v any) error {
	payload, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(payload, '\n'), 0o600)
}

var paywallAIImageTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
}

func loadPaywallAIImages(paths []string) ([]paywallai.InputAttachment, error) {
	if len(paths) > 3 {
		return nil, fmt.Errorf("at most 3 images can be attached, got %d", len(paths))
	}
	var attachments []paywallai.InputAttachment
	for _, path := range paths {
		mimeType, ok := paywallAIImageTypes[strings.ToLower(filepath.Ext(path))]
		if !ok {
			return nil, fmt.Errorf("unsupported image type %q (png, jpeg, webp)", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if len(data) > 10<<20 {
			return nil, fmt.Errorf("image %s exceeds the 10MB limit", path)
		}
		attachments = append(attachments, paywallai.InputAttachment{
			Type:       "image",
			Filename:   filepath.Base(path),
			MimeType:   mimeType,
			DataBase64: base64.StdEncoding.EncodeToString(data),
		})
	}
	return attachments, nil
}

func paywallAIClient(rt *Runtime, baseURL string) (*paywallai.Client, error) {
	// rt.API() refreshes the OAuth token if needed and enforces login.
	// The AI Editor also accepts secret keys with the
	// project_configuration:offerings:read_write scope.
	if _, err := rt.API(); err != nil {
		return nil, err
	}
	return paywallai.NewClient(paywallai.Options{
		BaseURL:      baseURL,
		Token:        rt.Config.BearerToken(),
		UserAgent:    userAgent(rt.Globals.Version),
		ExtraHeaders: requestHeaders(rt.Globals),
	}), nil
}

func requirePaywallAIPrompt(rt *Runtime, prompt *string, title string) error {
	if *prompt != "" {
		return nil
	}
	if !rt.CanPrompt() {
		return fmt.Errorf("prompt is required; pass --prompt or set RC_PAYWALL_PROMPT")
	}
	return tui.Form(rt.Globals.NoInput).
		Field(huh.NewInput().Title(title).Value(prompt).Validate(tui.Required("prompt"))).
		Run()
}

// withPaywallContext folds --context into the direction sent to RevenueCat's AI Editor: the
// skills document the flag (product/audience/brand context) and agents were
// burning generation attempts on unknown-flag errors before hand-merging it.
func withPaywallContext(prompt, context string) string {
	if context == "" {
		return prompt
	}
	return "Context: " + context + "\n\nDirection: " + prompt
}

func countErroredActivity(activity []paywallai.ToolActivity) int {
	n := 0
	for _, item := range activity {
		if item.Status == "error" {
			n++
		}
	}
	return n
}

// loadPaywallAIAttachments routes --image and --attachment by type: image
// files become real AI Editor attachments (the server accepts only
// png/jpeg/webp, max 3, 10MB); text design references (DESIGN.md, style
// guides) are folded into the message, which is the only channel the editor
// API has for them today. Anything else (fonts, binaries) errors clearly.
func loadPaywallAIAttachments(images, attachments []string) ([]paywallai.InputAttachment, string, error) {
	imagePaths := append([]string(nil), images...)
	var textBlocks []string
	for _, path := range attachments {
		if _, ok := paywallAIImageTypes[strings.ToLower(filepath.Ext(path))]; ok {
			imagePaths = append(imagePaths, path)
			continue
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".md", ".txt", ".json", ".yaml", ".yml", ".css":
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, "", fmt.Errorf("read attachment: %w", err)
			}
			if len(data) > 64*1024 {
				return nil, "", fmt.Errorf("text attachment %s is %dKB; keep design references under 64KB", path, len(data)/1024)
			}
			textBlocks = append(textBlocks, "Design reference ("+filepath.Base(path)+"):\n```\n"+string(data)+"\n```")
		default:
			return nil, "", fmt.Errorf("unsupported attachment %q: RevenueCat's AI Editor accepts images (png/jpeg/webp) and text design references (md/txt/json/yaml/css) — fonts and other binaries are not supported by the editor API yet", path)
		}
	}
	loaded, err := loadPaywallAIImages(imagePaths)
	if err != nil {
		return nil, "", err
	}
	textRefs := ""
	if len(textBlocks) > 0 {
		textRefs = "\n\n" + strings.Join(textBlocks, "\n\n")
	}
	return loaded, textRefs, nil
}

// uiConfigReadHint shows the failed-read hint once per run, not once per paywall.
var uiConfigReadHint sync.Once

// withProjectUIConfig copies the project's fonts and Brand Center presets
// (saved colors and gradients) into the session's UI config before a turn.
// The editor only knows the fonts listed there, so without them it reports
// fonts uploaded with rc fonts upload as missing. A field the project leaves
// out or null keeps the session's value. On any error the config is returned
// unchanged.
func withProjectUIConfig(ctx context.Context, rt *Runtime, projectID string, uiConfig json.RawMessage) json.RawMessage {
	client, err := rt.API()
	if err != nil {
		return uiConfig
	}
	body, status, err := client.Raw(ctx, http.MethodGet, "/projects/"+url.PathEscape(projectID)+"/ui_config", nil)
	if err != nil || status != http.StatusOK {
		if status != http.StatusNotFound {
			uiConfigReadHint.Do(func() {
				rt.Out.Hint("Couldn't read the project's fonts and Brand Center colors; the AI editor may not have the latest ones.")
			})
		}
		return uiConfig
	}
	server := map[string]json.RawMessage{}
	cfg := map[string]json.RawMessage{}
	if json.Unmarshal(body, &server) != nil {
		return uiConfig
	}
	// A session file without ui_config starts from an empty one.
	if len(uiConfig) > 0 && json.Unmarshal(uiConfig, &cfg) != nil {
		return uiConfig
	}
	if cfg == nil { // a stored "ui_config": null
		cfg = map[string]json.RawMessage{}
	}
	changed := false
	for _, field := range []string{"fonts", "presets"} {
		if value := server[field]; len(value) > 0 && string(value) != "null" {
			cfg[field] = value
			changed = true
		}
	}
	if !changed {
		return uiConfig
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		return uiConfig
	}
	return out
}

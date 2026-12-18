package cli

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/config"
	"github.com/revenuecat/cli/internal/paywallai"
	"github.com/revenuecat/cli/internal/tui"
)

// paywallAISession is the state file round-tripped between editor turns. The
// RevenueCat's AI Editor keeps no server-side paywall state between requests: the client must resend
// the full paywall plus the opaque session blobs every turn, so the CLI
// persists them here (the dashboard holds the same data in builder state).
type paywallAISession struct {
	Version          int                   `json:"version"`
	ProjectID        string                `json:"project_id"`
	PaywallID        string                `json:"paywall_id"`
	SessionID        string                `json:"session_id,omitempty"`
	TraceID          string                `json:"trace_id,omitempty"`
	Revision         *int                  `json:"revision"`
	Paywall          paywallai.PaywallData `json:"paywall"`
	UIConfig         json.RawMessage       `json:"ui_config"`
	ProductVariables map[string]string     `json:"product_variables"`
	SessionItems     json.RawMessage       `json:"__unstable_session_items"`
	AppContext       json.RawMessage       `json:"app_context,omitempty"`
}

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

func pickOfferingOrStandalone(ctx context.Context, rt *Runtime, client *api.Client, projectID string) (string, error) {
	if !rt.CanPrompt() {
		return "", nil
	}
	return pickID(rt, "offering", func() ([]PickerItem, error) {
		return offeringPickerItems(ctx, client, projectID)
	}, &PickerItem{Label: "Standalone (no offering)"})
}

// Minimal valid editor state for a brand-new paywall, mirroring the
// dashboard's buildMinimalPaywall test helper: an empty root stack on a
// white background, no fonts or presets yet.
const minimalComponentsConfig = `{
  "base": {
    "stack": {
      "id": "root",
      "type": "stack",
      "dimension": {"type": "vertical", "alignment": "center", "distribution": "start"},
      "size": {"width": {"type": "fill"}, "height": {"type": "fill"}},
      "margin": {"top": 0, "bottom": 0, "leading": 0, "trailing": 0},
      "padding": {"top": 0, "bottom": 0, "leading": 0, "trailing": 0},
      "components": []
    },
    "sticky_footer": null,
    "background": {"type": "color", "value": {"light": {"type": "hex", "value": "#FFFFFF"}}},
    "header": null
  }
}`

const minimalUIConfig = `{"fonts": {}, "presets": {"saved_colors": []}}`

type paywallAIOptions struct {
	context      string
	attachments  []string
	prompt       string
	offeringID   string
	name         string
	sessionPath  string
	images       []string
	baseURL      string
	timeout      time.Duration
	createdDraft bool
}

// Must stay above the editor service's 900s route timeout so the server's deadline fires first.
const aiEditTimeout = 16 * time.Minute

// aiSaveTimeout bounds the final draft save, which runs after the editor run's own deadline may have passed.
const aiSaveTimeout = 30 * time.Second

func newPaywallsGenerateCmd() *cobra.Command {
	opts := paywallAIOptions{
		prompt:     os.Getenv("RC_PAYWALL_PROMPT"),
		offeringID: os.Getenv("RC_OFFERING_ID"),
		baseURL:    devEnvOrDefault("RC_PAYWALL_AI_BASE_URL", paywallai.DefaultBaseURL),
		timeout:    aiEditTimeout,
	}
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "create-paywall"),
		Use:         "generate",
		Short:       "Generate a Paywall draft with RevenueCat's AI Editor",
		Long: `Creates a draft paywall and designs it from a natural-language prompt using
RevenueCat's AI Editor — the same engine behind the dashboard's AI mode.

The draft is standalone unless --offering-id attaches it to an offering; an
offering can only have one paywall, so attaching fails if it already has one.

Each completed turn saves the design onto the RevenueCat paywall draft, and
the editor state is also kept in a session file so follow-up edits retain the
conversation: pass the same --session to rc paywalls edit. The editor may
answer with a clarifying question instead of a design — reply with another
edit turn. Each completed turn also writes a preview screenshot next to the
session file (plus a dark-mode one when the design has dark mode); its path is
shown in the output — look at it after every turn and keep iterating with edit
turns until the design is right. The preview never renders Restore Purchases
buttons — the renderer hides them by design. Do not report them missing from
a screenshot; check the paywall JSON in the session file for a button with
action type restore_purchases instead. The draft stays unpublished; review it
and run rc paywalls publish.

Do not generate blind: read the app's theme and brand files and collect app
screenshots before the first turn. If the app ships custom fonts (.ttf/.otf
in the codebase), upload them with rc fonts upload first and name the
returned font_key in prompts. When real assets fit the design (the app's
logo, hero or feature images), upload them with rc media-assets upload first
and paste the returned URL into the prompt for the editor to place — --image
attachments are visual references only, never placed in the design.

Keep the prompt SHORT — a few sentences of general direction plus concrete
brand facts (exact hex colors, font names, tone words, real feature names).
Do not write huge instruction dumps or dictate the full layout; long prompts
make the editor produce worse designs — leave design decisions to it. Put
reference material in flags, not prose: brand docs via --attachment,
screenshots via --image, audience via --context.`,
		Example: `  rc paywalls generate
  rc paywalls generate --name "Summer sale" --prompt "A calm annual-first paywall"
  rc paywalls generate --prompt "Warm and minimal, annual-first. Background #0E1B2A, headings in Sora." --attachment DESIGN.md --image home.png
  rc paywalls generate --offering-id ofrng_default --prompt "Match our brand" --image brand.png --json --no-input`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if err := requirePaywallAIPrompt(rt, &opts.prompt, "Describe the paywall you want"); err != nil {
				return err
			}
			if opts.offeringID == "" {
				opts.offeringID, err = pickOfferingOrStandalone(cmd.Context(), rt, client, projectID)
				if err != nil {
					return err
				}
			}

			paywall, err := client.Paywalls.CreateFromComponents(cmd.Context(), projectID, api.PaywallComponentsCreate{
				OfferingID:              opts.offeringID,
				Name:                    opts.name,
				ComponentsConfig:        json.RawMessage(minimalComponentsConfig),
				ComponentsLocalizations: json.RawMessage(`{"en_US": {}}`),
				DefaultLocale:           "en_US",
			})
			if err != nil {
				// An offering can only have one paywall; the server reports
				// that as a bare 409.
				var apiErr *api.APIError
				if opts.offeringID != "" && errors.As(err, &apiErr) && apiErr.Status == 409 {
					return WithHint(
						fmt.Errorf("creating draft paywall: offering %s already has a paywall (an offering can only have one): %w", opts.offeringID, err),
						"omit --offering-id to generate a standalone draft and attach it later (rc paywalls attach <paywall-id> <offering-id>), or generate against another offering. To replace the offering's current paywall, detach it first (rc paywalls detach <its-paywall-id> — find it with rc paywalls list). Do NOT delete it: deletion is irreversible and it may be someone else's in-progress work — get explicit consent from the user before any rc paywalls delete.",
					)
				}
				return fmt.Errorf("creating draft paywall: %w", err)
			}
			rt.Out.Info("Created draft paywall " + paywall.ID)

			// The create response never carries the draft revision; fetch it
			// so a draft edited elsewhere during the minutes-long turn 409s
			// at persist instead of being overwritten.
			revision, err := currentDraftRevision(cmd.Context(), client, projectID, paywall.ID)
			if err != nil {
				return err
			}

			var offeringID *string
			if opts.offeringID != "" {
				offeringID = &opts.offeringID
			}
			automaticallyScaleFontSize := true
			session := &paywallAISession{
				Version:   1,
				ProjectID: projectID,
				PaywallID: paywall.ID,
				Revision:  &revision,
				Paywall: paywallai.PaywallData{
					DefaultLocale:              "en_US",
					OfferingID:                 offeringID,
					ComponentsConfig:           json.RawMessage(minimalComponentsConfig),
					ComponentsLocalizations:    json.RawMessage(`{"en_US": {}}`),
					StateDeclarations:          json.RawMessage(`{}`),
					AutomaticallyScaleFontSize: &automaticallyScaleFontSize,
				},
				UIConfig:         json.RawMessage(minimalUIConfig),
				ProductVariables: map[string]string{},
				SessionItems:     json.RawMessage(`{}`),
			}
			if opts.sessionPath == "" {
				opts.sessionPath, err = defaultPaywallSessionPath(projectID, paywall.ID)
				if err != nil {
					return err
				}
			}
			opts.createdDraft = true
			// save up front so a drop before the first checkpoint still leaves a resumable session
			if err := savePaywallAISession(opts.sessionPath, session); err != nil {
				return err
			}
			return runPaywallAI(cmd.Context(), rt, opts, session)
		},
	}
	addPaywallAIFlags(cmd, &opts)
	cmd.Flags().StringVar(&opts.offeringID, "offering-id", opts.offeringID, "offering to attach (or RC_OFFERING_ID); prompts if omitted in a TTY")
	cmd.Flags().StringVar(&opts.name, "name", "", "paywall name")
	return cmd
}

func newPaywallsEditCmd() *cobra.Command {
	opts := paywallAIOptions{
		prompt:  os.Getenv("RC_PAYWALL_PROMPT"),
		baseURL: devEnvOrDefault("RC_PAYWALL_AI_BASE_URL", paywallai.DefaultBaseURL),
		timeout: aiEditTimeout,
	}
	cmd := &cobra.Command{
		Use:         "edit [paywall-id] [--session <file>]",
		Annotations: withOperations(requiresConfirmationWhen("Only when resuming a --session whose draft changed on the server."), "update-paywall"),
		Short:       "Edit Paywalls from a prompt using RevenueCat's AI Editor",
		Long: `Applies a natural-language edit to a paywall.

Given a paywall ID, the current draft (or published) components are fetched
from RevenueCat as the starting state — any paywall is editable, including
dashboard-authored ones. Each paywall keeps one editor session in the CLI data
dir. Given --session (written by a previous generate or edit turn), that
session file is resumed with its full context and the paywall comes from the
file; a paywall ID passed alongside it must match. Each completed turn saves
the design back onto the RevenueCat draft (revision-guarded) and prints the
dashboard builder URL to view it.

The editor can also generate, replace, or update hero and background images
when the prompt asks for it; image-generation edits can take several minutes.

Using it well:

  - Keep the prompt SHORT and specific about brand facts: exact hex colors,
    font names, tone words, real feature names, and what to avoid. Do not
    dictate the full layout — long instruction dumps make the editor produce
    worse designs; leave design decisions to it.
  - Make ONE theme of change per turn (layout OR color OR copy), so each
    screenshot is judgeable.
  - Read the app's theme files and the session JSON for grounding first — but
    only ever CHANGE the design through this command; hand-editing the
    session file gets clobbered by the next turn or fails the revision guard.
  - Pass design references: --attachment DESIGN.md folds text style guides
    into the direction; --attachment screenshot.png (or --image) attaches
    visually, up to 3 images total.
  - Use the app's real fonts: upload .ttf/.otf files from the codebase with
    rc fonts upload (rc fonts list shows existing ones), then name the
    font_key in the prompt and say which text to apply it to.
  - Use the app's real images where they fit: upload the logo or hero images
    with rc media-assets upload (rc media-assets list shows existing ones),
    then paste the returned URL into the prompt and say where to place it —
    --image attachments are visual references only, never placed.
  - Keep the SAME --session file across turns — it is the conversation
    memory. A lost session file starts the design conversation over.
  - The editor may reply with a clarifying question instead of a design (it
    appears in the streamed activity / the --json activity array). Answer it
    with another edit turn on the same session.
  - Each completed turn writes a preview screenshot next to the session file
    (and a dark-mode one when the design has dark mode); its path is shown in
    the output. Look at it after every turn and judge it against the
    direction; in the next prompt, describe what is still wrong. The preview
    never renders Restore Purchases buttons — the renderer hides them by
    design; do not report them missing from a screenshot. Check the paywall
    JSON in the session file for a button with action type restore_purchases
    instead.
  - Turns take one to several minutes and stream progress; run with an
    extended timeout (--timeout) or in the background rather than polling.
  - Undo the last turn:  rc paywalls rewind --session <file>`,
		Example: `  rc paywalls edit                       # picker, then it asks what to change
  rc paywalls edit pw_abc --prompt "Background #0E1B2A, bolder CTA, keep the layout"
  rc paywalls edit pw_abc --prompt "match this" --attachment DESIGN.md --image home.png
  rc paywalls edit --session pw_abc.paywall.json --prompt "Push the gradient harder" --json --no-input`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			var session *paywallAISession
			var err error
			switch {
			case opts.sessionPath != "":
				session, err = loadPaywallAISession(rt, opts.sessionPath)
				err = explicitSessionNotFound(opts.sessionPath, "paywall", err)
				if err == nil {
					_, err = sessionTargetID(opts.sessionPath, "paywall", session.PaywallID, argAt(args, 0))
				}
				if err == nil {
					err = checkSessionProject(rt, opts.sessionPath, session.ProjectID)
				}
				if err == nil {
					session, err = preflightSessionRevision(cmd.Context(), rt, session)
				}
			case argAt(args, 0) != "" || rt.CanPrompt():
				client, cerr := rt.API()
				if cerr != nil {
					return cerr
				}
				projectID, perr := requireProject(rt)
				if perr != nil {
					return perr
				}
				paywallID, perr := requireID(rt, argAt(args, 0), "paywall", func() ([]PickerItem, error) {
					return paywallPickerItems(cmd.Context(), client, projectID)
				})
				if perr != nil {
					return perr
				}
				opts.sessionPath, err = defaultPaywallSessionPath(projectID, paywallID)
				if err == nil {
					session, err = resumeOrSeedSession(cmd.Context(), rt, projectID, paywallID, opts.sessionPath)
				}
			default:
				return fmt.Errorf("pass a paywall ID or --session <file>")
			}
			if err != nil {
				return err
			}
			if err := requirePaywallAIPrompt(rt, &opts.prompt, "What should change?"); err != nil {
				return err
			}
			return runPaywallAI(cmd.Context(), rt, opts, session)
		},
	}
	addPaywallAIFlags(cmd, &opts)
	GetPaywallFlags{Expand: Handwritten()}.Register(cmd)
	return cmd
}

// explicitSessionNotFound turns a missing --session file into a pointer at the
// default session; any other err passes through.
func explicitSessionNotFound(path, noun string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return WithHint(fmt.Errorf("session file not found: %s", path), "pass the "+noun+" ID without --session to use its default session")
	}
	return err
}

// sessionTargetID resolves which resource a --session file edits: the id the
// file stores, which an explicit arg must match. A file that predates stored
// ids falls back to the arg.
func sessionTargetID(path, noun, stored, arg string) (string, error) {
	switch {
	case stored == "" && arg == "":
		return "", fmt.Errorf("session file %s doesn't record its %s: pass the %s ID", path, noun, noun)
	case stored == "":
		return arg, nil
	case arg != "" && arg != stored:
		return "", fmt.Errorf("session %s is for %s %s, not %s", path, noun, stored, arg)
	}
	return stored, nil
}

// checkSessionProject rejects an explicitly passed project (--project-id or
// RC_PROJECT_ID) that differs from the session's; a profile or per-directory
// default never conflicts, so the session's project wins.
func checkSessionProject(rt *Runtime, path, stored string) error {
	explicit := cmp.Or(rt.Globals.ProjectID, os.Getenv("RC_PROJECT_ID"))
	if stored != "" && explicit != "" && explicit != stored {
		return fmt.Errorf("session %s is for project %s, not %s", path, stored, explicit)
	}
	return nil
}

// preflightSessionRevision guards a file-loaded session against a draft that
// changed elsewhere (dashboard, its AI editor, API), before a minutes-long
// turn is spent on it. A diverged session can't continue — the prompt targets
// state that no longer exists — so the only way forward is consent to start
// fresh from the server's draft, losing the conversation.
func preflightSessionRevision(ctx context.Context, rt *Runtime, session *paywallAISession) (*paywallAISession, error) {
	client, err := rt.API()
	if err != nil {
		return nil, err
	}
	version, err := currentDraftVersion(ctx, client, session.ProjectID, session.PaywallID)
	if err != nil {
		return nil, err
	}
	if *version.Revision == *session.Revision {
		hydrateStateDeclarations(session, version)
		hydrateAutomaticallyScaleFontSize(session, version)
		return session, nil
	}
	rt.Out.Warn(fmt.Sprintf("The draft for %s changed outside this session — the dashboard, its AI editor, or the API wrote revision %d, the session has %d.", session.PaywallID, *version.Revision, *session.Revision))
	rt.Out.Info("A session can't continue against diverged state. Continuing starts fresh from the server's current draft; the conversation context in this session file is lost.")
	if err := confirmOrAbort(rt, "Start fresh from the server's current draft?",
		"run rc paywalls edit "+session.PaywallID+" to start fresh deliberately"); err != nil {
		return nil, err
	}
	return seedSessionFromServer(ctx, rt, session.ProjectID, session.PaywallID)
}

// resumeOrSeedSession reuses the default-path session for an `edit` turn without
// an explicit --session when it still matches the server's draft, else seeds fresh.
func resumeOrSeedSession(ctx context.Context, rt *Runtime, projectID, paywallID, sessionPath string) (*paywallAISession, error) {
	stored, err := loadPaywallAISession(rt, sessionPath)
	if err != nil {
		return seedSessionFromServer(ctx, rt, projectID, paywallID)
	}
	client, err := rt.API()
	if err != nil {
		return nil, err
	}
	version, err := currentDraftVersion(ctx, client, projectID, paywallID)
	if err != nil {
		return nil, err
	}
	if stored.Revision != nil && *version.Revision == *stored.Revision {
		hydrateStateDeclarations(stored, version)
		hydrateAutomaticallyScaleFontSize(stored, version)
		return stored, nil
	}
	return seedSessionFromServer(ctx, rt, projectID, paywallID)
}

// seedSessionFromServer starts an editor session from the paywall's current
// RevenueCat state (draft components, falling back to published).
func seedSessionFromServer(ctx context.Context, rt *Runtime, projectID string, paywallID string) (*paywallAISession, error) {
	client, err := rt.API()
	if err != nil {
		return nil, err
	}
	paywall, err := client.Paywalls.GetWithComponents(ctx, projectID, paywallID)
	if err != nil {
		return nil, err
	}
	version := (*api.PaywallComponentsVersion)(nil)
	if paywall.Components != nil {
		version = paywall.Components.Draft
		if version == nil {
			version = paywall.Components.Published
		}
	}
	if version == nil || len(version.ComponentsConfig) == 0 {
		return nil, fmt.Errorf("paywall %s has no component state to edit; design one with rc paywalls generate", paywallID)
	}
	locale := version.DefaultLocale
	if locale == "" {
		locale = "en_US"
	}
	localizations := version.ComponentsLocalizations
	if len(localizations) == 0 {
		localizations = json.RawMessage(`{"` + locale + `": {}}`)
	}
	var offeringID *string
	if paywall.OfferingID != "" {
		offeringID = &paywall.OfferingID
	}
	// The revision is the PATCH's stale-write token; persistPaywallDesign sends
	// it without refetching, so a missing one has to error rather than seed 0.
	if version.Revision == nil {
		return nil, fmt.Errorf("paywall %s has no draft or published revision to update against", paywallID)
	}
	revision := *version.Revision
	return &paywallAISession{
		Version:   1,
		ProjectID: projectID,
		PaywallID: paywall.ID,
		Revision:  &revision,
		Paywall: paywallai.PaywallData{
			DefaultLocale:              locale,
			OfferingID:                 offeringID,
			ComponentsConfig:           version.ComponentsConfig,
			ComponentsLocalizations:    localizations,
			StateDeclarations:          serverStateDeclarations(version),
			AutomaticallyScaleFontSize: serverAutomaticallyScaleFontSize(version),
		},
		UIConfig:         json.RawMessage(minimalUIConfig),
		ProductVariables: map[string]string{},
		SessionItems:     json.RawMessage(`{}`),
	}, nil
}

func newPaywallsRewindCmd() *cobra.Command {
	var sessionPath string
	baseURL := devEnvOrDefault("RC_PAYWALL_AI_BASE_URL", paywallai.DefaultBaseURL)
	cmd := &cobra.Command{
		Use:   "rewind --session <file>",
		Short: "Rewind the last AI Editor action",
		Long: `Use rewind when the last turn made the design worse: rewind, then re-prompt
with more specific direction on the same --session.

Only the last editor action is undone. Preview screenshots from the rewound
turn are removed.`,
		Example: "  rc paywalls rewind --session ./paywall-session.json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			if sessionPath == "" {
				return fmt.Errorf("--session is required")
			}
			session, err := loadPaywallAISession(rt, sessionPath)
			if err != nil {
				return err
			}
			if session.SessionID == "" || session.TraceID == "" {
				return fmt.Errorf("session file has no completed run to rewind")
			}
			client, err := paywallAIClient(rt, baseURL)
			if err != nil {
				return err
			}
			if err := client.Rewind(cmd.Context(), session.SessionID, session.TraceID, true); err != nil {
				return err
			}
			// Drop saved screenshots — they show the pre-rewind design.
			removePaywallScreenshots(sessionPath, false, nil)
			rt.Out.Success("Rewound last editor action")
			return rt.Out.Render(map[string]any{"ok": true, "session_id": session.SessionID})
		},
	}
	cmd.Flags().StringVar(&sessionPath, "session", "", "editor session file")
	cmd.Flags().StringVar(&baseURL, "base-url", baseURL, "RevenueCat's AI Editor endpoint (or RC_PAYWALL_AI_BASE_URL)")
	return cmd
}

func addPaywallAIFlags(cmd *cobra.Command, opts *paywallAIOptions) {
	addAIEditorFlags(cmd, opts)
	cmd.Flags().StringVar(&opts.sessionPath, "session", opts.sessionPath, "editor session file (default: in the CLI data dir, per project and paywall)")
}

// addAIEditorFlags registers the editor flags shared by paywalls and flows edit.
func addAIEditorFlags(cmd *cobra.Command, opts *paywallAIOptions) {
	cmd.Flags().StringVar(&opts.prompt, "prompt", opts.prompt, "natural-language direction (or RC_PAYWALL_PROMPT)")
	cmd.Flags().StringVar(&opts.context, "context", "", "product/audience/brand context sent alongside the direction")
	cmd.Flags().StringArrayVar(&opts.attachments, "attachment", nil, "design reference file: images (png/jpeg/webp) attach visually, text files (DESIGN.md, style guides) travel with the direction")
	cmd.Flags().StringArrayVar(&opts.images, "image", nil, "reference image to attach (png/jpeg/webp, max 3)")
	cmd.Flags().StringVar(&opts.baseURL, "base-url", opts.baseURL, "RevenueCat's AI Editor endpoint (or RC_PAYWALL_AI_BASE_URL)")
	cmd.Flags().DurationVar(&opts.timeout, "timeout", opts.timeout, "maximum time to wait")
}

// runPaywallAI streams one editor turn and persists the updated session file.
func runPaywallAI(ctx context.Context, rt *Runtime, opts paywallAIOptions, session *paywallAISession) error {
	if abs, err := filepath.Abs(opts.sessionPath); err == nil {
		opts.sessionPath = abs
	}
	client, err := paywallAIClient(rt, opts.baseURL)
	if err != nil {
		return err
	}
	attachments, textRefs, err := loadPaywallAIAttachments(opts.images, opts.attachments)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, opts.timeout)
	defer cancel()

	session.UIConfig = withProjectUIConfig(ctx, rt, session.ProjectID, session.UIConfig)
	rt.Out.Info("Designing with RevenueCat's AI Editor — this can take a few minutes…")
	stream, err := client.Stream(ctx, paywallai.EditorRequest{
		ProjectID:        session.ProjectID,
		PaywallID:        session.PaywallID,
		Revision:         session.Revision,
		SessionID:        session.SessionID,
		Paywall:          session.Paywall,
		UIConfig:         session.UIConfig,
		ProductVariables: session.ProductVariables,
		Message:          withPaywallContext(opts.prompt, opts.context) + textRefs,
		InputAttachments: attachments,
		SessionItems:     session.SessionItems,
		AppContext:       session.AppContext,

		IncludeResultScreenshots: true,
	})
	if err != nil {
		return err
	}
	defer stream.Close()

	reportedActivity := 0
	checkpointed := false
	for {
		event, err := stream.Next()
		if err != nil {
			return streamDropError(opts, checkpointed, err)
		}
		switch event.Type {
		case paywallai.EventRunStarted:
			// An empty id must not wipe a stored one, or the next turn forks a new session.
			if event.SessionID != "" {
				session.SessionID = event.SessionID
			}
			_ = savePaywallAISession(opts.sessionPath, session)
		case paywallai.EventTurnSnapshot:
			reportedActivity = reportPaywallAIActivity(rt, event.Activity, reportedActivity)
			applySessionEvent(session, event)
			if err := savePaywallAISession(opts.sessionPath, session); err == nil {
				checkpointed = true
			}
		case paywallai.EventRunFailed:
			// not applySessionEvent: a failed event omits trace_id and would clear the last good turn's TraceID, breaking rewind.
			if event.SessionID != "" {
				session.SessionID = event.SessionID
			}
			_ = savePaywallAISession(opts.sessionPath, session)
			return WithHint(fmt.Errorf("AI Editor run failed (%s): %s", event.Error.Code, event.Error.Message), paywallRunFailedHint(opts, checkpointed))
		case paywallai.EventRunCompleted:
			reportPaywallAIActivity(rt, event.Activity, reportedActivity)
			return finishPaywallAI(ctx, rt, opts, session, event)
		}
	}
}

func applySessionEvent(session *paywallAISession, event *paywallai.Event) {
	if event.SessionID != "" {
		session.SessionID = event.SessionID
	}
	// snapshot omits TraceID; clear a prior run's stale trace rather than keep it
	session.TraceID = event.TraceID
	if event.Paywall != nil {
		// the editor echoes offering_id as null; keep the CLI's
		offeringID := session.Paywall.OfferingID
		stateDeclarations := session.Paywall.StateDeclarations
		session.Paywall = *event.Paywall
		if session.Paywall.OfferingID == nil {
			session.Paywall.OfferingID = offeringID
		}
		// an editor that predates state declarations doesn't echo them; absence means unknown, not cleared
		session.Paywall.StateDeclarations = presentJSON(session.Paywall.StateDeclarations)
		if session.Paywall.StateDeclarations == nil {
			session.Paywall.StateDeclarations = stateDeclarations
		}
	}
	if len(event.SessionItems) > 0 {
		session.SessionItems = event.SessionItems
	}
	if len(event.AppContext) > 0 {
		session.AppContext = event.AppContext
	}
}

// hydrateStateDeclarations backfills declarations onto a session written by a
// CLI from before they existed, so the editor can round-trip them again. The
// server's value, not {}: the stored draft may hold dashboard-authored
// declarations that an empty replacement would wipe.
func hydrateStateDeclarations(session *paywallAISession, version *api.PaywallComponentsVersion) {
	if presentJSON(session.Paywall.StateDeclarations) == nil {
		session.Paywall.StateDeclarations = serverStateDeclarations(version)
	}
}

func serverStateDeclarations(version *api.PaywallComponentsVersion) json.RawMessage {
	if declarations := presentJSON(version.StateDeclarations); declarations != nil {
		return declarations
	}
	return json.RawMessage(`{}`)
}

// hydrateAutomaticallyScaleFontSize refills the setting from the server when
// the session lacks it: written by an older CLI, or cleared by an editor that
// doesn't echo it (so its PATCH left the stored value alone).
func hydrateAutomaticallyScaleFontSize(session *paywallAISession, version *api.PaywallComponentsVersion) {
	if session.Paywall.AutomaticallyScaleFontSize == nil {
		session.Paywall.AutomaticallyScaleFontSize = serverAutomaticallyScaleFontSize(version)
	}
}

func serverAutomaticallyScaleFontSize(version *api.PaywallComponentsVersion) *bool {
	if version.AutomaticallyScaleFontSize != nil {
		return version.AutomaticallyScaleFontSize
	}
	automaticallyScaleFontSize := true
	return &automaticallyScaleFontSize
}

// presentJSON normalizes absent-or-null JSON to nil so it marshals as an
// omitted field: the server clears stored state on an explicit null.
func presentJSON(raw json.RawMessage) json.RawMessage {
	if s := strings.TrimSpace(string(raw)); s == "" || s == "null" {
		return nil
	}
	return raw
}

func paywallRecoveryHint(opts paywallAIOptions, checkpointed bool) string {
	if checkpointed {
		return "Progress so far is saved. Continue with: rc paywalls edit --session " + opts.sessionPath
	}
	if opts.createdDraft {
		return "The draft was created. Continue editing it with: rc paywalls edit --session " + opts.sessionPath
	}
	return "Nothing was saved yet. Re-run the command to try again."
}

func paywallRunFailedHint(opts paywallAIOptions, checkpointed bool) string {
	if checkpointed || opts.createdDraft {
		return paywallRecoveryHint(opts, checkpointed)
	}
	return "This looks like a transient failure. Wait a moment and re-run the command to try again."
}

func streamDropError(opts paywallAIOptions, checkpointed bool, err error) error {
	return WithHint(fmt.Errorf("RevenueCat's AI Editor stream ended before the run finished: %w", err), paywallRecoveryHint(opts, checkpointed))
}

func finishPaywallAI(ctx context.Context, rt *Runtime, opts paywallAIOptions, session *paywallAISession, event *paywallai.Event) error {
	applySessionEvent(session, event)
	if err := savePaywallAISession(opts.sessionPath, session); err != nil {
		return err
	}
	// Saved even when the draft PATCH below fails — the screenshot shows
	// what the session file holds.
	screenshots := savePaywallScreenshots(rt, opts.sessionPath, event.ResultScreenshots)
	saved := false
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), aiSaveTimeout)
	defer cancel()
	if err := persistPaywallDesign(saveCtx, rt, session); err != nil {
		var apiErr *api.APIError
		if errors.As(err, &apiErr) && apiErr.Status == 409 {
			rt.Out.Warn("The draft changed while this edit ran, so nothing was saved.")
			rt.Out.Hint("Re-run to have the editor redo the edit on the latest draft:  rc paywalls edit " + session.PaywallID)
		} else {
			rt.Out.Warn("Could not save the design to RevenueCat: " + err.Error())
			rt.Out.Hint("The design is safe in " + opts.sessionPath + " — re-run rc paywalls edit to retry saving.")
		}
	} else {
		saved = true
		// Persisting refreshed the revision and offering from the server;
		// re-save so the next turn starts from them.
		if err := savePaywallAISession(opts.sessionPath, session); err != nil {
			return err
		}
		rt.Out.Success("Design saved to paywall draft " + session.PaywallID)
		if errored := countErroredActivity(event.Activity); errored > 0 {
			rt.Out.Info(fmt.Sprintf("%d editor step(s) errored during the run and were retried by RevenueCat's AI Editor — the saved draft is the complete final state (nothing partial is ever saved).", errored))
		}
		rt.Out.Blank()
		if path, ok := screenshots["light"]; ok {
			rt.Out.Field("Preview", path)
		}
		if path, ok := screenshots["dark"]; ok {
			rt.Out.Field("Preview (dark)", path)
		}
		rt.Out.Field("View it", paywallBuilderURL(session.ProjectID, session.PaywallID))
		rt.Out.Field("Keep designing", "rc paywalls edit --session "+opts.sessionPath)
		if session.Paywall.OfferingID == nil {
			rt.Out.Field("Attach it", "rc paywalls attach "+session.PaywallID+" <offering-id>")
		} else {
			rt.Out.Field("Publish when ready", "rc paywalls publish "+session.PaywallID)
		}
	}
	if rt.Out.IsJSON() {
		return rt.Out.Render(map[string]any{
			"paywall_id":       session.PaywallID,
			"dashboard_url":    paywallBuilderURL(session.ProjectID, session.PaywallID),
			"session_id":       session.SessionID,
			"trace_id":         session.TraceID,
			"session_file":     opts.sessionPath,
			"saved_to_draft":   saved,
			"screenshot_paths": screenshots,
			"activity":         event.Activity,
		})
	}
	return nil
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

// paywallBuilderURL is the dashboard's visual editor for a components
// paywall — the thing to look at after a design turn.
func paywallBuilderURL(projectID, paywallID string) string {
	return dashboardURL(projectID, "paywalls", paywallID, "builder")
}

// persistPaywallDesign PATCHes the designed components onto the RevenueCat
// paywall draft, guarded by the session's own revision: a draft that changed
// outside the session comes back as a 409 instead of being overwritten.
func persistPaywallDesign(ctx context.Context, rt *Runtime, session *paywallAISession) error {
	client, err := rt.API()
	if err != nil {
		return err
	}
	update := api.PaywallDraftUpdate{
		ComponentsConfig:           session.Paywall.ComponentsConfig,
		ComponentsLocalizations:    session.Paywall.ComponentsLocalizations,
		StateDeclarations:          presentJSON(session.Paywall.StateDeclarations),
		DefaultLocale:              session.Paywall.DefaultLocale,
		AutomaticallyScaleFontSize: session.Paywall.AutomaticallyScaleFontSize,
	}
	// Always the session's own revision — refetching a fresh one here would
	// sail past the conflict guard and clobber out-of-band changes.
	update.Revision = *session.Revision
	updated, err := client.Paywalls.UpdateDraft(ctx, session.ProjectID, session.PaywallID, update)
	if err != nil {
		return err
	}
	if updated.Components != nil && updated.Components.Draft != nil && updated.Components.Draft.Revision != nil {
		session.Revision = updated.Components.Draft.Revision
	}
	// Offering attachment can change out-of-band (dashboard); the PATCH
	// response carries current server truth, so refresh it — it drives
	// the attach/publish hint and the editor's product context next turn.
	if updated.OfferingID != "" {
		session.Paywall.OfferingID = &updated.OfferingID
	} else {
		session.Paywall.OfferingID = nil
	}
	return nil
}

func currentDraftRevision(ctx context.Context, client *api.Client, projectID, paywallID string) (int, error) {
	version, err := currentDraftVersion(ctx, client, projectID, paywallID)
	if err != nil {
		return 0, err
	}
	return *version.Revision, nil
}

// currentDraftVersion returns the paywall's draft version (falling back to
// published), guaranteed to carry a revision.
func currentDraftVersion(ctx context.Context, client *api.Client, projectID, paywallID string) (*api.PaywallComponentsVersion, error) {
	paywall, err := client.Paywalls.GetWithComponents(ctx, projectID, paywallID)
	if err != nil {
		return nil, err
	}
	if paywall.Components != nil {
		if d := paywall.Components.Draft; d != nil && d.Revision != nil {
			return d, nil
		}
		if p := paywall.Components.Published; p != nil && p.Revision != nil {
			return p, nil
		}
	}
	// revision is the update PATCH's stale-write token, so error rather than send a bogus 0.
	return nil, fmt.Errorf("paywall %s has no draft or published revision to update against", paywallID)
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

func loadPaywallAISession(rt *Runtime, path string) (*paywallAISession, error) {
	payload, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading session file: %w", err)
	}
	var session paywallAISession
	if err := json.Unmarshal(payload, &session); err != nil {
		return nil, fmt.Errorf("parsing session file %s: %w", path, err)
	}
	if session.ProjectID == "" || session.PaywallID == "" {
		return nil, fmt.Errorf("session file %s is missing project_id or paywall_id", path)
	}
	// The revision is what guards the draft against out-of-band changes;
	// without one the session can't be continued safely.
	if session.Revision == nil {
		rt.Out.Hint("Start fresh session with rc paywalls edit " + session.PaywallID)
		return nil, fmt.Errorf("session file %s has no draft revision", path)
	}
	return &session, nil
}

func savePaywallAISession(path string, session *paywallAISession) error {
	return writeJSONFile(path, session)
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

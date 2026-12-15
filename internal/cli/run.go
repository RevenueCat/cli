package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/config"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/update"
)

// Run is the entrypoint used by cmd/rc/main.go. Wraps cobra.Execute() so we
// can format final errors based on --json — emitting a structured envelope
// for agents and a friendly stderr message (with actionable hint) for humans.
//
// Keeping this here (rather than in main.go) means the JSON error contract
// lives next to the JSON success contract in output.go.
func Run(version string) int {
	if len(os.Args) == 2 && os.Args[1] == update.WorkerArg {
		if check, err := update.Open(); err == nil {
			check.Refresh()
		}
		return 0
	}
	root := NewRootCmd(version)
	cmd, err := root.ExecuteC()
	if err == nil {
		return 0
	}
	// SilentExitError means the command already wrote its output; skip the
	// error envelope so there is only one JSON document on stdout.
	var silent *SilentExitError
	if errors.As(err, &silent) {
		return silent.Code
	}
	// user-cancelled prompt: exit cleanly, not as an error
	if errors.Is(err, huh.ErrUserAborted) {
		if mode, _ := root.PersistentFlags().GetBool("json"); !mode {
			fmt.Fprintln(os.Stderr, output.StyleDim.Render("Cancelled."))
		}
		return 130
	}
	noteProjectClaimed(cmd, err)
	jsonMode, _ := root.PersistentFlags().GetBool("json")
	if jsonMode {
		var advisory *output.UpdateAdvisory
		if cmd != nil && cmd.Context() != nil {
			if rt := RuntimeFrom(cmd.Context()); rt != nil {
				advisory = rt.Out.UpdateAdvisory()
			}
		}
		writeJSONError(os.Stderr, err, advisory)
	} else {
		fmt.Fprintln(os.Stderr, output.StyleError.Render("✗")+" "+output.Sanitize(err.Error()))
		if hint := hintFor(err); hint != "" {
			fmt.Fprintln(os.Stderr, output.StyleDim.Render("Hint: "+hint))
		}
	}
	return ExitCodeFor(err)
}

// noteProjectClaimed drops the profile's pre-claim identity when any command
// learns, through a 401 project_claimed, that a human claimed the project.
func noteProjectClaimed(cmd *cobra.Command, err error) {
	if cmd == nil || cmd.Context() == nil || !api.IsProjectClaimed(err) {
		return
	}
	if rt := RuntimeFrom(cmd.Context()); rt != nil {
		if _, src := rt.Config.Credential(); src == config.SourceClaimable {
			rt.markClaimed()
		}
	}
}

type hintError struct {
	err  error
	hint string
}

func (e *hintError) Error() string { return e.err.Error() }
func (e *hintError) Unwrap() error { return e.err }
func (e *hintError) Hint() string  { return e.hint }

func WithHint(err error, hint string) error {
	if err == nil {
		return nil
	}
	return &hintError{err: err, hint: hint}
}

// hintFor surfaces the actionable next-step text for an error. Pulled out so
// both human stderr and the JSON envelope use the same source of truth.
func hintFor(err error) string {
	// Precedence: an attached hint wins over the fallbacks below.
	var hinted *hintError
	if errors.As(err, &hinted) && hinted.hint != "" {
		return hinted.hint
	}
	var apiErr *api.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Hint()
	}
	if errors.Is(err, ErrNotAuthenticated) {
		return "Run `rc login` or set RC_API_KEY."
	}
	msg := err.Error()
	if strings.Contains(msg, "Additional properties are not allowed") &&
		(strings.Contains(msg, "review_information") || strings.Contains(msg, "subscription_group")) {
		return "review_information and subscription_group_localizations belong inside store_state, not at the desired-state top level or under common."
	}
	return ""
}

// errorEnvelope mirrors the API error shape so agents can use the same parser
// for transport errors and CLI errors. fields:
//
//   - type: stable identifier (resource_missing, unauthorized, usage_error, …)
//   - message: human-readable
//   - exit_code: stable mapping from runtime.go:ExitCodeFor
//   - http_status, request_id, doc_url: present only for API-origin errors
//   - param: the request field the API refused, when it names one
type errorEnvelope struct {
	Type              string `json:"type"`
	Code              string `json:"code,omitempty"`
	Message           string `json:"message"`
	ExitCode          int    `json:"exit_code"`
	HTTPStatus        int    `json:"http_status,omitempty"`
	Param             string `json:"param,omitempty"`
	RequestID         string `json:"request_id,omitempty"`
	DocURL            string `json:"doc_url,omitempty"`
	Hint              string `json:"hint,omitempty"`
	RetryAfterSeconds int    `json:"retry_after_seconds,omitempty"`
}

func writeJSONError(w io.Writer, err error, advisory ...*output.UpdateAdvisory) {
	env := errorEnvelope{
		Message:  err.Error(),
		ExitCode: ExitCodeFor(err),
		Type:     "cli_error",
		Hint:     hintFor(err),
	}
	var apiErr *api.APIError
	if errors.As(err, &apiErr) {
		env.Type = apiErr.Type
		env.Code = apiErr.Code
		env.Message = apiErr.Message
		env.HTTPStatus = apiErr.Status
		env.Param = apiErr.Param
		env.RequestID = apiErr.RequestID
		env.DocURL = apiErr.DocURL
		env.RetryAfterSeconds = apiErr.RetryAfterSeconds
	} else if errors.Is(err, ErrNotAuthenticated) {
		env.Type = "unauthorized"
	} else if uce := (*unknownSubcommandError)(nil); errors.As(err, &uce) {
		env.Type = "unknown_command_error"
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	payload := map[string]any{
		"error":          env,
		"schema_version": 1,
	}
	if len(advisory) > 0 && advisory[0] != nil {
		payload["update"] = advisory[0]
	}
	if encErr := enc.Encode(payload); encErr != nil {
		// Last resort: the envelope failed to encode, but the process is already
		// exiting non-zero — emit a hand-built line so stderr isn't silent.
		fmt.Fprintf(w, "{\"error\":{\"type\":\"cli_error\",\"message\":%q},\"schema_version\":1}\n", err.Error())
	}
}

package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// APIError is the typed error returned for all non-2xx API responses.
//
// Wire shape, learned from real fixtures:
//
//	{
//	  "type": "resource_missing",
//	  "message": "Resource not found",
//	  "doc_url": "https://errors.rev.cat/resource-missing",
//	  "retryable": false,
//	  "object": "error"
//	}
//
// A parameter_error can include "param" to name the request field the API refused.
//
// CLI exit codes are mapped from Type in internal/cli/runtime.go.
type APIError struct {
	Status            int    `json:"-"`
	Type              string `json:"type"`
	Code              string `json:"code,omitempty"`
	Message           string `json:"message"`
	DocURL            string `json:"doc_url,omitempty"`
	Param             string `json:"param,omitempty"`
	Retryable         bool   `json:"retryable,omitempty"`
	RequestID         string `json:"-"`                     // X-Request-Id header, not in body
	RetryAfterSeconds int    `json:"retry_after,omitempty"` // Retry-After header on 429

	// CredentialSource names where the request's credential came from; set by the client, not the wire.
	CredentialSource string `json:"-"`
}

// Error reads like "parameter_error (HTTP 422, param: audience_id): message".
// An error the CLI makes itself has no HTTP status, so it shows none.
func (e *APIError) Error() string {
	var details []string
	if e.Status != 0 {
		details = append(details, fmt.Sprintf("HTTP %d", e.Status))
	}
	if e.Param != "" {
		details = append(details, "param: "+e.Param)
	}
	if len(details) == 0 {
		return fmt.Sprintf("%s: %s", e.Type, e.Message)
	}
	return fmt.Sprintf("%s (%s): %s", e.Type, strings.Join(details, ", "), e.Message)
}

func parseError(resp *http.Response) error {
	body, _ := io.ReadAll(resp.Body)
	e := &APIError{Status: resp.StatusCode, RequestID: resp.Header.Get("X-Request-Id")}
	if json.Unmarshal(body, e) == nil {
		applyOAuthErrorFields(body, e)
	}
	if e.Type == "" && e.Message == "" && e.Code == "" {
		e.Message = fmt.Sprintf("upstream returned a non-JSON response (%s)", http.StatusText(resp.StatusCode))
	}
	if e.Type == "" {
		switch resp.StatusCode {
		case 401, 403:
			e.Type = "unauthorized"
		case 404:
			e.Type = "resource_missing"
		case 429:
			e.Type = "rate_limit_exceeded"
		default:
			e.Type = "http_error"
		}
	}
	if resp.StatusCode == 429 {
		if v := resp.Header.Get("Retry-After"); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				e.RetryAfterSeconds = n
			}
		}
	}
	return e
}

// applyOAuthErrorFields fills Code and Message from an OAuth-style body
// ({"error": "...", "error_description": "..."}), which /oauth2/token returns
// instead of the v2 envelope.
func applyOAuthErrorFields(body []byte, e *APIError) {
	var o struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if json.Unmarshal(body, &o) != nil {
		return
	}
	if e.Code == "" {
		e.Code = o.Error
	}
	if e.Message == "" {
		e.Message = o.ErrorDescription
	}
	if e.Message == "" {
		e.Message = e.Code
	}
}

// Hint returns an actionable next step for the user, given the error type +
// status. Returns empty when nothing useful can be said.
func (e *APIError) Hint() string {
	switch e.Code {
	case ErrorCodeRequiresClaim:
		return "Run `rc auth claim` and give your human the link and code it prints, then retry once the project is claimed."
	case ErrorCodeProjectClaimed:
		return "The project now belongs to its owner. To keep working on it, run `rc auth login --oauth` (they approve in the browser)."
	}
	if scope := MissingScope(e.Message); scope != "" {
		return e.scopeHint(scope)
	}
	msg := strings.ToLower(e.Message)
	if e.Status == http.StatusForbidden && e.Type == "authorization_error" &&
		(e.CredentialSource == "flag" || e.CredentialSource == "env" || e.CredentialSource == "profile") &&
		strings.Contains(msg, "product store state plans") &&
		strings.Contains(msg, "not available for this project") {
		switch e.CredentialSource {
		case "flag":
			return "Omit `--api-key` and unset RC_API_KEY if set, then run `rc login` with browser OAuth. Or ask RevenueCat to enable store-state plan access for this project."
		case "env":
			return "Unset RC_API_KEY and run `rc login` with browser OAuth, or ask RevenueCat to enable store-state plan access for this project."
		default:
			return "Run `rc login` with browser OAuth, or ask RevenueCat to enable store-state plan access for this project."
		}
	}
	switch e.Type {
	case "unauthorized", "authentication_error":
		return e.authHint()
	case "rate_limit_exceeded":
		if e.RetryAfterSeconds > 0 {
			return fmt.Sprintf("Rate limited. Retry after %d seconds.", e.RetryAfterSeconds)
		}
		return "Rate limited. Back off and retry."
	}
	if e.Status >= 500 {
		return "API issue. Retry, or check https://status.revenuecat.com."
	}
	return ""
}

func (e *APIError) credentialSourceNote() string {
	switch e.CredentialSource {
	case "env":
		return " The active credential came from the RC_API_KEY environment variable, which overrides any stored login — unset it (check your shell env, e.g. ~/.zshrc) or point it at a key with the required scope."
	case "flag":
		return " The active credential came from the --api-key flag; pass a key with the required scope, or run `rc login`."
	case "oauth":
		return " Run `rc login` again to refresh your session."
	default:
		return " Run `rc login` again, or set RC_API_KEY to a key with the required scope."
	}
}

func (e *APIError) authHint() string {
	return "Your credential may be revoked, expired, or missing a required scope." + e.credentialSourceNote()
}

func (e *APIError) scopeHint(scope string) string {
	return fmt.Sprintf("The active credential is missing the %q scope.", scope) + e.credentialSourceNote()
}

// scopeTokenRe matches scope identifiers like "project_configuration:read_write".
var scopeTokenRe = regexp.MustCompile(`[A-Za-z0-9_*]+:[A-Za-z0-9_*]+(?::[A-Za-z0-9_*]+)?`)

// MissingScope extracts the scope named in a permission/scope error message, or "" if none.
func MissingScope(msg string) string {
	if msg == "" || !strings.Contains(strings.ToLower(msg), "scope") {
		return ""
	}
	for _, q := range []byte{'`', '"', '\''} {
		if i := strings.IndexByte(msg, q); i >= 0 {
			if j := strings.IndexByte(msg[i+1:], q); j > 0 {
				if cand := strings.TrimSpace(msg[i+1 : i+1+j]); cand != "" {
					return cand
				}
			}
		}
	}
	if m := scopeTokenRe.FindString(msg); m != "" {
		return m
	}
	return ""
}

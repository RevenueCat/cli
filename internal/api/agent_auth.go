package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/revenuecat/cli/internal/httpx"
)

// Grant types for /oauth2/token used by projects started without an account.
const (
	GrantTypeJWTBearer = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	GrantTypeClaim     = "urn:workos:agent-auth:grant-type:claim"
)

type AgentAuthOptions struct {
	BaseURL      string
	UserAgent    string
	ExtraHeaders http.Header
	HTTPClient   *http.Client
}

// AgentAuthService starts a project without an account, swaps its identity
// assertion for short-lived access tokens, and hands the project to a human
// through a claim. None of these calls carry an Authorization header: the
// assertion and claim token travel in the request body.
type AgentAuthService struct {
	baseURL      string
	httpClient   *http.Client
	userAgent    string
	extraHeaders http.Header
}

func NewAgentAuthService(opts AgentAuthOptions) *AgentAuthService {
	hc := opts.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &AgentAuthService{
		baseURL:      strings.TrimRight(opts.BaseURL, "/"),
		httpClient:   hc,
		userAgent:    opts.UserAgent,
		extraHeaders: opts.ExtraHeaders,
	}
}

type AgentIdentityRequest struct {
	Type        string `json:"type"`
	ProjectName string `json:"project_name,omitempty"`
}

type AgentIdentity struct {
	IdentityAssertion  string   `json:"identity_assertion"`
	ClaimToken         string   `json:"claim_token"`
	PreClaimScopes     []string `json:"pre_claim_scopes"`
	PostClaimScopes    []string `json:"post_claim_scopes"`
	ProjectID          string   `json:"project_id"`
	TestStorePublicKey string   `json:"test_store_public_key"`
	ExpiresAt          string   `json:"expires_at"`
	TermsURL           string   `json:"terms_url"`
	NextStep           string   `json:"next_step"`
	// RequiresClaimFor names what the project refuses until it is claimed
	// (e.g. "app_store_apps"). Display only; the server enforces it.
	RequiresClaimFor []string `json:"requires_claim_for"`
}

type AgentToken struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"` // seconds
	Scope       string `json:"scope"`
}

type ClaimAttempt struct {
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"` // seconds
	Interval                int    `json:"interval"`   // seconds between polls
}

type ClaimPollStatus string

const (
	ClaimPending  ClaimPollStatus = "authorization_pending"
	ClaimSlowDown ClaimPollStatus = "slow_down"
	ClaimExpired  ClaimPollStatus = "expired_token"
	ClaimClaimed  ClaimPollStatus = "claimed"
)

// CreateIdentity creates a Test Store project with no account behind it.
func (s *AgentAuthService) CreateIdentity(ctx context.Context, req AgentIdentityRequest) (*AgentIdentity, error) {
	var out AgentIdentity
	if err := s.postJSON(ctx, "/v2/agent/identity", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ExchangeAssertion swaps the identity assertion for a short-lived access token.
func (s *AgentAuthService) ExchangeAssertion(ctx context.Context, assertion string) (*AgentToken, error) {
	var out AgentToken
	if err := s.postForm(ctx, url.Values{
		"grant_type": {GrantTypeJWTBearer},
		"assertion":  {assertion},
	}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// StartClaim opens a claim attempt a human finishes in the dashboard.
func (s *AgentAuthService) StartClaim(ctx context.Context, claimToken, email string) (*ClaimAttempt, error) {
	body := map[string]string{"claim_token": claimToken}
	if email != "" {
		body["email"] = email
	}
	var out ClaimAttempt
	if err := s.postJSON(ctx, "/v2/agent/claim", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PollClaim checks a claim attempt once. A finished claim answers 401
// project_claimed (the pre-claim credential stops working), so that is the
// success signal, not an error.
func (s *AgentAuthService) PollClaim(ctx context.Context, claimToken string) (ClaimPollStatus, error) {
	err := s.postForm(ctx, url.Values{
		"grant_type":  {GrantTypeClaim},
		"claim_token": {claimToken},
	}, nil)
	if err == nil || IsProjectClaimed(err) {
		return ClaimClaimed, nil
	}
	switch ClaimPollStatus(apiErrorCode(err)) {
	case ClaimPending:
		return ClaimPending, nil
	case ClaimSlowDown:
		return ClaimSlowDown, nil
	case ClaimExpired:
		return ClaimExpired, nil
	}
	return "", err
}

func (s *AgentAuthService) postJSON(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return s.post(ctx, path, "application/json", bytes.NewReader(b), out)
}

func (s *AgentAuthService) postForm(ctx context.Context, form url.Values, out any) error {
	return s.post(ctx, "/oauth2/token", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), out)
}

func (s *AgentAuthService) post(ctx context.Context, path, contentType string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	if s.userAgent != "" {
		req.Header.Set("User-Agent", s.userAgent)
	}
	httpx.Apply(req, s.extraHeaders)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return parseError(resp)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

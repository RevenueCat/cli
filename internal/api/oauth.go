package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/revenuecat/cli/internal/httpx"
)

const DefaultOAuthBaseURL = "https://api.revenuecat.com"
const DefaultOAuthClientID = "cmV2ZW51ZWNhdC1jbGk="
const DefaultOAuthScope = "*:*:read_write"

type OAuthOptions struct {
	BaseURL      string
	ClientID     string
	UserAgent    string
	ExtraHeaders http.Header
}

// Browser redirects and the callback server live in the CLI layer because
// they have user-facing side effects.
type OAuthService struct {
	baseURL      string
	clientID     string
	httpClient   *http.Client
	userAgent    string
	extraHeaders http.Header
}

func NewOAuthService(opts OAuthOptions) *OAuthService {
	return &OAuthService{
		baseURL:      strings.TrimRight(opts.BaseURL, "/"),
		clientID:     opts.ClientID,
		userAgent:    opts.UserAgent,
		extraHeaders: opts.ExtraHeaders,
		httpClient:   &http.Client{Timeout: 30 * time.Second},
	}
}

// TokenResponse is the successful response from /oauth2/token.
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"` // seconds
	TokenType    string `json:"token_type"`
}

type ProvisionAccountRequest struct {
	Email                 string `json:"email"`
	Name                  string `json:"name"`
	Password              string `json:"password"`
	MarketingEmailEnabled bool   `json:"marketing_email_enabled"`
}

type LoginResponse struct {
	AuthenticationToken string `json:"authentication_token"`
}

type authorizationResponse struct {
	RedirectURI string `json:"redirect_uri"`
}

// AuthorizeURL builds the /oauth2/authorize URL the user's browser should visit.
// state is a caller-generated random value that the server echoes back; callers
// must verify it in the callback to prevent CSRF.
func (s *OAuthService) AuthorizeURL(redirectURI, challenge, state string) string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {s.clientID},
		"redirect_uri":          {redirectURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"scope":                 {DefaultOAuthScope},
		"state":                 {state},
	}
	return s.baseURL + "/oauth2/authorize?" + q.Encode()
}

// GenerateState returns a random URL-safe string suitable for use as the OAuth
// state parameter.
func GenerateState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ExchangeCode exchanges an authorization code for tokens.
func (s *OAuthService) ExchangeCode(ctx context.Context, code, redirectURI, verifier string) (*TokenResponse, error) {
	return s.postToken(ctx, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {s.clientID},
		"code_verifier": {verifier},
	})
}

func (s *OAuthService) ProvisionAccount(ctx context.Context, account ProvisionAccountRequest) error {
	return s.postJSON(ctx, "/v1/developers/provision-account", "", account, nil)
}

func (s *OAuthService) Login(ctx context.Context, email, password string) (*LoginResponse, error) {
	var response LoginResponse
	err := s.postJSON(ctx, "/v1/developers/login", "", map[string]string{
		"email": email, "password": password,
	}, &response)
	if err != nil {
		return nil, err
	}
	if response.AuthenticationToken == "" {
		return nil, fmt.Errorf("login response did not include an authentication token")
	}
	return &response, nil
}

func (s *OAuthService) AuthorizeWithLoginToken(ctx context.Context, loginToken, redirectURI, challenge, state string) (string, error) {
	query := url.Values{
		"response_type":         {"code"},
		"client_id":             {s.clientID},
		"redirect_uri":          {redirectURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"scope":                 {DefaultOAuthScope},
		"state":                 {state},
	}
	var response authorizationResponse
	if err := s.postJSON(ctx, "/v1/developers/me/oauth-authorize?"+query.Encode(), loginToken, map[string]bool{"confirm": true}, &response); err != nil {
		return "", err
	}

	redirect, err := url.Parse(response.RedirectURI)
	if err != nil {
		return "", fmt.Errorf("invalid authorization redirect: %w", err)
	}
	expected, err := url.Parse(redirectURI)
	if err != nil {
		return "", fmt.Errorf("invalid callback URL: %w", err)
	}
	if redirect.Scheme != expected.Scheme || redirect.Host != expected.Host || redirect.Path != expected.Path {
		return "", fmt.Errorf("authorization redirect did not match the local callback")
	}
	if redirect.Query().Get("state") != state {
		return "", fmt.Errorf("authorization state mismatch")
	}
	code := redirect.Query().Get("code")
	if code == "" {
		return "", fmt.Errorf("authorization redirect did not include a code")
	}
	return code, nil
}

func (s *OAuthService) LogoutLoginToken(ctx context.Context, loginToken string) error {
	return s.postJSON(ctx, "/v1/developers/logout", loginToken, struct{}{}, nil)
}

// Refresh exchanges a refresh token for a new token pair.
func (s *OAuthService) Refresh(ctx context.Context, refreshToken string) (*TokenResponse, error) {
	return s.postToken(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {s.clientID},
	})
}

func (s *OAuthService) postToken(ctx context.Context, body url.Values) (*TokenResponse, error) {
	var tr TokenResponse
	if err := s.postForm(ctx, body, &tr); err != nil {
		return nil, err
	}
	return &tr, nil
}

func (s *OAuthService) postForm(ctx context.Context, form url.Values, out any) error {
	return s.post(ctx, "/oauth2/token", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), nil, out)
}

// postJSON calls the developer endpoints, which require X-Requested-With and
// take the temporary login token as a bearer.
func (s *OAuthService) postJSON(ctx context.Context, path, bearerToken string, body, destination any) error {
	headers := http.Header{"X-Requested-With": {"XMLHttpRequest"}}
	if bearerToken != "" {
		headers.Set("Authorization", "Bearer "+bearerToken)
	}
	return s.postJSONWith(ctx, path, headers, body, destination)
}

func (s *OAuthService) postJSONWith(ctx context.Context, path string, headers http.Header, body, destination any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return s.post(ctx, path, "application/json", bytes.NewReader(encoded), headers, destination)
}

// post is the one request path for every OAuthService call. A non-2xx answer
// comes back as a typed *APIError, so callers branch on its Code.
func (s *OAuthService) post(ctx context.Context, path, contentType string, body io.Reader, headers http.Header, destination any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header[k] = v
	}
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
	if destination == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(destination); err != nil {
		return fmt.Errorf("decoding response: %w", err)
	}
	return nil
}

// GeneratePKCE returns a (verifier, challenge) pair for the S256 method.
// verifier is 43 URL-safe chars; challenge is BASE64URL(SHA256(verifier)).
func GeneratePKCE() (verifier, challenge string, err error) {
	b := make([]byte, 32) // 32 bytes → 43 base64url chars (no padding)
	if _, err = rand.Read(b); err != nil {
		return
	}
	verifier = base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(h[:])
	return
}

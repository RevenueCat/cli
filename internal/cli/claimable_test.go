package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/config"
)

const (
	testAssertion  = "eyJhbGciOi.assertion-secret.sig"
	testClaimToken = "rcclm_projclaim1.nonce-secret"
)

// claimServer fakes the identity, token, claim and v2 endpoints. pollReplies
// are served in order to claim-grant polls.
type claimServer struct {
	t           *testing.T
	mu          sync.Mutex
	requests    []string
	exchanges   int
	tokenSeq    int
	pollReplies []func(w http.ResponseWriter)
	apps        func(w http.ResponseWriter, r *http.Request)
	identityReq map[string]any
	auths       []string
	// requiresClaimFor is the raw JSON list the identity endpoint returns;
	// empty leaves the field out, like servers that don't send it yet.
	requiresClaimFor string
	claimReq         map[string]any
	headers          http.Header
	// claimed makes the assertion exchange answer project_claimed, as the
	// server does once a human has claimed the project.
	claimed bool
}

func newClaimServer(t *testing.T) *claimServer {
	t.Helper()
	cs := &claimServer{t: t}
	srv := httptest.NewServer(http.HandlerFunc(cs.serve))
	t.Cleanup(srv.Close)
	t.Setenv("RC_OAUTH_BASE_URL", srv.URL)
	t.Setenv("RC_CONFIG_DIR", t.TempDir())
	t.Setenv("RC_BASE_URL", srv.URL+"/v2")
	t.Setenv("RC_API_KEY", "")
	t.Setenv("RC_PROJECT_ID", "")
	t.Setenv("RC_PROFILE", "")
	t.Setenv("RC_HEADERS", "X-Test-Route: claim")
	return cs
}

func noSleep(context.Context, time.Duration) error { return nil }

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func (cs *claimServer) serve(w http.ResponseWriter, r *http.Request) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.requests = append(cs.requests, r.Method+" "+r.URL.Path)
	cs.headers = r.Header.Clone()
	switch r.URL.Path {
	case "/v2/agent/identity":
		_ = json.NewDecoder(r.Body).Decode(&cs.identityReq)
		writeJSON(w, http.StatusCreated, `{"identity_assertion":"`+testAssertion+`","claim_token":"`+testClaimToken+`",
			"pre_claim_scopes":["a","b","c","d","e","f"],"post_claim_scopes":[],"project_id":"projclaim1",
			"test_store_public_key":"test_pubkey","expires_at":"`+time.Now().Add(72*time.Hour).UTC().Format(time.RFC3339)+`",
			"terms_url":"https://example.com/terms","next_step":"build"`+cs.requiresClaimForField()+`}`)
	case "/oauth2/token":
		if err := r.ParseForm(); err != nil {
			cs.t.Errorf("parse form: %v", err)
			return
		}
		switch r.Form.Get("grant_type") {
		case api.GrantTypeJWTBearer:
			if r.Form.Get("assertion") != testAssertion {
				cs.t.Errorf("assertion = %q", r.Form.Get("assertion"))
			}
			cs.exchanges++
			if cs.claimed {
				replyClaimed(w)
				return
			}
			cs.tokenSeq++
			writeJSON(w, http.StatusOK, `{"access_token":"at-`+string(rune('0'+cs.tokenSeq))+`","token_type":"Bearer","expires_in":900,"scope":"a b"}`)
		case api.GrantTypeClaim:
			if r.Form.Get("claim_token") != testClaimToken {
				cs.t.Errorf("claim_token = %q", r.Form.Get("claim_token"))
			}
			if len(cs.pollReplies) == 0 {
				cs.t.Errorf("unexpected claim poll")
				replyExpired(w)
				return
			}
			next := cs.pollReplies[0]
			cs.pollReplies = cs.pollReplies[1:]
			next(w)
		default:
			cs.t.Errorf("unexpected grant_type %q", r.Form.Get("grant_type"))
		}
	case "/v2/agent/claim":
		_ = json.NewDecoder(r.Body).Decode(&cs.claimReq)
		writeJSON(w, http.StatusOK, `{"user_code":"482913","verification_uri":"https://app.example.com/claim",
			"verification_uri_complete":"https://app.example.com/claim?attempt=ca_projclaim1.x","expires_in":600,"interval":5}`)
	case "/v2/projects":
		cs.auths = append(cs.auths, r.Header.Get("Authorization"))
		writeJSON(w, http.StatusOK, `{"items":[],"object":"list","next_page":null}`)
	case "/v2/projects/projclaim1/apps":
		cs.auths = append(cs.auths, r.Header.Get("Authorization"))
		if cs.apps != nil {
			cs.apps(w, r)
			return
		}
		writeJSON(w, http.StatusOK, `{"items":[],"object":"list","next_page":null}`)
	default:
		http.Error(w, "unexpected "+r.URL.Path, http.StatusNotFound)
	}
}

func (cs *claimServer) requiresClaimForField() string {
	if cs.requiresClaimFor == "" {
		return ""
	}
	return `,"requires_claim_for":` + cs.requiresClaimFor
}

func replyPending(w http.ResponseWriter) {
	writeJSON(w, http.StatusBadRequest, `{"error":"authorization_pending"}`)
}

func replySlowDown(w http.ResponseWriter) {
	writeJSON(w, http.StatusBadRequest, `{"error":"slow_down"}`)
}

func replyClaimed(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnauthorized, `{"code":"project_claimed","error":"project_claimed","error_description":"This project was claimed. Ask its owner for an API key.","message":"This project was claimed. Ask its owner for an API key.","type":"authentication_error"}`)
}

func replyExpired(w http.ResponseWriter) {
	writeJSON(w, http.StatusBadRequest, `{"error":"expired_token","error_description":"No claim is in progress. Start one first."}`)
}

// runRC runs rc with polling waits skipped.
func runRC(t *testing.T, args ...string) (stdout, stderr string, cmd *cobra.Command, err error) {
	t.Helper()
	return runRCWithSleep(t, noSleep, args...)
}

func runRCWithSleep(t *testing.T, sleep sleepFunc, args ...string) (stdout, stderr string, cmd *cobra.Command, err error) {
	t.Helper()
	var out, errb bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(args)
	cmd, err = root.ExecuteContextC(context.WithValue(context.Background(), sleepKey{}, sleep))
	return out.String(), errb.String(), cmd, err
}

func loadProfile(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.LoadStored("")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// seedClaimable saves an unclaimed project the way projects create
// --claimable leaves it, before its first token exchange.
func seedClaimable(t *testing.T, mutate func(*config.ClaimableIdentity)) {
	t.Helper()
	ci := &config.ClaimableIdentity{
		ProjectID:         "projclaim1",
		ExpiresAt:         time.Now().Add(71*time.Hour + 30*time.Minute),
		IdentityAssertion: testAssertion,
		ClaimToken:        testClaimToken,
	}
	if mutate != nil {
		mutate(ci)
	}
	cfg := &config.Config{ProjectID: "projclaim1", TokenType: "oauth", AuthSource: config.AuthOriginClaimable, Claimable: ci}
	if err := config.Save("", cfg); err != nil {
		t.Fatal(err)
	}
}

// seedClaimed saves a profile whose project a human has claimed.
func seedClaimed(t *testing.T) {
	t.Helper()
	if err := config.Save("", &config.Config{ProjectID: "projclaim1", ClaimedProjectID: "projclaim1"}); err != nil {
		t.Fatal(err)
	}
}

func assertNoSecrets(t *testing.T, output string) {
	t.Helper()
	for _, secret := range []string{testAssertion, testClaimToken, "at-1", "at-2"} {
		if strings.Contains(output, secret) {
			t.Errorf("output leaked %q:\n%s", secret, output)
		}
	}
}

func TestProjectsCreateClaimable_StoresIdentityOwnerOnlyAndNeverPrintsSecrets(t *testing.T) {
	cs := newClaimServer(t)
	cs.requiresClaimFor = `["app_store_apps","play_store_apps","store_credentials","webhooks","integrations","custom_domains"]`

	stdout, stderr, _, err := runRC(t, "projects", "create", "--claimable", "--name", "Habit Tracker", "--no-input")
	if err != nil {
		t.Fatalf("projects create --claimable: %v\n%s", err, stderr)
	}
	assertNoSecrets(t, stdout+stderr)
	for _, want := range []string{
		"Created test project Habit Tracker (projclaim1)",
		"Nothing reaches a real store before the claim",
		"Needs a claim first:  App Store apps, Play Store apps, store credentials, webhooks, integrations, custom domains",
		"When your human is ready:  rc auth claim",
		"--public-api-key test_pubkey --yes",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("human output missing %q:\n%s", want, stderr)
		}
	}
	if cs.identityReq["type"] != "anonymous" || cs.identityReq["project_name"] != "Habit Tracker" {
		t.Errorf("identity request = %v", cs.identityReq)
	}
	if cs.headers.Get("X-Test-Route") != "claim" {
		t.Error("RC_HEADERS were not forwarded to the claimable endpoints")
	}

	info, err := os.Stat(filepath.Join(os.Getenv("RC_CONFIG_DIR"), "default.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("profile mode = %o, want 600", info.Mode().Perm())
	}
	cfg := loadProfile(t)
	ci := cfg.Claimable
	if ci == nil || ci.IdentityAssertion != testAssertion || ci.ClaimToken != testClaimToken || ci.TestStorePublicKey != "test_pubkey" {
		t.Fatalf("claimable identity not stored: %+v", ci)
	}
	if cfg.TokenType != "oauth" || cfg.AuthSource != config.AuthOriginClaimable || cfg.AccessToken != "at-1" || cfg.RefreshToken != "" {
		t.Errorf("exchanged token should sit in the OAuth slot marked claimable: type=%q source=%q token=%q", cfg.TokenType, cfg.AuthSource, cfg.AccessToken)
	}
	if cfg.ProjectID != "projclaim1" {
		t.Errorf("active project = %q, want projclaim1", cfg.ProjectID)
	}
}

func TestProjectsCreateClaimable_JSON(t *testing.T) {
	cs := newClaimServer(t)
	cs.requiresClaimFor = `["app_store_apps","play_store_apps","store_credentials","webhooks","integrations"]`
	stdout, stderr, _, err := runRC(t, "projects", "create", "--claimable", "--name", "Habit Tracker", "--json", "--no-input")
	if err != nil {
		t.Fatalf("projects create --claimable: %v\n%s", err, stderr)
	}
	assertNoSecrets(t, stdout+stderr)
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	if env.Data["project_id"] != "projclaim1" || env.Data["status"] != "unclaimed" || env.Data["expires_at"] == "" {
		t.Errorf("init JSON = %v", env.Data)
	}
	got, _ := json.Marshal(env.Data["requires_claim_for"])
	if string(got) != `["app_store_apps","play_store_apps","store_credentials","webhooks","integrations"]` {
		t.Errorf("requires_claim_for = %s", got)
	}
}

func TestProjectsCreateClaimable_RefusesProfileWithCredential(t *testing.T) {
	cs := newClaimServer(t)
	if err := config.Save("", &config.Config{APIKey: "sk_existing"}); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := runRC(t, "projects", "create", "--claimable", "--name", "Habit Tracker", "--no-input")
	if err == nil || !strings.Contains(err.Error(), "already has a credential") {
		t.Fatalf("err = %v, want refusal", err)
	}
	if !strings.Contains(hintFor(err), "--profile") {
		t.Errorf("hint = %q, want a --profile suggestion", hintFor(err))
	}
	if len(cs.requests) != 0 {
		t.Errorf("refusal still called the server: %v", cs.requests)
	}
}

func TestClaimable_CommandsUseExchangedTokenAndRefreshWhenExpired(t *testing.T) {
	cs := newClaimServer(t)
	var auths []string
	cs.apps = func(w http.ResponseWriter, r *http.Request) {
		auths = append(auths, r.Header.Get("Authorization"))
		writeJSON(w, http.StatusOK, `{"items":[],"object":"list","next_page":null}`)
	}
	seedClaimable(t, nil)

	for range 2 {
		if _, stderr, _, err := runRC(t, "apps", "list", "--json"); err != nil {
			t.Fatalf("apps list: %v\n%s", err, stderr)
		}
	}
	if cs.exchanges != 1 {
		t.Errorf("exchanges = %d, want 1 (second run reuses the cached token)", cs.exchanges)
	}

	cfg := loadProfile(t)
	cfg.TokenExpiresAt = time.Now().Add(-time.Minute)
	if err := config.Save("", cfg); err != nil {
		t.Fatal(err)
	}
	if _, stderr, _, err := runRC(t, "apps", "list", "--json"); err != nil {
		t.Fatalf("apps list after expiry: %v\n%s", err, stderr)
	}
	if cs.exchanges != 2 {
		t.Errorf("exchanges = %d, want 2 after the token expired", cs.exchanges)
	}
	want := []string{"Bearer at-1", "Bearer at-1", "Bearer at-2"}
	if strings.Join(auths, ",") != strings.Join(want, ",") {
		t.Errorf("Authorization headers = %v, want %v", auths, want)
	}
}

func TestAuthClaim_PollsThroughPendingAndSlowDownUntilClaimed(t *testing.T) {
	cs := newClaimServer(t)
	cs.pollReplies = []func(http.ResponseWriter){replyPending, replySlowDown, replyPending, replyClaimed}
	var waits []time.Duration
	recordWait := func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}
	seedClaimable(t, nil)

	stdout, stderr, _, err := runRCWithSleep(t, recordWait, "auth", "claim", "--email", "dev@example.com")
	if err != nil {
		t.Fatalf("claim: %v\n%s", err, stderr)
	}
	assertNoSecrets(t, stdout+stderr)
	for _, want := range []string{
		"open https://app.example.com/claim?attempt=ca_projclaim1.x and enter 482913  · valid 10 minutes; if it expires, run `rc auth claim` again",
		"Waiting for the claim...",
		"Project projclaim1 was claimed.",
		"The project is now owned by your human",
		"rc auth login --oauth",
		"rc auth login --api-key",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("output missing %q:\n%s", want, stderr)
		}
	}
	if cs.claimReq["email"] != "dev@example.com" || cs.claimReq["claim_token"] != testClaimToken {
		t.Errorf("claim request = %v", cs.claimReq)
	}
	wantWaits := []time.Duration{5 * time.Second, 5 * time.Second, 10 * time.Second, 10 * time.Second}
	if len(waits) != len(wantWaits) {
		t.Fatalf("waits = %v, want %v", waits, wantWaits)
	}
	for i := range waits {
		if waits[i] != wantWaits[i] {
			t.Errorf("waits = %v, want %v (slow_down adds 5s)", waits, wantWaits)
			break
		}
	}
	assertClaimed(t)

	_, _, _, err = runRC(t, "apps", "list")
	if !errorsIsClaimed(err) {
		t.Errorf("command after claim: err = %v, want ErrProjectClaimed", err)
	}
}

func errorsIsClaimed(err error) bool {
	return err != nil && ExitCodeFor(err) == 4 && strings.Contains(err.Error(), "claimed")
}

// assertClaimed checks the profile switched to claimed: the identity and its
// token are gone, and only the project ID is left for the next login.
func assertClaimed(t *testing.T) {
	t.Helper()
	cfg := loadProfile(t)
	if cfg.Claimable != nil || cfg.ClaimedProjectID != "projclaim1" || cfg.AccessToken != "" || cfg.TokenType != "" || cfg.AuthSource != "" {
		t.Errorf("profile should hold only the claimed project: claimable=%+v claimed=%q token=%q type=%q source=%q",
			cfg.Claimable, cfg.ClaimedProjectID, cfg.AccessToken, cfg.TokenType, cfg.AuthSource)
	}
}

func TestAuthClaim_ExpiredCodeSuggestsAnotherClaim(t *testing.T) {
	cs := newClaimServer(t)
	cs.pollReplies = []func(http.ResponseWriter){replyPending, replyExpired}
	seedClaimable(t, nil)

	_, stderr, _, err := runRC(t, "auth", "claim")
	var silent *SilentExitError
	if !errors.As(err, &silent) || silent.Code != 1 {
		t.Fatalf("err = %v, want exit 1 after the expiry is reported\n%s", err, stderr)
	}
	for _, want := range []string{"The claim code expired before the project was claimed.", "Start a new one:  rc auth claim"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("output missing %q:\n%s", want, stderr)
		}
	}
	ci := loadProfile(t).Claimable
	if ci == nil || ci.ClaimToken != testClaimToken || ci.PendingClaim != nil {
		t.Errorf("expiry should keep the identity and drop the attempt: %+v", ci)
	}
}

// jsonLines decodes stdout as one {data, schema_version} envelope per line
// and returns each line's data.
func jsonLines(t *testing.T, stdout string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		var env struct {
			Data          map[string]any `json:"data"`
			SchemaVersion int            `json:"schema_version"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			t.Fatalf("line is not one JSON object: %v\n%q\nfull stdout:\n%s", err, line, stdout)
		}
		if env.SchemaVersion != 1 || env.Data == nil {
			t.Fatalf("line is not a {data, schema_version} envelope: %q", line)
		}
		out = append(out, env.Data)
	}
	return out
}

func TestAuthClaim_NoWaitThenWait(t *testing.T) {
	cs := newClaimServer(t)
	seedClaimable(t, nil)

	stdout, stderr, _, err := runRC(t, "auth", "claim", "--no-wait", "--json")
	if err != nil {
		t.Fatalf("claim --no-wait: %v\n%s", err, stderr)
	}
	if stderr != "" {
		t.Errorf("--json printed plain text on stderr:\n%s", stderr)
	}
	lines := jsonLines(t, stdout)
	if len(lines) != 1 {
		t.Fatalf("want 1 JSON line, got %d:\n%s", len(lines), stdout)
	}
	got := lines[0]
	if got["status"] != "pending" || got["project_id"] != "projclaim1" || got["user_code"] != "482913" ||
		got["verification_uri_complete"] != "https://app.example.com/claim?attempt=ca_projclaim1.x" || got["expires_at"] == nil {
		t.Errorf("pending line = %v", got)
	}
	for _, r := range cs.requests {
		if r == "POST /oauth2/token" {
			t.Errorf("--no-wait polled: %v", cs.requests)
		}
	}

	cs.requests = nil
	cs.pollReplies = []func(http.ResponseWriter){replyPending, replyClaimed}
	stdout, stderr, _, err = runRC(t, "auth", "claim", "--wait", "--json")
	if err != nil {
		t.Fatalf("claim --wait: %v\n%s", err, stderr)
	}
	if strings.Contains(strings.Join(cs.requests, ","), "/v2/agent/claim") {
		t.Errorf("--wait started a new claim: %v", cs.requests)
	}
	if stderr != "" {
		t.Errorf("--json printed plain text on stderr:\n%s", stderr)
	}
	lines = jsonLines(t, stdout)
	if len(lines) != 2 || lines[0]["status"] != "pending" || lines[0]["user_code"] != "482913" ||
		lines[1]["status"] != "claimed" || lines[1]["project_id"] != "projclaim1" || lines[1]["next"] != "rc auth login --oauth" {
		t.Errorf("--wait --json lines = %v", lines)
	}
}

func TestAuthClaim_JSONExpiredLine(t *testing.T) {
	cs := newClaimServer(t)
	cs.pollReplies = []func(http.ResponseWriter){replyExpired}
	seedClaimable(t, nil)

	stdout, stderr, _, err := runRC(t, "auth", "claim", "--json")
	var silent *SilentExitError
	if !errors.As(err, &silent) || silent.Code != 1 {
		t.Fatalf("err = %v, want a silent exit 1 (the JSON line is the whole output)", err)
	}
	if stderr != "" {
		t.Errorf("--json printed plain text on stderr:\n%s", stderr)
	}
	lines := jsonLines(t, stdout)
	if len(lines) != 2 || lines[0]["status"] != "pending" ||
		lines[1]["status"] != "expired" || lines[1]["project_id"] != "projclaim1" || lines[1]["next"] != "rc auth claim" {
		t.Errorf("lines = %v", lines)
	}
}

func TestRequiresClaim_PrintsServerMessageAndClaimHint(t *testing.T) {
	cs := newClaimServer(t)
	cs.apps = func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusForbidden, `{"type":"authorization_error","code":"requires_claim","message":"This needs a claimed project. Start a claim with POST /v2/agent/claim and ask your human to finish it."}`)
	}
	seedClaimable(t, nil)

	_, _, _, err := runRC(t, "apps", "list")
	if !api.IsRequiresClaim(err) {
		t.Fatalf("err = %v, want requires_claim", err)
	}
	if !strings.Contains(err.Error(), "This needs a claimed project.") {
		t.Errorf("message = %q", err.Error())
	}
	if !strings.Contains(hintFor(err), "rc auth claim") {
		t.Errorf("hint = %q", hintFor(err))
	}
	var buf bytes.Buffer
	writeJSONError(&buf, err)
	if !strings.Contains(buf.String(), `"code": "requires_claim"`) {
		t.Errorf("JSON error lacks the code:\n%s", buf.String())
	}
	if loadProfile(t).Claimable == nil {
		t.Error("requires_claim must not drop the identity")
	}
}

// A claim made while the access token is still valid surfaces as the API's
// project_claimed error; auth status then learns of it through the exchange.
func TestProjectClaimed_StatusLearnsOfTheClaim(t *testing.T) {
	cs := newClaimServer(t)
	seedClaimable(t, nil)
	if _, stderr, _, err := runRC(t, "apps", "list", "--json"); err != nil {
		t.Fatalf("apps list: %v\n%s", err, stderr)
	}

	cs.claimed = true
	cs.apps = func(w http.ResponseWriter, _ *http.Request) { replyClaimed(w) }
	_, _, _, err := runRC(t, "apps", "list")
	if !api.IsProjectClaimed(err) {
		t.Fatalf("err = %v, want project_claimed", err)
	}
	if !strings.Contains(err.Error(), "This project was claimed.") || !strings.Contains(hintFor(err), "rc auth login --oauth") {
		t.Errorf("message/hint = %q / %q", err.Error(), hintFor(err))
	}

	stdout, stderr, _, err := runRC(t, "auth", "status", "--json")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, stderr)
	}
	var env struct {
		Data struct {
			Authenticated bool        `json:"authenticated"`
			Claim         claimReport `json:"claim"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	if env.Data.Authenticated || env.Data.Claim.Status != "claimed" || env.Data.Claim.ProjectID != "projclaim1" || env.Data.Claim.Next != "rc auth login --oauth" {
		t.Errorf("status after claim = %s", stdout)
	}
	assertClaimed(t)
}

func TestProjectClaimed_DuringTokenExchangeClearsIdentity(t *testing.T) {
	newClaimServer(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { replyClaimed(w) }))
	t.Cleanup(srv.Close)
	t.Setenv("RC_OAUTH_BASE_URL", srv.URL)
	seedClaimable(t, nil)

	stdout, stderr, _, err := runRC(t, "auth", "status")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "Project projclaim1 was claimed.") {
		t.Errorf("status output:\n%s%s", stdout, stderr)
	}
	assertClaimed(t)
}

func TestAuthStatus_UnclaimedShowsTimeLeft(t *testing.T) {
	newClaimServer(t)
	seedClaimable(t, nil)

	_, stderr, _, err := runRC(t, "auth", "status")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, stderr)
	}
	for _, want := range []string{"Logged in (profile: default)", "the access token of the unclaimed project in this profile",
		"projclaim1", "unclaimed, deleted in 71 hours unless claimed", "When your human is ready:  rc auth claim"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("status output missing %q:\n%s", want, stderr)
		}
	}
	assertNoSecrets(t, stderr)

	stdout, _, _, err := runRC(t, "auth", "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	claim, _ := env.Data["claim"].(map[string]any)
	if env.Data["authenticated"] != true || env.Data["credential_source"] != "oauth" || env.Data["auth_origin"] != "claimable" ||
		claim["status"] != "unclaimed" || claim["project_id"] != "projclaim1" || claim["project_expires_at"] == nil {
		t.Errorf("status JSON = %s", stdout)
	}
	assertNoSecrets(t, stdout)
}

func TestUntilText(t *testing.T) {
	if got := untilText(time.Now().Add(600 * time.Second)); got != "10 minutes" {
		t.Errorf("untilText(10m) = %q", got)
	}
}

func TestAuthStatus_ShowsPendingCodeUnspaced(t *testing.T) {
	newClaimServer(t)
	seedClaimable(t, func(ci *config.ClaimableIdentity) {
		ci.PendingClaim = &config.PendingClaim{UserCode: "181726", VerificationURIComplete: "https://app.example.com/claim?attempt=ca_x", ExpiresAt: time.Now().Add(10 * time.Minute)}
	})
	_, stderr, _, err := runRC(t, "auth", "status")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "enter 181726") || strings.Contains(stderr, "181 726") {
		t.Errorf("status should show the code unspaced:\n%s", stderr)
	}
}

func TestProjectsCreateClaimable_RequiresName(t *testing.T) {
	cs := newClaimServer(t)
	_, _, _, err := runRC(t, "projects", "create", "--claimable", "--no-input")
	if err == nil {
		t.Fatal("want an error without --name")
	}
	if len(cs.requests) != 0 {
		t.Errorf("created a project without a name: %v", cs.requests)
	}
}

func TestNotLoggedIn_OffersSignupAndClaimable(t *testing.T) {
	newClaimServer(t)
	_, _, _, err := runRC(t, "apps", "list", "--no-input")
	if !errors.Is(err, ErrNotAuthenticated) {
		t.Fatalf("err = %v, want not authenticated", err)
	}
	hint := hintFor(err)
	for _, want := range []string{"rc auth login", "rc auth signup", "rc projects create --claimable --name <name>"} {
		if !strings.Contains(hint, want) {
			t.Errorf("hint lacks %q: %q", want, hint)
		}
	}
}

func TestSetupHandback_OffersClaimableWhenLoggedOut(t *testing.T) {
	note := setupAuthHandbackNote(false)
	for _, want := range []string{"rc auth signup", "rc projects create --claimable", "rc auth claim"} {
		if !strings.Contains(note, want) {
			t.Errorf("setup note lacks %q:\n%s", want, note)
		}
	}
	if setupAuthHandbackNote(true) != "" {
		t.Error("a logged-in setup should get no auth note")
	}
}

func TestProjectsCreate_NoLoginHintsAtClaimable(t *testing.T) {
	cs := newClaimServer(t)
	_, _, _, err := runRC(t, "projects", "create", "--name", "Acme App", "--no-input")
	if !errors.Is(err, ErrNotAuthenticated) || ExitCodeFor(err) != 4 {
		t.Fatalf("err = %v (exit %d), want not authenticated with exit 4", err, ExitCodeFor(err))
	}
	hint := hintFor(err)
	if !strings.Contains(hint, "rc projects create --claimable --name <name>") || !strings.Contains(hint, "rc auth login") {
		t.Errorf("hint = %q", hint)
	}
	var buf bytes.Buffer
	writeJSONError(&buf, err)
	if !strings.Contains(buf.String(), "--claimable") {
		t.Errorf("JSON error lacks the hint:\n%s", buf.String())
	}
	if len(cs.requests) != 0 {
		t.Errorf("unexpected requests: %v", cs.requests)
	}
}

// Claimable projects stay experimental until the server side ships: the flag
// and `auth claim` are hidden from help and the flag from the schema, but both
// still run, and `rc commands` lists `auth claim` marked experimental.
func TestClaimable_HiddenAsExperimental(t *testing.T) {
	root := NewRootCmd("test")
	create, _, err := root.Find([]string{"projects", "create"})
	if err != nil {
		t.Fatal(err)
	}
	if f := create.Flags().Lookup("claimable"); f == nil || !f.Hidden {
		t.Error("--claimable should exist and be hidden")
	}
	b, _ := json.Marshal(commandSchema(create))
	if strings.Contains(string(b), `"name":"claimable"`) {
		t.Errorf("--claimable should stay out of the projects create schema:\n%s", b)
	}
	if init, _, _ := root.Find([]string{"init"}); init != root {
		t.Error("rc init should no longer exist")
	}

	claim, _, err := root.Find([]string{"auth", "claim"})
	if err != nil {
		t.Fatal(err)
	}
	if !isExperimental(claim) {
		t.Error("auth claim should carry surface: experimental")
	}
	curateSurface(root, false)
	if !claim.Hidden {
		t.Error("auth claim should be hidden from `rc auth --help`")
	}
	curateSurface(root, true)
	if claim.Hidden {
		t.Error("`rc --all` should reveal auth claim")
	}
	auth, _, _ := root.Find([]string{"auth"})
	b, _ = json.Marshal(commandSchema(auth))
	if !strings.Contains(string(b), `"experimental":true`) {
		t.Errorf("auth schema should list claim as experimental:\n%s", b)
	}
}

func TestHelp_PointsAgentsAtClaimableProjects(t *testing.T) {
	newClaimServer(t)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--help"}, "rc projects create --claimable --name <name>   start without one, your human claims it later"},
		{[]string{"--no-color"}, "rc projects create --claimable --name <name>   start without one, your human claims it later"},
		{[]string{"--no-color"}, "rc auth signup                                 make one now"},
		{[]string{"auth", "--help"}, "rc projects create --claimable --name <name>   start without one"},
		{[]string{"auth", "signup", "--help"}, "Not ready to make an account"},
		{[]string{"apps", "create", "--help"}, "run `rc auth claim` first"},
	}
	for _, tc := range cases {
		stdout, _, _, err := runRC(t, tc.args...)
		if err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if !strings.Contains(stdout, tc.want) {
			t.Errorf("rc %s missing %q:\n%s", strings.Join(tc.args, " "), tc.want, stdout)
		}
	}
}

func TestProjectsCreateClaimable_WithoutRequiresClaimForOmitsTheList(t *testing.T) {
	newClaimServer(t)
	_, stderr, _, err := runRC(t, "projects", "create", "--claimable", "--name", "Habit Tracker", "--no-input")
	if err != nil {
		t.Fatalf("projects create --claimable: %v\n%s", err, stderr)
	}
	if strings.Contains(stderr, "Needs a claim first") {
		t.Errorf("no server list, so no line:\n%s", stderr)
	}
	if !strings.Contains(stderr, "Nothing reaches a real store before the claim.") {
		t.Errorf("rest of the notice missing:\n%s", stderr)
	}

	t.Setenv("RC_CONFIG_DIR", t.TempDir())
	stdout, stderr, _, err := runRC(t, "projects", "create", "--claimable", "--name", "Habit Tracker", "--json", "--no-input")
	if err != nil {
		t.Fatalf("projects create --claimable --json: %v\n%s", err, stderr)
	}
	if strings.Contains(stdout, "requires_claim_for") {
		t.Errorf("JSON should omit requires_claim_for when the server sends none:\n%s", stdout)
	}
}

func TestClaimRequirementsText(t *testing.T) {
	got := claimRequirementsText([]string{"app_store_apps", "store_credentials", "custom_domains"})
	if got != "App Store apps, store credentials, custom domains" {
		t.Errorf("claimRequirementsText = %q", got)
	}
}

func TestLoginAfterClaim_KeepsClaimedProjectActive(t *testing.T) {
	cs := newClaimServer(t)
	seedClaimed(t)

	_, stderr, _, err := runRC(t, "auth", "login", "--api-key", "sk_owner_key", "--no-input")
	if err != nil {
		t.Fatalf("login after claim: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "Kept project projclaim1") {
		t.Errorf("login should say the claimed project stays active:\n%s", stderr)
	}
	assertLoggedInKeepingProject(t)

	cs.auths = nil
	if _, stderr, _, err := runRC(t, "apps", "list", "--json"); err != nil {
		t.Fatalf("apps list after login: %v\n%s", err, stderr)
	}
	if strings.Join(cs.auths, ",") != "Bearer sk_owner_key" {
		t.Errorf("Authorization after login = %v", cs.auths)
	}
}

func assertLoggedInKeepingProject(t *testing.T) {
	t.Helper()
	cfg := loadProfile(t)
	if cfg.APIKey != "sk_owner_key" || cfg.Claimable != nil || cfg.ClaimedProjectID != "" || cfg.ProjectID != "projclaim1" {
		t.Fatalf("profile after login: key=%q claimable=%+v claimed=%q project=%q", cfg.APIKey, cfg.Claimable, cfg.ClaimedProjectID, cfg.ProjectID)
	}
}

// Regression: the human claims after `rc auth claim --no-wait`, so the profile
// still says unclaimed. Login must learn of the claim (not refuse) and keep the
// claimed project, with or without --force.
func TestLoginAfterNoWaitClaim_LearnsOfClaimAndKeepsProject(t *testing.T) {
	for _, args := range [][]string{
		{"auth", "login", "--api-key", "sk_owner_key", "--no-input"},
		{"auth", "login", "--api-key", "sk_owner_key", "--force", "--no-input"},
	} {
		cs := newClaimServer(t)
		seedClaimable(t, nil)
		if _, stderr, _, err := runRC(t, "auth", "claim", "--no-wait"); err != nil {
			t.Fatalf("claim --no-wait: %v\n%s", err, stderr)
		}
		cs.claimed = true

		_, stderr, _, err := runRC(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr)
		}
		if !strings.Contains(stderr, "Kept project projclaim1") || strings.Contains(stderr, "Cleared saved project") || strings.Contains(stderr, "Dropping unclaimed") {
			t.Errorf("%v should keep the claimed project:\n%s", args, stderr)
		}
		assertLoggedInKeepingProject(t)
	}
}

func TestLoginWhileUnclaimed_Refuses(t *testing.T) {
	cs := newClaimServer(t)
	seedClaimable(t, nil)

	_, _, _, err := runRC(t, "auth", "login", "--api-key", "sk_other", "--no-input")
	if err == nil || !strings.Contains(err.Error(), "unclaimed project projclaim1") {
		t.Fatalf("err = %v, want a refusal naming the unclaimed project", err)
	}
	hint := hintFor(err)
	if !strings.Contains(hint, "rc auth claim") || !strings.Contains(hint, "rc auth login --force") {
		t.Errorf("hint = %q, want rc auth claim and the --force override", hint)
	}
	if strings.Join(cs.requests, ",") != "POST /oauth2/token" {
		t.Errorf("refusal should only check the claim: %v", cs.requests)
	}
	if ci := loadProfile(t).Claimable; ci == nil || ci.IdentityAssertion != testAssertion {
		t.Errorf("refusal must keep the identity: %+v", ci)
	}
}

func TestLoginWhileUnclaimed_ForceDropsIdentityAndProject(t *testing.T) {
	cs := newClaimServer(t)
	seedClaimable(t, nil)

	_, stderr, _, err := runRC(t, "auth", "login", "--api-key", "sk_other", "--force", "--no-input")
	if err != nil {
		t.Fatalf("login --force: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "Dropping unclaimed project projclaim1") {
		t.Errorf("--force should say what it drops:\n%s", stderr)
	}
	if strings.Join(cs.auths, ",") != "Bearer sk_other" {
		t.Errorf("login validated with the claimable token: auths=%v", cs.auths)
	}
	cfg := loadProfile(t)
	if cfg.Claimable != nil || cfg.ProjectID != "" || cfg.AuthSource != config.AuthOriginAPIKey || cfg.AccessToken != "" {
		t.Errorf("an unclaimed identity's project belongs to no account; want it dropped: claimable=%+v project=%q", cfg.Claimable, cfg.ProjectID)
	}
}

func TestSignupWhileUnclaimed_Refuses(t *testing.T) {
	cs := newClaimServer(t)
	seedClaimable(t, nil)

	_, _, _, err := runRC(t, "auth", "signup", "--email", "dev@example.com", "--name", "Dev", "--generate-password", "--accept-terms", "--no-input")
	if err == nil || !strings.Contains(err.Error(), "unclaimed project projclaim1") {
		t.Fatalf("err = %v, want a refusal naming the unclaimed project", err)
	}
	if hint := hintFor(err); !strings.Contains(hint, "rc auth claim") || !strings.Contains(hint, "rc auth signup --force") {
		t.Errorf("hint = %q", hint)
	}
	if strings.Join(cs.requests, ",") != "POST /oauth2/token" {
		t.Errorf("refusal should only check the claim: %v", cs.requests)
	}
	if loadProfile(t).Claimable == nil {
		t.Error("refusal must keep the identity")
	}
}

func TestLogoutWhileUnclaimed_WarnsAndDropsIdentity(t *testing.T) {
	newClaimServer(t)
	seedClaimable(t, nil)

	_, stderr, _, err := runRC(t, "auth", "logout")
	if err != nil {
		t.Fatalf("logout: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "Dropped the identity for unclaimed project projclaim1") {
		t.Errorf("logout should warn about the dropped project:\n%s", stderr)
	}
	cfg := loadProfile(t)
	if cfg.Claimable != nil || cfg.ProjectID != "" || cfg.TokenType != "" || cfg.AuthSource != "" {
		t.Errorf("logout should clear the identity, its token and project: %+v", cfg)
	}
}

// TestAuthClaimJSONSnapshot locks the --json line format of rc auth claim: one
// {data, schema_version} envelope per state change. Regenerate with
// UPDATE_SNAPSHOTS=1, like TestOutputSnapshots.
func TestAuthClaimJSONSnapshot(t *testing.T) {
	cs := newClaimServer(t)
	cs.pollReplies = []func(http.ResponseWriter){replyPending, replyClaimed}
	seedClaimable(t, func(ci *config.ClaimableIdentity) {
		ci.ExpiresAt = time.Date(2099, 1, 3, 0, 0, 0, 0, time.UTC)
		ci.PendingClaim = &config.PendingClaim{
			UserCode:                "482913",
			VerificationURIComplete: "https://app.example.com/claim?attempt=ca_projclaim1.x",
			ExpiresAt:               time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC),
			IntervalSeconds:         5,
		}
	})

	args := []string{"auth", "claim", "--wait", "--json"}
	stdout, stderr, _, err := runRC(t, args...)
	if err != nil {
		t.Fatalf("claim: %v\n%s", err, stderr)
	}
	got := "$ rc " + strings.Join(args, " ") + "\n" + stdout

	golden := filepath.Join("testdata", "snapshots", "auth-claim-json.golden")
	if os.Getenv("UPDATE_SNAPSHOTS") != "" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("missing golden %s; run UPDATE_SNAPSHOTS=1 go test ./internal/cli/ -run TestAuthClaimJSONSnapshot", golden)
	}
	if string(want) != got {
		t.Errorf("output changed vs %s\n--- want\n%s\n--- got\n%s", golden, want, got)
	}
}

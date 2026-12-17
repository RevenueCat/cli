package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPollClaimMapsTokenEndpointReplies(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   ClaimPollStatus
	}{
		{400, `{"error":"authorization_pending"}`, ClaimPending},
		{400, `{"error":"slow_down"}`, ClaimSlowDown},
		{400, `{"error":"expired_token","error_description":"No claim is in progress. Start one first."}`, ClaimExpired},
		{401, `{"code":"project_claimed","error":"project_claimed","message":"This project was claimed.","type":"authentication_error"}`, ClaimClaimed},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/oauth2/token" || r.Header.Get("Authorization") != "" {
				t.Errorf("unexpected request %s (Authorization %q)", r.URL.Path, r.Header.Get("Authorization"))
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		got, err := NewOAuthService(OAuthOptions{BaseURL: srv.URL}).PollClaim(context.Background(), "rcclm_x.y")
		srv.Close()
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v; want %q", tc.body, got, err, tc.want)
		}
	}
}

func TestPollClaimSurfacesUnexpectedErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"Unknown claim token."}`)
	}))
	defer srv.Close()
	_, err := NewOAuthService(OAuthOptions{BaseURL: srv.URL}).PollClaim(context.Background(), "bad")
	ae, ok := err.(*APIError)
	if !ok || ae.Code != "invalid_grant" || ae.Message != "Unknown claim token." {
		t.Fatalf("err = %#v", err)
	}
}

// Agent auth calls share OAuthService's request path, so RC_HEADERS (passed in
// as ExtraHeaders) and the User-Agent reach every one of them, and none sends
// an Authorization header.
func TestAgentAuthCallsSendExtraHeaders(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path)
		if got := r.Header.Get("X-Trace"); got != "test-trace" {
			t.Errorf("%s X-Trace = %q", r.URL.Path, got)
		}
		if got := r.Header.Get("User-Agent"); got != "rc-test/1" {
			t.Errorf("%s User-Agent = %q", r.URL.Path, got)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("%s Authorization = %q, want none", r.URL.Path, got)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/agent/identity":
			_, _ = io.WriteString(w, `{"identity_assertion":"a","claim_token":"c","project_id":"p"}`)
		case "/v2/agent/claim":
			_, _ = io.WriteString(w, `{"user_code":"123456","expires_in":600,"interval":5}`)
		case "/oauth2/token":
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("grant_type") == GrantTypeClaim {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":"authorization_pending"}`)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"at","expires_in":900}`)
		}
	}))
	defer srv.Close()

	svc := NewOAuthService(OAuthOptions{
		BaseURL:      srv.URL,
		UserAgent:    "rc-test/1",
		ExtraHeaders: http.Header{"X-Trace": {"test-trace"}, "Authorization": {"Bearer override"}},
	})
	ctx := context.Background()
	if _, err := svc.CreateIdentity(ctx, AgentIdentityRequest{Type: "anonymous"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ExchangeAssertion(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartClaim(ctx, "c", ""); err != nil {
		t.Fatal(err)
	}
	if status, err := svc.PollClaim(ctx, "c"); err != nil || status != ClaimPending {
		t.Fatalf("PollClaim = %q, %v", status, err)
	}
	if len(seen) != 4 {
		t.Errorf("requests = %v, want 4", seen)
	}
}

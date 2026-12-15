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
		got, err := NewAgentAuthService(AgentAuthOptions{BaseURL: srv.URL}).PollClaim(context.Background(), "rcclm_x.y")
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
	_, err := NewAgentAuthService(AgentAuthOptions{BaseURL: srv.URL}).PollClaim(context.Background(), "bad")
	ae, ok := err.(*APIError)
	if !ok || ae.Code != "invalid_grant" || ae.Message != "Unknown claim token." {
		t.Fatalf("err = %#v", err)
	}
}

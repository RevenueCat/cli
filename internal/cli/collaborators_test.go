package cli_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
)

// The API leaves accepted_at empty for the owner as well as for pending
// invitations, so only the latter may read as pending.
func TestCollaboratorsListStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","url":"/x","next_page":null,"items":[
			{"object":"collaborator","id":"dev_1","email":"owner@example.com","name":"Ola","role":"owner","accepted_at":null,"has_mfa":true},
			{"object":"collaborator","id":"collab_1","email":"joined@example.com","name":"Jo","role":"admin","accepted_at":1658399423658,"has_mfa":false},
			{"object":"collaborator","id":"collab_2","email":"invited@example.com","name":null,"role":"read_only","accepted_at":null,"has_mfa":false}]}`)
	}))
	defer srv.Close()

	stdout, stderr, err := runProjectSetupCommand(t, srv.URL, "collaborators", "list")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	for email, want := range map[string]string{
		"owner@example.com": "active", "joined@example.com": "active", "invited@example.com": "pending",
	} {
		var row string
		for line := range strings.SplitSeq(stdout, "\n") {
			if strings.Contains(line, email) {
				row = line
			}
		}
		if !strings.Contains(row, want) {
			t.Errorf("%s: want status %q in row %q", email, want, row)
		}
	}
}

// Someone who asks for admin on a pending read_only invitation must not be told
// they got it, and --json callers must hear about it too.
func TestCollaboratorsInvitePendingKeepsRole(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"object":"collaborator","id":"collab_2","email":"invited@example.com","name":null,"role":"read_only","accepted_at":null,"has_mfa":false}`)
	}))
	defer srv.Close()

	_, stderr, err := runProjectSetupCommand(t, srv.URL, "collaborators", "invite", "--email", "invited@example.com", "--role", "admin", "--yes", "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "keeps its role read_only, not admin") {
		t.Errorf("stderr doesn't say the role was kept: %q", stderr)
	}
}

// Only a project's secret key gets the hint about project keys: with any other
// credential a 401 means it was revoked or has expired.
func TestCollaboratorsUnauthorizedHint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"object":"error","type":"authentication_error","message":"Invalid API key","retryable":false}`)
	}))
	defer srv.Close()

	for key, wantHint := range map[string]bool{"sk_test": true, "dk_test": false} {
		t.Setenv("RC_CONFIG_DIR", t.TempDir())
		t.Setenv("RC_BASE_URL", srv.URL)
		root := cli.NewRootCmd("test")
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.SetArgs([]string{"collaborators", "invite", "--email", "a@example.com", "--role", "admin", "--yes", "--project-id", "proj", "--api-key", key})
		err := root.ExecuteContext(t.Context())
		if err == nil {
			t.Fatalf("%s: want an error", key)
		}
		var hinted interface{ Hint() string }
		got := errors.As(err, &hinted) && strings.Contains(hinted.Hint(), "project's secret API key")
		if got != wantHint {
			t.Errorf("%s: project key hint = %v, want %v", key, got, wantHint)
		}
	}
}

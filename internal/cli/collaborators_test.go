package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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

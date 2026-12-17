package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/revenuecat/cli/internal/config"
)

// Use an in-memory keyring for the whole package so Save/Load never touch the
// real OS keychain during tests (no prompts, no pollution, deterministic in CI).
func TestMain(m *testing.M) {
	keyring.MockInit()
	os.Exit(m.Run())
}

// The security property: with a working keyring, secrets round-trip through
// Save/Load but never land in the plaintext profile file.
func TestSave_KeepsSecretsOutOfFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RC_CONFIG_DIR", dir)
	t.Setenv("RC_API_KEY", "")

	in := &config.Config{APIKey: "sk_secret", AccessToken: "atk_secret", RefreshToken: "rtk_secret", ProjectID: "proj_x"}
	if err := config.Save("default", in); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "default.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"sk_secret", "atk_secret", "rtk_secret"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("secret %q must not be written to the plaintext profile file", secret)
		}
	}
	if !strings.Contains(string(raw), "proj_x") {
		t.Error("non-secret fields should still be in the file")
	}

	out, err := config.Load("default")
	if err != nil {
		t.Fatal(err)
	}
	if out.APIKey != "sk_secret" || out.AccessToken != "atk_secret" || out.RefreshToken != "rtk_secret" {
		t.Errorf("secrets should round-trip via the keyring: %+v", out)
	}
}

// An unclaimed project's identity is a credential too: its secrets go to the
// keyring like an API key, and the rest of the identity stays in the file.
func TestSave_KeepsClaimableSecretsOutOfFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RC_CONFIG_DIR", dir)
	t.Setenv("RC_API_KEY", "")

	in := &config.Config{ProjectID: "proj_x", Claimable: &config.ClaimableIdentity{
		ProjectID: "proj_x", Status: config.ClaimStatusUnclaimed,
		IdentityAssertion: "assertion_secret", ClaimToken: "claim_secret", AccessToken: "claimable_at_secret",
	}}
	if err := config.Save("default", in); err != nil {
		t.Fatal(err)
	}
	if in.Claimable.IdentityAssertion != "assertion_secret" {
		t.Error("Save must not blank the caller's in-memory identity")
	}

	raw, err := os.ReadFile(filepath.Join(dir, "default.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"assertion_secret", "claim_secret", "claimable_at_secret"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("secret %q must not be written to the plaintext profile file", secret)
		}
	}
	if !strings.Contains(string(raw), `"status": "unclaimed"`) {
		t.Errorf("non-secret identity fields should still be in the file:\n%s", raw)
	}

	out, err := config.Load("default")
	if err != nil {
		t.Fatal(err)
	}
	ci := out.Claimable
	if ci == nil || ci.IdentityAssertion != "assertion_secret" || ci.ClaimToken != "claim_secret" || ci.AccessToken != "claimable_at_secret" {
		t.Fatalf("identity secrets should round-trip via the keyring: %+v", ci)
	}
	if !out.HasClaimableIdentity() {
		t.Error("loaded profile should hold a usable unclaimed identity")
	}

	// Dropping the identity from the profile must not resurrect it from the
	// keyring on the next load.
	out.Claimable = nil
	if err := config.Save("default", out); err != nil {
		t.Fatal(err)
	}
	again, err := config.Load("default")
	if err != nil {
		t.Fatal(err)
	}
	if again.Claimable != nil {
		t.Errorf("dropped identity came back: %+v", again.Claimable)
	}
}

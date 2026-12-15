package config

import "time"

const (
	ClaimStatusUnclaimed = "unclaimed"
	ClaimStatusClaimed   = "claimed"
)

// ClaimableIdentity is a project started without an account. Before the claim
// the identity assertion is swapped for 15-minute access tokens; the claim
// token starts the hand-off to a human. After the claim both stop working, so
// only the project ID and status are kept.
type ClaimableIdentity struct {
	ProjectID          string    `json:"project_id"`
	ProjectName        string    `json:"project_name,omitempty"`
	Status             string    `json:"status"`
	ExpiresAt          time.Time `json:"expires_at,omitzero"`
	TestStorePublicKey string    `json:"test_store_public_key,omitempty"`
	// RequiresClaimFor is the server's list of what needs a claim first,
	// kept for display only.
	RequiresClaimFor []string `json:"requires_claim_for,omitempty"`

	IdentityAssertion    string    `json:"identity_assertion,omitempty"`
	ClaimToken           string    `json:"claim_token,omitempty"`
	AccessToken          string    `json:"access_token,omitempty"`
	AccessTokenExpiresAt time.Time `json:"access_token_expires_at,omitzero"`

	// PendingClaim is the live claim attempt, kept so `rc auth claim --wait`
	// can resume waiting without starting a new one.
	PendingClaim *PendingClaim `json:"pending_claim,omitempty"`
}

type PendingClaim struct {
	UserCode                string    `json:"user_code"`
	VerificationURIComplete string    `json:"verification_uri_complete"`
	ExpiresAt               time.Time `json:"expires_at"`
	IntervalSeconds         int       `json:"interval_seconds"`
}

// HasClaimableIdentity reports an unclaimed project whose assertion can still
// be exchanged for access tokens.
func (c *Config) HasClaimableIdentity() bool {
	return c.Claimable != nil && c.Claimable.Status == ClaimStatusUnclaimed && c.Claimable.IdentityAssertion != ""
}

// NeedsToken reports whether the cached access token is missing or within a
// minute of expiry.
func (ci *ClaimableIdentity) NeedsToken() bool {
	return ci.AccessToken == "" || time.Now().Add(time.Minute).After(ci.AccessTokenExpiresAt)
}

// MarkClaimed drops every pre-claim secret; the server rejects them anyway.
func (ci *ClaimableIdentity) MarkClaimed() {
	ci.Status = ClaimStatusClaimed
	ci.IdentityAssertion = ""
	ci.ClaimToken = ""
	ci.AccessToken = ""
	ci.AccessTokenExpiresAt = time.Time{}
	ci.PendingClaim = nil
}

// dropUnclaimedIdentity runs when a login replaces the credential. An
// unclaimed identity would otherwise outrank the new login; a claimed one holds
// no secrets and is kept so the login can keep the claimed project active.
func (c *Config) dropUnclaimedIdentity() {
	if c.Claimable != nil && c.Claimable.Status != ClaimStatusClaimed {
		c.Claimable = nil
	}
}

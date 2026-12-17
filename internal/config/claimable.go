package config

import "time"

// ClaimableIdentity is an unclaimed project started without an account (rc
// projects create --claimable). Its access token lives in the OAuth slot
// (AuthSource AuthOriginClaimable) and is renewed by exchanging the identity
// assertion; the claim token starts the hand-off to a human. Once claimed, the
// profile drops this and keeps only Config.ClaimedProjectID.
type ClaimableIdentity struct {
	ProjectID          string    `json:"project_id"`
	ExpiresAt          time.Time `json:"expires_at,omitzero"`
	TestStorePublicKey string    `json:"test_store_public_key,omitempty"`

	IdentityAssertion string `json:"identity_assertion,omitempty"`
	ClaimToken        string `json:"claim_token,omitempty"`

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

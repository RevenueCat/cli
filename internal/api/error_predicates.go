package api

import "errors"

// Error-type predicates. Callers should classify API errors through these
// instead of comparing APIError.Type to string literals: the type strings come
// from the OpenAPI spec (and its generated constants), so a spec rename becomes
// a compile error here rather than a silently-dropped match at each call site.
//
// The rate-limit and unauthorized predicates also accept the legacy strings that
// parseError synthesizes for a bodyless 4xx, so they match both a real API
// response and the fallback.

func apiErrorType(err error) (string, bool) {
	var e *APIError
	if errors.As(err, &e) {
		return e.Type, true
	}
	return "", false
}

// IsAlreadyExists reports a 409 resource_already_exists.
func IsAlreadyExists(err error) bool {
	t, ok := apiErrorType(err)
	return ok && t == string(ErrorTypeResourceAlreadyExists)
}

// IsNotFound reports a resource_missing error: a 404 from the API, or a
// lookup the CLI could not match, which has no HTTP status.
func IsNotFound(err error) bool {
	t, ok := apiErrorType(err)
	return ok && t == string(ErrorTypeResourceMissing)
}

// IsParameterError reports a 400/422 parameter_error.
func IsParameterError(err error) bool {
	t, ok := apiErrorType(err)
	return ok && t == string(ErrorTypeParameterError)
}

// IsRateLimited reports a 429. The spec type is rate_limit_error; parseError's
// bodyless fallback uses rate_limit_exceeded.
func IsRateLimited(err error) bool {
	t, ok := apiErrorType(err)
	return ok && (t == string(ErrorTypeRateLimitError) || t == "rate_limit_exceeded")
}

// IsUnauthorized reports a 401 (authentication_error) or 403 (authorization_error);
// parseError's bodyless fallback for both uses unauthorized.
func IsUnauthorized(err error) bool {
	t, ok := apiErrorType(err)
	return ok && (t == string(ErrorTypeAuthenticationError) ||
		t == string(ErrorTypeAuthorizationError) || t == "unauthorized")
}

// IsServerError reports a 500/502 server_error.
func IsServerError(err error) bool {
	t, ok := apiErrorType(err)
	return ok && t == string(ErrorTypeServerError)
}

// Error codes for projects started without an account (see agent_auth.go).
const (
	ErrorCodeRequiresClaim  = "requires_claim"
	ErrorCodeProjectClaimed = "project_claimed"
)

func apiErrorCode(err error) string {
	var e *APIError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// IsRequiresClaim reports a 403 refused because the project is not claimed yet.
func IsRequiresClaim(err error) bool { return apiErrorCode(err) == ErrorCodeRequiresClaim }

// IsProjectClaimed reports a 401 because the project was claimed and the
// pre-claim credential no longer works.
func IsProjectClaimed(err error) bool { return apiErrorCode(err) == ErrorCodeProjectClaimed }

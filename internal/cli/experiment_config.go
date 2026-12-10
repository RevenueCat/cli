package cli

import (
	"encoding/json"
	"errors"
)

func compactJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// Developer API v2 rejects experiment targeting_conditions outright, so catch it
// before any request with a pointer to audience_id instead of a generic unknown-field error.
var errTargetingConditionsUnsupported = errors.New("targeting_conditions is no longer supported; use audience_id (an audience ID, or null to target everyone)")

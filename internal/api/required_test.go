package api

import (
	"strings"
	"testing"
)

func TestCheckRequiredKeys(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want []string // substrings of the error; nil means valid
	}{
		"section with required key":       {body: `{"support":{"email":"help@example.com"}}`},
		"empty string is a value":         {body: `{"support":{"email":""}}`},
		"omitted section is fine":         {body: `{}`},
		"null section is left to the API": {body: `{"support":null}`},
		"missing required key":            {body: `{"support":{"should_warn_customer_to_update":true}}`, want: []string{"/support: missing property 'email'"}},
		"missing nested section":          {body: `{"appearance":{"light":{}}}`, want: []string{"/appearance: missing property 'dark'"}},
		"several problems at once":        {body: `{"support":{},"localization":{"localized_strings":{}}}`, want: []string{"/support: missing property 'email'", "/localization: missing properties 'default', 'supported'"}},
		"not JSON":                        {body: `{"support":`, want: []string{"invalid config JSON"}},
	} {
		t.Run(name, func(t *testing.T) {
			err := CheckRequiredKeys([]byte(tc.body), UpdateProjectCustomerCenterRequest{})
			if tc.want == nil {
				if err != nil {
					t.Fatalf("want valid, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("want error containing %q, got nil", tc.want)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
		})
	}
}

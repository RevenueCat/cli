package api

import (
	"strings"
	"testing"
)

func TestValidateRequestBody(t *testing.T) {
	const schema = "UpdateProjectCustomerCenterRequest"
	for name, tc := range map[string]struct {
		body string
		want []string // substrings of the error; nil means valid
	}{
		"section with required key": {body: `{"support":{"email":"help@example.com"}}`},
		"empty string is a value":   {body: `{"support":{"email":""}}`},
		"omitted section is fine":   {body: `{}`},
		"missing required key":      {body: `{"support":{"should_warn_customer_to_update":true}}`, want: []string{"/support: missing property 'email'"}},
		"missing nested section":    {body: `{"appearance":{"light":{}}}`, want: []string{"/appearance: missing property 'dark'"}},
		"several problems at once":  {body: `{"support":{},"localization":{"localized_strings":{}}}`, want: []string{"/support: missing property 'email'", "/localization: missing properties 'default', 'supported'"}},
		"typo in a top-level key":   {body: `{"suport":{"email":"a@b.c"}}`, want: []string{"/: additional properties 'suport' not allowed"}},
		"not JSON":                  {body: `{"support":`, want: []string{"invalid JSON"}},
	} {
		t.Run(name, func(t *testing.T) {
			err := ValidateRequestBody(schema, []byte(tc.body))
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

func TestValidateRequestBodyUnknownSchema(t *testing.T) {
	err := ValidateRequestBody("NoSuchRequest", []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "NoSuchRequest") {
		t.Fatalf("want an error naming the schema, got %v", err)
	}
}

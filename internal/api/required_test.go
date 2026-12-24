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
		"several problems at once":        {body: `{"support":{},"appearance":{}}`, want: []string{"/support: missing property 'email'", "/appearance: missing properties 'dark', 'light'"}},
		"null in a required string":       {body: `{"support":{"email":null}}`, want: []string{`/support/email: can't be null; use "" for an empty value`}},
		"null in a required section":      {body: `{"appearance":{"light":null,"dark":{}}}`, want: []string{"/appearance/light: can't be null"}},
		"null in a required list":         {body: `{"change_plans":[{"group_id":"1","group_name":"a","products":null}]}`, want: []string{"/change_plans/0/products: can't be null; use [] for an empty list"}},
		"null map entry":                  {body: `{"promotional_offers":{"offer":null}}`, want: []string{"/promotional_offers/offer: can't be null"}},
		"null deletes a string":           {body: `{"localization":{"localized_strings":{"gone":null,"title":{"fr":null}}}}`},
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

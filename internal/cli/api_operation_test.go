package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestGeneratedOperations(t *testing.T) {
	const project = "/projects/proj"
	const opID = "00000000-0000-0000-0000-000000000001"
	for _, tc := range []struct {
		command, method, path, body, response, want string
	}{
		{"entitlements create --lookup-key pro --display-name Pro", "POST", project + "/entitlements", `{"display_name":"Pro","lookup_key":"pro"}`, `{"id":"ent_new"}`, "ent_new"},
		{"entitlements show ent_1", "GET", project + "/entitlements/ent_1", "", `{"id":"ent_1"}`, "ent_1"},
		{"entitlements update ent_1 --display-name Premium", "POST", project + "/entitlements/ent_1", `{"display_name":"Premium"}`, `{"display_name":"Premium"}`, "Premium"},
		{"offerings delete ofr_1 --yes", "DELETE", project + "/offerings/ofr_1", "", `{"deleted":true}`, "ofr_1"},
		{"products delete prod_1 --yes", "DELETE", project + "/products/prod_1", "", `{"deleted":true}`, "prod_1"},
		{"webhooks delete wh_1 --yes", "DELETE", project + "/integrations/webhooks/wh_1", "", `{"deleted":true}`, "wh_1"},
		{"packages delete pkg_1 --yes", "DELETE", project + "/packages/pkg_1", "", `{"deleted":true}`, "pkg_1"},
		{"packages show pkg_1", "GET", project + "/packages/pkg_1?expand=product", "", `{"id":"pkg_1"}`, "pkg_1"},
		{"billing show", "GET", "/account/billing", "", `{"current_plan":"Pro"}`, "Pro"},
		{"billing invoices", "GET", "/account/billing/invoices?limit=100", "", `{"items":[{"id":"inv_123","amount_due_cents":2277}]}`, "2277"},
		{"collaborators list", "GET", project + "/collaborators?limit=100", "", `{"items":[{"email":"member@example.com","role":"owner"}]}`, "member@example.com"},
		{"api-keys show key_123", "GET", project + "/secret_api_keys/key_123", "", `{"label":"Deployment","value":"unlisted-secret"}`, "Deployment"},
		{"api-keys list", "GET", project + "/secret_api_keys?limit=100", "", `{"items":[{"id":"key_123","label":"Deployment","value":"unlisted-secret"}]}`, "Deployment"},
		{"iam settings", "GET", project + "/iam/settings", "", `{"signing_algorithm":"RS256"}`, "RS256"},
		{"iam permissions", "GET", project + "/iam/attribute_permissions", "", `{"object":"iam.attribute_permissions","custom_overrides":[{"key":"example_key","effective_read_permission":"public"}]}`, "example_key"},
		{"metrics revenue --start-date 2026-01-01 --end-date 2026-01-31 --currency EUR --revenue-type proceeds", "GET", project + "/metrics/revenue?start_date=2026-01-01&end_date=2026-01-31&currency=EUR&revenue_type=proceeds", "", `{"value":12345678.91,"start_date":"2026-01-01","end_date":"2026-01-31"}`, "12345678.91"},
		{"metrics benchmarks --app-id app_abc --comparison-category gaming", "GET", project + "/benchmarks?app_id=app_abc&comparison_category=gaming", "", `{"metrics":[{"metric_display_name":"Conversion","metric_value":15.4}]}`, "Conversion"},
		{"customer-center preview auth0|abc --platform app_store --locale en", "GET", project + "/customers/auth0%7Cabc/customer_center?platform=app_store&locale=en", "", `{"customer_center":{"name":"Preview"}}`, "Preview"},
		{"products store operation prod_1 " + opID, "GET", project + "/products/prod_1/store_state/" + opID, "", `{"status":"completed"}`, "completed"},
		{"paywalls versions show pw_1 ver_1", "GET", project + "/paywalls/pw_1/versions/ver_1", "", `{"id":"ver_1"}`, "ver_1"},
		{"paywalls versions create pw_1 --name Launch", "POST", project + "/paywalls/pw_1/versions", `{"name":"Launch"}`, `{"id":"ver_2"}`, "ver_2"},
		{"discounts delete discnt_123 --yes", "DELETE", project + "/discounts/discnt_123", "", `{"id":"discnt_123","deleted":true}`, "discnt_123"},
		{"purchases search --store-purchase-identifier store+42 --expand items.redemption", "GET", project + "/purchases?store_purchase_identifier=store%2B42&expand=items.redemption", "", `{"items":[{"id":"pur_1","customer_id":"cus_1","country":null}],"next_page":null}`, "pur_1"},
		{"subscriptions search --store-subscription-identifier txn_1 --include-scheduled=false", "GET", project + "/subscriptions?store_subscription_identifier=txn_1&include_scheduled=false", "", `{"items":[{"id":"sub_1","customer_id":"cus_2","country":null,"entitlements":{"items":[],"next_page":null},"pending_changes":null}],"next_page":null}`, "sub_1"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			wantURL, err := url.Parse(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != wantURL.EscapedPath() || !reflect.DeepEqual(r.URL.Query(), wantURL.Query()) {
					t.Errorf("got %s %s, want %s %s", r.Method, r.URL, tc.method, tc.path)
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || strings.TrimSpace(string(body)) != tc.body {
					t.Errorf("body %q, expected %q (%v)", body, tc.body, err)
				}
				_, _ = io.WriteString(w, tc.response)
			}))
			defer srv.Close()
			for _, jsonMode := range []bool{false, true} {
				args := append(strings.Fields(tc.command), "--no-input")
				if strings.HasPrefix(tc.path, "/account/") {
					t.Setenv("RC_PROJECT_ID", "")
					args = append(args, "--project-id", "")
				}
				if jsonMode {
					args = append(args, "--json")
				}
				out, stderr, err := runProjectSetupCommand(t, srv.URL, args...)
				if err != nil || !strings.Contains(out, tc.want) || strings.Contains(out+stderr, "unlisted-secret") {
					t.Fatalf("%v: %s %s", err, out, stderr)
				}
				if jsonMode {
					var env struct {
						Data    json.RawMessage
						Version int `json:"schema_version"`
					}
					if err := json.Unmarshal([]byte(out), &env); err != nil || env.Version != 1 || env.Data == nil {
						t.Fatalf("bad envelope: %s", out)
					}
					if tc.method == "DELETE" && !strings.HasPrefix(tc.command, "discounts ") {
						var result struct {
							ID string
							OK bool
						}
						if json.Unmarshal(env.Data, &result) != nil || result.ID != tc.want || !result.OK {
							t.Fatalf("bad deletion response %s", out)
						}
					}
					if strings.Contains(tc.command, " search ") {
						var got, want any
						if json.Unmarshal(env.Data, &got) != nil || json.Unmarshal([]byte(tc.response), &want) != nil || !reflect.DeepEqual(got, want) {
							t.Fatalf("store search lost fields: %s, want %s", env.Data, tc.response)
						}
					}
				}
			}
		})
	}
}

func TestGeneratedInvalidInput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Errorf("unexpected request %s", r.URL) }))
	defer srv.Close()
	for _, line := range []string{
		"entitlements create --lookup-key pro",
		"entitlements update ent_1",
		"packages show",
		"offerings delete ofr_1",
		"metrics revenue --start-date 2026-01-01",
		"metrics revenue --start-date 2026-03-01 --end-date 2026-02-01",
		"metrics revenue --start-date 2026-01-01 --end-date 2026-01-31 --currency INVALID",
		"products store operation prod_1 not-a-uuid",
		"customer-center preview cus_1 --platform wrong",
		"subscriptions search --store-subscription-identifier a --expand wrong",
		"paywalls versions create pw_1",
		"paywalls versions create pw_1 --name=",
		"discounts delete discnt_123",
	} {
		if _, _, err := runProjectSetupCommand(t, srv.URL, append(strings.Fields(line), "--no-input")...); err == nil {
			t.Errorf("expected %s to fail", line)
		}
	}
}

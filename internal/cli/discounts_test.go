package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDiscountReads(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/projects/proj/discounts":
			_, _ = io.WriteString(w, `{"items":[{"type":"percentage","percentage":25,"identifier":"sale","id":"discnt_one","customer_facing_name":"Summer"},{"type":"fixed_amount","disabled_at":123,"identifier":"winter"}]}`)
		case "/projects/proj/discounts/d":
			_, _ = io.WriteString(w, `{"id":"d","type":"fixed_amount","fixed_amount":{"EUR":3.50}}`)
		case "/projects/proj/discounts/d/discount_codes":
			_, _ = io.WriteString(w, `{"items":[{"code":"WINTER_1"}]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		args string
		want []string
	}{
		{"discounts list", []string{"discnt_one", "Summer", "25%", "sale", "winter", "disabled"}},
		{"discounts show d --json", []string{"EUR", "3.50"}},
		{"discounts codes list d --json", []string{"WINTER_1", "pagination"}},
	} {
		out, _, err := runProjectSetupCommand(t, server.URL, strings.Fields(tc.args)...)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range tc.want {
			if !strings.Contains(out, want) {
				t.Errorf("%s: want %q in %s", tc.args, want, out)
			}
		}
	}
}

func discountFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "discount.json")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDiscountWrites(t *testing.T) {
	for _, tc := range []struct{ args, method, path, config string }{
		{"create", "POST", "", `{"identifier":"sale","customer_facing_name":"Sale","duration_mode":"one_time","eligibility":"everyone","type":"percentage","percentage":10}`},
		{"create", "POST", "", `{"identifier":"sale","customer_facing_name":"Sale","duration_mode":"time_window","time_window":"P1M","eligibility":"everyone","type":"fixed_amount","fixed_amounts":{"USD":{"amount":2.50,"currency":"USD"}}}`},
		{"update d", "PATCH", "/d", `{"type":"percentage","percentage":15,"product_identifiers":[]}`},
		{"enable d", "POST", "/d/actions/enable", ""},
		{"disable d", "POST", "/d/actions/disable", ""},
	} {
		t.Run(tc.args, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != "/projects/proj/discounts"+tc.path {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
				}
				if tc.config != "" {
					var want, got any
					if err := json.Unmarshal([]byte(tc.config), &want); err != nil {
						t.Error(err)
					}
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Error(err)
					}
					if !reflect.DeepEqual(got, want) {
						t.Errorf("got %v want %v", got, want)
					}
				}
				_, _ = io.WriteString(w, `{"id":"discnt123","type":"percentage","percentage":15}`)
			}))
			defer server.Close()
			args := strings.Fields("discounts " + tc.args + " --json --yes --no-input")
			if tc.config != "" {
				args = append(args, "--config", discountFile(t, tc.config))
			}
			out, _, err := runProjectSetupCommand(t, server.URL, args...)
			if err != nil || !strings.Contains(out, "discnt123") {
				t.Fatalf("out=%s err=%v", out, err)
			}
		})
	}
}

func TestDiscountConfigValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { t.Error("unexpected write") }))
	defer server.Close()
	for _, tc := range []struct{ args, config string }{
		{"create", `{"identifier":"missing"}`},
		{"create", `{"identifier":"test","type":"percentage","percentage":10,"duration_mode":"forever","time_window":"P1M","eligibility":"everyone","customer_facing_name":"Sale"}`},
		{"create", `{"identifier":"test","type":"fixed_amount","duration_mode":"forever","eligibility":"everyone","customer_facing_name":"Discount","fixed_amounts":{"EUR":{"currency":"EUR"}}}`},
		{"update d", `{}`},
		{"update d", `{"percentage":10}`},
		{"update d", `{"identifier":"invalid"}`},
	} {
		args := strings.Fields("discounts " + tc.args + " --yes --json --config")
		if _, _, err := runProjectSetupCommand(t, server.URL, append(args, discountFile(t, tc.config))...); err == nil {
			t.Errorf("accepted invalid %s", tc.config)
		}
	}
}

func TestDiscountCodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /projects/proj/discounts/d/discount_codes":
			var body struct{ Codes []string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !reflect.DeepEqual(body.Codes, []string{"A_1", "A_2"}) {
				t.Errorf("body=%v err=%v", body, err)
			}
			_, _ = io.WriteString(w, `[{"code":"A_1"},{"code":"A_2"}]`)
		case "DELETE /projects/proj/discounts/d/discount_codes/A_1":
			_, _ = io.WriteString(w, `{"object":"deleted","id":"A_1"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"create", "d", "--code", "A_1", "--code", "A_2"},
		{"create", "d", "--config", discountFile(t, `{"codes":["A_1","A_2"]}`)},
		{"delete", "d", "A_1"},
	} {
		out, _, err := runProjectSetupCommand(t, server.URL, append([]string{"discounts", "codes", "--json", "--yes"}, args...)...)
		if err != nil || !strings.Contains(out, "A_1") {
			t.Fatalf("args=%v out=%s err=%v", args, out, err)
		}
	}
}

func TestDiscountCodesRejectInvalidInput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { t.Error("unexpected write") }))
	defer server.Close()
	for _, args := range [][]string{
		{"create", "d", "--code", "DUP", "--code", "dup"},
		{"create", "d", "--config", discountFile(t, `{"codes":[]}`)},
		{"create", "d", "--code", "CODE", "--config", discountFile(t, `{"codes":["A"]}`)},
		{"create", "d", "--code", strings.Repeat("A", 256)},
		{"delete", "d", "../bad"},
	} {
		if _, _, err := runProjectSetupCommand(t, server.URL, append([]string{"discounts", "codes", "--json", "--yes"}, args...)...); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

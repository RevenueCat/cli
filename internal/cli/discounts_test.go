package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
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

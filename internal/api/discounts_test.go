package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestDiscountsRead(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error(r.Method)
		}
		switch r.URL.Path {
		case "/projects/proj/discounts":
			if r.URL.Query().Get("starting_after") != "previous" {
				t.Error(r.URL)
			}
			_, _ = io.WriteString(w, `{"items":[{"id":"d","type":"percentage","percentage":25}]}`)
		case "/projects/proj/discounts/d":
			_, _ = io.WriteString(w, `{"id":"d","type":"fixed_amount","fixed_amount":{"USD":4.99}}`)
		case "/projects/proj/discounts/d/discount_codes":
			_, _ = io.WriteString(w, `{"items":[{"code":"SPRING"}]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer server.Close()
	s := newClient(t, server.URL).Discounts
	discounts, err := s.List(t.Context(), "proj", api.ListOptions{StartingAfter: "previous"})
	if err != nil || len(discounts.Items) != 1 {
		t.Fatalf("list: %v %v", discounts, err)
	}
	pct, err := discounts.Items[0].AsDiscountPercentageVariant()
	if err != nil || pct.Percentage != 25 {
		t.Fatalf("percentage: %v %v", pct, err)
	}
	d, err := s.Get(t.Context(), "proj", "d")
	if err != nil {
		t.Fatal(err)
	}
	fixed, err := d.AsDiscountFixedAmountVariant()
	if err != nil || fixed.FixedAmount["USD"] != 4.99 {
		t.Fatalf("fixed: %v %v", fixed, err)
	}
	codes, err := s.ListCodes(t.Context(), "proj", "d", api.ListOptions{})
	if err != nil || len(codes.Items) != 1 || codes.Items[0].Code != "SPRING" {
		t.Fatalf("codes: %v %v", codes, err)
	}
}

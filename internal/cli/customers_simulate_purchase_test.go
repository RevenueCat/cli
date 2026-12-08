package cli_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestCustomerSimulatePurchaseUsesTestStoreReceiptFlow(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("RC_HEADERS", "")
	var receipt api.SimulatedPurchase
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "revenuecat-cli/test (") {
			t.Errorf("%s User-Agent = %q", r.URL.Path, got)
		}
		if got := r.Header.Get("X-RC-CLI-Command"); got != "customers.simulate-purchase" {
			t.Errorf("%s command = %q, want customers.simulate-purchase", r.URL.Path, got)
		}
		if got := r.Header.Get("X-RC-CLI-Mode"); got != "agent" {
			t.Errorf("%s mode = %q, want agent", r.URL.Path, got)
		}

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/projects/proj/products":
			if r.URL.Query().Get("app_id") != "app_test" {
				t.Fatalf("app_id = %q", r.URL.Query().Get("app_id"))
			}
			_, _ = io.WriteString(w, `{"object":"list","items":[{"id":"prod","app_id":"app_test","created_at":1,"display_name":"Monthly","object":"product","state":"active","store_identifier":"premium_monthly","type":"subscription"}]}`)
		case "/projects/proj/apps/app_test/public_api_keys":
			_, _ = io.WriteString(w, `{"object":"list","items":[{"id":"key","object":"public_api_key","app_id":"app_test","environment":"production","key":"test_public","created_at":1}]}`)
		case "/v1/receipts":
			if err := json.NewDecoder(r.Body).Decode(&receipt); err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(w, `{"subscriber":{"entitlements":{"premium":{"expires_date":null}}}}`)
		default:
			http.Error(w, "unexpected request: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	out, _, err := runProjectSetupCommand(t, server.URL,
		"customer", "simulate-purchase", "--app-id", "app_test", "--product", "premium_monthly", "--app-user-id", "demo-user", "--yes", "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(receipt.FetchToken, "TEST_") || receipt.AppUserID != "demo-user" || receipt.ProductID != "premium_monthly" {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}
	if !strings.Contains(out, `"premium"`) || !strings.Contains(out, `"fetch_token": "TEST_`) {
		t.Fatalf("unexpected output: %s", out)
	}
}

// simulateProductsServer serves total products (prod_N, sku_N) in app_test, one product
// (prod_other) in another app, and the receipt flow; it records requests and the receipt.
type simulateProductsServer struct {
	log     requestLog
	receipt api.SimulatedPurchase
	url     string
}

func newSimulateProductsServer(t *testing.T, total int) *simulateProductsServer {
	t.Helper()
	s := &simulateProductsServer{}
	product := func(id string) string {
		return fmt.Sprintf(`{"id":%q,"app_id":"app_test","object":"product","type":"subscription","state":"active","created_at":1,"store_identifier":"sku_%s"}`, id, id[strings.LastIndex(id, "_")+1:])
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.log.add(r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/projects/proj/products":
			if r.URL.Query().Get("app_id") != "app_test" {
				t.Errorf("app_id = %q", r.URL.Query().Get("app_id"))
			}
			fmt.Fprint(w, listJSON(r.URL.Path, r.URL.Query().Get("starting_after"), pageLimit(r), total, func(i int) string { return fmt.Sprintf("prod_%d", i) }, product))
		case "/projects/proj/products/prod_other":
			fmt.Fprint(w, strings.Replace(product("prod_other"), `"app_test"`, `"app_other"`, 1))
		case "/projects/proj/apps/app_test/public_api_keys":
			fmt.Fprint(w, `{"object":"list","items":[{"id":"key","object":"public_api_key","app_id":"app_test","environment":"production","key":"test_public","created_at":1}]}`)
		case "/v1/receipts":
			if err := json.NewDecoder(r.Body).Decode(&s.receipt); err != nil {
				t.Error(err)
			}
			fmt.Fprint(w, `{"subscriber":{"entitlements":{}}}`)
		default:
			if id, ok := strings.CutPrefix(r.URL.Path, "/projects/proj/products/"); ok && cursorIndex(id) >= 1 && cursorIndex(id) <= total && strings.HasPrefix(id, "prod_") {
				fmt.Fprint(w, product(id))
				return
			}
			http.Error(w, "unexpected request: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

func (s *simulateProductsServer) run(t *testing.T, product string) (string, error) {
	t.Helper()
	t.Setenv("CI", "")
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("RC_HEADERS", "")
	_, _, err := runProjectSetupCommand(t, s.url,
		"customer", "simulate-purchase", "--app-id", "app_test", "--product", product, "--app-user-id", "demo", "--yes", "--json", "--no-input")
	return s.receipt.ProductID, err
}

func TestSimulatePurchaseProductIDIsFetchedDirectly(t *testing.T) {
	s := newSimulateProductsServer(t, 10_500)
	got, err := s.run(t, "prod_7")
	if err != nil || got != "sku_7" {
		t.Fatalf("store identifier = %q, err = %v", got, err)
	}
	if n := s.log.count("/projects/proj/products"); n != 0 {
		t.Errorf("list requests = %d, want 0", n)
	}
	if n := s.log.count("/projects/proj/products/*"); n != 1 {
		t.Errorf("product GETs = %d, want 1", n)
	}
}

func TestSimulatePurchaseStoreIdentifierStopsAtFirstMatch(t *testing.T) {
	s := newSimulateProductsServer(t, 10_500)
	got, err := s.run(t, "sku_150")
	if err != nil || got != "sku_150" {
		t.Fatalf("store identifier = %q, err = %v", got, err)
	}
	if n := s.log.count("/projects/proj/products"); n != 2 {
		t.Errorf("list requests = %d, want 2 (sku_150 is on page 2)", n)
	}
}

func TestSimulatePurchaseStoreIdentifierStartingWithProd(t *testing.T) {
	s := newSimulateProductsServer(t, 30)
	// prod_x is not a product ID, so the lookup falls back to scanning store identifiers.
	if _, err := s.run(t, "prod_x"); err == nil || !strings.Contains(err.Error(), `product "prod_x" was not found in app app_test`) {
		t.Fatalf("err = %v", err)
	}
	if n := s.log.count("/projects/proj/products"); n != 1 {
		t.Errorf("list requests = %d, want 1", n)
	}
}

func TestSimulatePurchaseProductNotFound(t *testing.T) {
	s := newSimulateProductsServer(t, 30)
	if _, err := s.run(t, "missing"); err == nil || !strings.Contains(err.Error(), `product "missing" was not found in app app_test`) {
		t.Fatalf("err = %v", err)
	}
}

func TestSimulatePurchaseProductInAnotherApp(t *testing.T) {
	s := newSimulateProductsServer(t, 30)
	if _, err := s.run(t, "prod_other"); err == nil || !strings.Contains(err.Error(), "product prod_other belongs to app app_other, not app_test") {
		t.Fatalf("err = %v", err)
	}
	if n := s.log.count("/projects/proj/products"); n != 0 {
		t.Errorf("list requests = %d, want 0", n)
	}
}

func TestSimulatePurchaseScanIsBounded(t *testing.T) {
	s := newSimulateProductsServer(t, 10_500)
	_, err := s.run(t, "missing")
	if err == nil || !strings.Contains(err.Error(), "pass the product ID (prod…) instead") {
		t.Fatalf("err = %v", err)
	}
	if n := s.log.count("/projects/proj/products"); n != 101 {
		t.Errorf("list requests = %d, want 101 (stops once past 10,000 items)", n)
	}
}

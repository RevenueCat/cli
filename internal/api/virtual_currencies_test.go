package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestVirtualCurrenciesListByCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/projects/proj/virtual_currencies" || r.URL.Query().Get("starting_after") != "GLD" || r.URL.Query().Get("limit") != "1" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"code":"SIL","name":"Silver","state":"inactive","product_grants":[{"product_ids":["prod_x"],"amount":50}]}],"next_page":"/v2/projects/proj/virtual_currencies?starting_after=SIL"}`))
	}))
	defer srv.Close()
	c := api.NewClient(api.Options{BaseURL: srv.URL, APIKey: "sk_test"})
	page, err := c.Currencies.List(t.Context(), "proj", api.ListOptions{StartingAfter: "GLD", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Code != "SIL" || page.Items[0].State != "inactive" || page.NextCursor() != "SIL" {
		t.Fatalf("unexpected page %+v", page)
	}
	if grants := page.Items[0].ProductGrants; grants == nil || len(*grants) != 1 || (*grants)[0].Amount != 50 {
		t.Fatalf("unexpected grants %+v", grants)
	}
}

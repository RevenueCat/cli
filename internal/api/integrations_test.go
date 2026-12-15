package api_test

import (
	"github.com/revenuecat/cli/internal/api"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIntegrationReads(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		switch r.URL.Path {
		case "/projects/p/integrations":
			if r.URL.Query().Get("vendor") != "adjust" {
				t.Error("missing vendor")
			}
			io.WriteString(w, `{"items":[{"id":"intg","vendor":"adjust"}]}`)
		case "/projects/p/integrations/intg":
			io.WriteString(w, `{"id":"intg","vendor":"adjust"}`)
		case "/projects/p/integrations/vendors":
			io.WriteString(w, `{"items":[{"vendor":"adjust"}]}`)
		case "/projects/p/integrations/vendors/adjust":
			io.WriteString(w, `{"vendor":"adjust","settings_schema":{"type":"object"}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer srv.Close()
	s := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL}).Integrations
	if page, err := s.List(t.Context(), "p", "adjust", api.ListOptions{}); err != nil || len(page.Items) != 1 {
		t.Fatalf("list: %v, %v", page, err)
	}
	if _, err := s.Get(t.Context(), "p", "intg"); err != nil {
		t.Fatal(err)
	}
	if page, err := s.ListVendors(t.Context(), "p", api.ListOptions{}); err != nil || len(page.Items) != 1 {
		t.Fatalf("vendors: %v, %v", page, err)
	}
	if v, err := s.Vendor(t.Context(), "p", "adjust"); err != nil || v.SettingsSchema == nil {
		t.Fatalf("vendor: %v, %v", v, err)
	}
}

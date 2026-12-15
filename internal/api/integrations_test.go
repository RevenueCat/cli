package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/revenuecat/cli/internal/api"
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

func TestIntegrationMutations(t *testing.T) {
	const create = `{"vendor":"webhooks","name":"Main","settings":{},"status":"disabled"}`
	const update = `{"vendor":"webhooks","app_ids":[],"settings":{"authorization_header":null}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := "/projects/p/integrations"
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == "POST" && r.URL.Path == path && string(body) == create:
		case r.Method == "POST" && r.URL.Path == path+"/intg" && string(body) == update:
		case r.Method == "DELETE" && r.URL.Path == path+"/intg" && len(body) == 0:
		default:
			t.Errorf("unexpected request %s %s %s", r.Method, r.URL.Path, body)
		}
		io.WriteString(w, `{"id":"intg"}`)
	}))
	defer srv.Close()
	s := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL}).Integrations
	var c api.CreateIntegrationRequest
	var u api.UpdateIntegrationRequest
	if err := json.Unmarshal([]byte(create), &c); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(update), &u); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(t.Context(), "p", c); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(t.Context(), "p", "intg", u); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(t.Context(), "p", "intg"); err != nil {
		t.Fatal(err)
	}
}

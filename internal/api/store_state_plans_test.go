package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestStoreStatePlanLifecyclePathsAndBodies(t *testing.T) {
	const storeSettings = `{"custom_field":["old",null,{"enabled":true}]}`
	requests := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/projects/proj/store_state/plans":
			var body api.CreateProductStoreStatePlanRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body.DesiredStates) != 1 || body.DesiredStates[0].CreateRevenuecatProduct == nil || body.DesiredStates[0].CreateRevenuecatProduct.AppID != "app" {
				t.Fatalf("unexpected create body: %+v", body)
			}
			settings, err := json.Marshal(body.DesiredStates[0].StoreState)
			if err != nil || string(settings) != storeSettings {
				t.Errorf("store_state = %s, want %s (error %v)", settings, storeSettings, err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"draft"}`)
		case "/projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01":
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"planned","plan_items":[{"diff":[{"field":"store_state","from_value":null,"to_value":`+storeSettings+`}],"warnings":[{"severity":"blocker","field":"store_state","message":"review store settings"}]}]}`)
		case "/projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01/actions/discard":
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"discarded"}`)
		default:
			if r.Method != http.MethodPost {
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"queued","polling_url":"/poll"}`)
		}
	}))
	t.Cleanup(srv.Close)

	client := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	var settings map[string]any
	if err := json.Unmarshal([]byte(storeSettings), &settings); err != nil {
		t.Fatal(err)
	}
	body := api.CreateProductStoreStatePlanRequest{DesiredStates: []api.ProductStoreStatePlanDesiredState{{
		Store: "app_store", StoreState: settings,
		CreateRevenuecatProduct: &api.ProductStoreStatePlanCreateRevenueCatProduct{
			AppID: "app", StoreIdentifier: "com.example.pro", Type: "subscription", DisplayName: "Pro", Title: "Pro",
		},
	}}}
	created, err := client.StoreStatePlans.Create(context.Background(), "proj", body)
	if err != nil || created.ID != "3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01" {
		t.Fatalf("create: %+v, %v", created, err)
	}
	if _, err := client.StoreStatePlans.Plan(context.Background(), "proj", "3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01"); err != nil {
		t.Fatal(err)
	}
	plan, err := client.StoreStatePlans.Get(context.Background(), "proj", "3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01")
	if err != nil {
		t.Fatal(err)
	}
	item := plan.PlanItems[0]
	diff, err := json.Marshal(item.Diff[0])
	if want := `{"field":"store_state","from_value":null,"to_value":` + storeSettings + `}`; err != nil || string(diff) != want {
		t.Errorf("diff = %s, want %s (error %v)", diff, want, err)
	}
	if warning := item.Warnings[0]; warning.Severity != "blocker" || warning.Message != "review store settings" {
		t.Errorf("unexpected plan item warning: %+v", warning)
	}
	if _, err := client.StoreStatePlans.Apply(context.Background(), "proj", "3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.StoreStatePlans.Discard(context.Background(), "proj", "3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01"); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"POST /projects/proj/store_state/plans",
		"POST /projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01/actions/plan",
		"GET /projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01",
		"POST /projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01/actions/apply",
		"POST /projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01/actions/discard",
	}
	if !equalStringSlices(requests, want) {
		t.Fatalf("requests = %v, want %v", requests, want)
	}
}

func equalStringSlices(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

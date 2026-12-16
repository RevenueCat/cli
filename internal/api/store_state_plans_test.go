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
	requests := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/projects/proj/store_state/plans":
			var body api.StoreStatePlanCreate
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body.DesiredStates) != 1 || body.DesiredStates[0].CreateRevenueCatProduct.AppID != "app" {
				t.Fatalf("unexpected create body: %+v", body)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"draft"}`)
		case "/projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01":
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"planned","has_changes":false,"actions":[],"summary":{"products_added":0,"products_modified":0,"products_unchanged":1},"desired_states":[],"plan_items":[],"error_message":null,"warnings":[]}`)
		default:
			if r.Method != http.MethodPost {
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"queued","polling_url":"/poll"}`)
		}
	}))
	t.Cleanup(srv.Close)

	client := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	body := api.StoreStatePlanCreate{DesiredStates: []api.StoreStatePlanDesiredState{{
		Store: "app_store",
		CreateRevenueCatProduct: &api.StoreStatePlanProductCreate{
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
	if _, err := client.StoreStatePlans.Get(context.Background(), "proj", "3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01"); err != nil {
		t.Fatal(err)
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

func TestCreateReviewScreenshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/projects/proj/apps/app/store_state/review_screenshots" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var body api.CreateProductStoreStateReviewScreenshotRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Filename != "review.png" || body.ContentType != api.CreateProductStoreStateReviewScreenshotRequestContentTypeImagePng || body.FileDataBase64 != "UE5H" {
			t.Fatalf("unexpected body: %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"object":"product_store_state_review_screenshot","id":"rss_1","filename":"review.png","file_size":3,"source_file_checksum":"abc"}`)
	}))
	t.Cleanup(srv.Close)

	client := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	got, err := client.StoreStatePlans.CreateReviewScreenshot(context.Background(), "proj", "app", api.CreateProductStoreStateReviewScreenshotRequest{
		Filename:       "review.png",
		ContentType:    api.CreateProductStoreStateReviewScreenshotRequestContentTypeImagePng,
		FileDataBase64: "UE5H",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "rss_1" || got.FileSize != 3 {
		t.Fatalf("unexpected screenshot: %+v", got)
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

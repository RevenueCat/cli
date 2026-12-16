package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestProductsStoreSync_PlanOnlyNeverApplies(t *testing.T) {
	requests, stdout, stderr, err := runStoreSync(t, "--plan-only")
	if err != nil {
		t.Fatalf("execute: %v\nstderr: %s", err, stderr)
	}
	if strings.Contains(strings.Join(requests, "\n"), "/actions/apply") {
		t.Fatalf("plan-only made apply request: %v", requests)
	}
	var result struct {
		Data struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("decode output: %v\n%s", err, stdout)
	}
	if result.Data.ID != "3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01" || result.Data.Status != "planned" {
		t.Fatalf("unexpected output: %+v", result.Data)
	}
}

func TestProductsStoreSync_AppliesAfterExplicitYes(t *testing.T) {
	requests, stdout, stderr, err := runStoreSync(t, "--yes")
	if err != nil {
		t.Fatalf("execute: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(strings.Join(requests, "\n"), "POST /projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01/actions/apply") {
		t.Fatalf("missing apply request: %v", requests)
	}
	var result struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("decode output: %v\n%s", err, stdout)
	}
	if result.Data.Status != "applied" {
		t.Fatalf("status = %q, want applied", result.Data.Status)
	}
}

func TestProductsStoreSync_RefusesBeforeSavingPlanWithoutYes(t *testing.T) {
	requests, _, _, err := runStoreSync(t)
	if err == nil || !strings.Contains(err.Error(), "pass --yes") {
		t.Fatalf("want consent refusal, got %v", err)
	}
	for _, r := range requests {
		if !strings.HasPrefix(r, "GET ") {
			t.Fatalf("%s sent before consent; requests: %v", r, requests)
		}
	}
}

func TestProductsStoreList_AcceptedAPIKey(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodGet || r.URL.Path != "/projects/proj/store_state/plans" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk_test" {
			t.Errorf("Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[],"object":"list"}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RC_CONFIG_DIR", t.TempDir())
	t.Setenv("RC_BASE_URL", srv.URL)

	var out, errOut bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs([]string{"products", "store", "list", "--api-key", "sk_test", "--project-id", "proj", "--no-input", "--json"})
	if err := root.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("store list rejected API key: %v; stderr: %s", err, errOut.String())
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1", requests)
	}
}

func runStoreSync(t *testing.T, flags ...string) (requests []string, stdout, stderr string, err error) {
	t.Helper()
	getCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/projects/proj/apps/app":
			_, _ = io.WriteString(w, `{"id":"app","name":"iOS","type":"app_store","created_at":1,"app_store":{"bundle_id":"com.example.app"}}`)
		case "/projects/proj/store_state/plans":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"draft"}`)
		case "/projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01/actions/plan":
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"plan_queued","polling_url":"/poll"}`)
		case "/projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01/actions/apply":
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"apply_queued","polling_url":"/poll"}`)
		case "/projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01":
			getCount++
			status, applyStatus := "planned", "pending"
			if getCount > 1 {
				status, applyStatus = "applied", "applied"
			}
			_, _ = fmt.Fprintf(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":%q,"has_changes":true,"actions":["apply","discard"],"summary":{"products_added":1,"products_modified":0,"products_unchanged":0},"desired_states":[],"plan_items":[{"product_id":null,"app_id":"app","store_identifier":"com.example.pro","action":"create","diff":[{"field":"common.title","from_value":null,"to_value":"Premium"}],"warnings":[],"error_message":null,"apply_status":%q,"apply_error_message":null}],"error_message":null,"warnings":[]}`, status, applyStatus)
		default:
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	file := filepath.Join(t.TempDir(), "catalog.csv")
	if writeErr := os.WriteFile(file, []byte("store,store_identifier,product_type,display_name,title,duration,territory,amount,currency,available\napp_store,com.example.pro,subscription,Pro,Premium,P1M,US,3.99,USD,true\n"), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	t.Setenv("RC_CONFIG_DIR", t.TempDir())
	t.Setenv("RC_BASE_URL", srv.URL)
	var out, errOut bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetErr(&errOut)
	args := []string{"products", "store", "sync", "app", "--file", file, "--api-key", "sk_test", "--project-id", "proj", "--no-input", "--json"}
	root.SetArgs(append(args, flags...))
	err = root.ExecuteContext(context.Background())
	return requests, out.String(), errOut.String(), err
}

func TestProductsStoreScreenshot_AttachesThroughPlan(t *testing.T) {
	for _, flag := range []string{"--yes", "--plan-only"} {
		requests, stdout, stderr, desired, err := runStoreScreenshot(t, pngHeader, flag)
		if err != nil {
			t.Fatalf("%s execute: %v\nstderr: %s", flag, err, stderr)
		}
		joined := strings.Join(requests, "\n")
		if strings.Contains(joined, "POST /projects/proj/products/prod_1/store_state") {
			t.Fatalf("%s wrote through the direct store-state endpoints: %v", flag, requests)
		}
		if !strings.Contains(joined, "POST /projects/proj/apps/app/store_state/review_screenshots") {
			t.Fatalf("%s did not upload the screenshot: %v", flag, requests)
		}
		if applied := strings.Contains(joined, "/actions/apply"); applied != (flag == "--yes") {
			t.Fatalf("%s apply requested = %v: %v", flag, applied, requests)
		}
		if len(desired.DesiredStates) != 1 {
			t.Fatalf("%s desired states = %+v", flag, desired)
		}
		state := desired.DesiredStates[0]
		review, _ := state.StoreState["review_information"].(map[string]any)
		screenshot, _ := review["screenshot"].(map[string]any)
		if state.ProductID != "prod_1" || state.Store != "app_store" || screenshot["asset_id"] != "rss_1" {
			t.Fatalf("%s desired state = %+v", flag, state)
		}
		if !strings.Contains(stdout, "3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01") {
			t.Fatalf("%s output missing plan ID: %s", flag, stdout)
		}
	}
}

func TestProductsStoreScreenshot_RefusesBeforeUploadWithoutYes(t *testing.T) {
	requests, _, _, _, err := runStoreScreenshot(t, pngHeader)
	if err == nil || !strings.Contains(err.Error(), "pass --yes") {
		t.Fatalf("want consent refusal, got %v", err)
	}
	if len(requests) != 0 {
		t.Fatalf("requests sent before consent: %v", requests)
	}
}

func TestProductsStoreScreenshot_RejectsNonImage(t *testing.T) {
	requests, _, _, _, err := runStoreScreenshot(t, []byte("not an image"), "--yes")
	if err == nil || !strings.Contains(err.Error(), "PNG or JPEG") {
		t.Fatalf("want image type error, got %v", err)
	}
	if len(requests) != 0 {
		t.Fatalf("requests sent for a non-image file: %v", requests)
	}
}

func TestProductsStoreScreenshot_RejectsOversizedFile(t *testing.T) {
	image := append(append([]byte{}, pngHeader...), make([]byte, reviewScreenshotMaxBytes)...)
	requests, _, _, _, err := runStoreScreenshot(t, image, "--yes")
	if err == nil || !strings.Contains(err.Error(), "8 MiB") {
		t.Fatalf("want size limit error, got %v", err)
	}
	if len(requests) != 0 {
		t.Fatalf("requests sent for an oversized file: %v", requests)
	}
}

var pngHeader = []byte("\x89PNG\r\n\x1a\n")

func runStoreScreenshot(t *testing.T, image []byte, flags ...string) (requests []string, stdout, stderr string, desired api.StoreStatePlanCreate, err error) {
	t.Helper()
	getCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/projects/proj/products/prod_1":
			_, _ = io.WriteString(w, `{"id":"prod_1","object":"product","app_id":"app","store_identifier":"com.example.pro","type":"subscription","state":"active","created_at":1}`)
		case "/projects/proj/products/prod_1/store_state":
			_, _ = io.WriteString(w, `{"project_id":"proj","product_id":"prod_1","store":"app_store","store_status":{"status":"ok","raw_store_status":"APPROVED"}}`)
		case "/projects/proj/apps/app/store_state/review_screenshots":
			var body api.CreateProductStoreStateReviewScreenshotRequest
			if decodeErr := json.NewDecoder(r.Body).Decode(&body); decodeErr != nil || body.ContentType != "image/png" || body.Filename != "review.png" {
				http.Error(w, "unexpected screenshot body", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"object":"product_store_state_review_screenshot","id":"rss_1","filename":"review.png","file_size":8,"source_file_checksum":"abc"}`)
		case "/projects/proj/store_state/plans":
			if decodeErr := json.NewDecoder(r.Body).Decode(&desired); decodeErr != nil {
				http.Error(w, "bad plan body", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"draft"}`)
		case "/projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01/actions/plan",
			"/projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01/actions/apply":
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":"queued","polling_url":"/poll"}`)
		case "/projects/proj/store_state/plans/3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01":
			getCount++
			status, applyStatus := "planned", "pending"
			if getCount > 1 {
				status, applyStatus = "applied", "applied"
			}
			_, _ = fmt.Fprintf(w, `{"id":"3f2a9c1e-8b4d-4e7a-9c21-5d6b7e8f9a01","object":"product_store_state_plan","status":%q,"has_changes":true,"actions":["apply","discard"],"summary":{"products_added":0,"products_modified":1,"products_unchanged":0},"desired_states":[],"plan_items":[{"product_id":"prod_1","app_id":"app","store_identifier":"com.example.pro","action":"update","diff":[{"field":"store_state.review_information.screenshot","from_value":null,"to_value":"review.png"}],"warnings":[],"error_message":null,"apply_status":%q,"apply_error_message":null}],"error_message":null,"warnings":[]}`, status, applyStatus)
		default:
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	file := filepath.Join(t.TempDir(), "review.png")
	if writeErr := os.WriteFile(file, image, 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	t.Setenv("RC_CONFIG_DIR", t.TempDir())
	t.Setenv("RC_BASE_URL", srv.URL)
	var out, errOut bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetErr(&errOut)
	args := []string{"products", "store", "screenshot", "prod_1", "--file", file, "--api-key", "sk_test", "--project-id", "proj", "--no-input", "--json"}
	root.SetArgs(append(args, flags...))
	err = root.ExecuteContext(context.Background())
	return requests, out.String(), errOut.String(), desired, err
}

func TestReadStoreStateJSON_AcceptsAllPlanStores(t *testing.T) {
	for _, store := range []string{"app_store", "play_store", "rc_billing", "test_store"} {
		in := strings.NewReader(`{"desired_states":[{"store":"` + store + `","create_revenuecat_product":{"app_id":"app_x","store_identifier":"sid","type":"subscription","display_name":"D","title":"T"}}]}`)
		states, err := readStoreStateJSON(in, "app_x")
		if err != nil {
			t.Fatalf("store %s should parse: %v", store, err)
		}
		if len(states) != 1 || states[0].Store != store {
			t.Fatalf("store %s: unexpected states %+v", store, states)
		}
	}
}

func TestReadStoreStateCSV_CurrencyPricedStores(t *testing.T) {
	csvInput := "store,store_identifier,product_type,display_name,title,amount,currency\n" +
		"rc_billing,premium_web,subscription,Premium,Premium,9.99,usd\n"
	states, err := readStoreStateCSVReader(strings.NewReader(csvInput), "app_x")
	if err != nil {
		t.Fatalf("rc_billing CSV row should parse: %v", err)
	}
	pricing, _ := states[0].Common["pricing"].(map[string]any)
	prices, _ := pricing["currency_prices"].(map[string]any)
	price, _ := prices["USD"].(map[string]any)
	if price["amount_micros"] != int64(9990000) {
		t.Fatalf("want USD currency price 9990000 micros, got common: %v", states[0].Common)
	}
	if states[0].StoreState != nil {
		t.Fatalf("no store-specific shaping expected for rc_billing, got: %v", states[0].StoreState)
	}

	// The territory column picks the price shape; the CLI forwards it even on
	// currency-priced stores and lets the server rule on whether it applies.
	territoryCSV := "store,store_identifier,product_type,display_name,title,territory,amount,currency\n" +
		"test_store,premium_test,subscription,Premium,Premium,US,9.99,USD\n"
	states, err = readStoreStateCSVReader(strings.NewReader(territoryCSV), "app_x")
	if err != nil {
		t.Fatalf("territory-priced test_store row should parse: %v", err)
	}
	pricing, _ = states[0].Common["pricing"].(map[string]any)
	territoryPrices, _ := pricing["territory_prices"].(map[string]any)
	if _, ok := territoryPrices["US"]; !ok {
		t.Fatalf("want US territory price forwarded as given, got common: %v", states[0].Common)
	}
}

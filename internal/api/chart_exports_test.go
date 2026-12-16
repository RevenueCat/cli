package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestChartSubscriberExport(t *testing.T) {
	const path = "/projects/proj/charts/revenue/subscriber_list_exports"
	const id = "318d3ff3-a327-4ecf-ad3e-ae331383bf68"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST " + path:
			var config map[string]any
			if err := json.NewDecoder(r.Body).Decode(&config); err != nil || len(config) != 1 || config["segment"] != "store" {
				t.Errorf("unexpected export params %v, %v", config, err)
			}
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprintf(w, `{"id":"%s","status":"pending"}`, id)
		case "GET " + path + "/" + id:
			fmt.Fprintf(w, `{"id":"%s","status":"succeeded","download_url":"https://example.com/export.zip"}`, id)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
	}))
	defer srv.Close()
	charts := api.NewClient(api.Options{BaseURL: srv.URL, APIKey: "sk_test"}).Charts
	segment := "store"
	job, err := charts.ExportSubscribers(t.Context(), "proj", "revenue", api.CreateChartSubscriberListExportParams{Segment: &segment})
	if err != nil || job.Status != "pending" || job.ID.String() != id {
		t.Fatalf("create: %v %v", job, err)
	}
	job, err = charts.SubscriberExport(t.Context(), "proj", "revenue", job.ID)
	if err != nil || job.Status != "succeeded" || job.DownloadURL == nil {
		t.Fatalf("status: %v %v", job, err)
	}
}

package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestFlowVersionPickerTellsSameDayPublishesApart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"items":[{"id":"pwv2","name":"Published","created_at":1798043400000},{"id":"pwv1","name":"Published","created_at":1798038000000}],"next_page":null}`)
	}))
	defer srv.Close()
	client := api.NewClient(api.Options{BaseURL: srv.URL, APIKey: "sk_test"})
	items, err := flowVersionPickerItems(context.Background(), client, "proj", "wf_1")
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%v err=%v", items, err)
	}
	for i, want := range []string{"Published  (2026-12-23 16:30 UTC, pwv2)", "Published  (2026-12-23 15:00 UTC, pwv1)"} {
		if items[i].Label != want {
			t.Errorf("label = %q, want %q", items[i].Label, want)
		}
	}
}

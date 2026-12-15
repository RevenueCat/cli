package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/revenuecat/cli/internal/api"
)

func TestIntegrationDeliveries(t *testing.T) {
	event := uuid.New()
	const path = "/projects/p/integrations/intg/event_deliveries"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		switch r.URL.Path {
		case path:
			if r.URL.Query().Get("event_id") != event.String() {
				t.Error("missing event ID")
			}
			io.WriteString(w, `{"items":[{"status":"succeeded","attempt_count":1}]}`)
		case path + "/" + event.String():
			io.WriteString(w, `{"items":[{"template":"track","attempts":[
 {"attempt_number":1,"request_body":"secret","response_code":502},
 {"attempt_number":2,"request_body":["secret"],"response_body":"missing event","response_headers":{"token":"secret"}},
 {"attempt_number":3,"request_body":{"secret":"value"},"response_code":200}
 ]}]}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer srv.Close()
	s := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL}).Integrations
	list, err := s.ListDeliveries(t.Context(), "p", "intg", api.ListOptions{}, api.ListIntegrationEventDeliveriesParams{EventID: &event})
	if err != nil || len(list.Items) != 1 || list.Items[0].AttemptCount != 1 {
		t.Fatalf("list %v, %v", list, err)
	}
	page, err := s.EventDeliveries(t.Context(), "p", "intg", event)
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Attempts) != 3 {
		t.Fatalf("details %v, %v", page, err)
	}
	data, err := json.Marshal(page)
	if err != nil || strings.Contains(string(data), "secret") || !strings.Contains(string(data), `"response_code":200`) || !strings.Contains(string(data), `"response_body":"missing event"`) {
		t.Errorf("unexpected response %s, %v", data, err)
	}
}

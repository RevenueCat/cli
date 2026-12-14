package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestWebhookUpdatePreservesOmittedFilters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/projects/proj/integrations/webhooks/wh_1" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if len(body) != 2 || string(body["app_id"]) != "null" || string(body["status"]) != "\"disabled\"" {
			t.Errorf("expected explicit app reset and disabled status only, got %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"wh_1","app_id":null,"environment":"sandbox","event_types":["renewal"],"status":"disabled"}`)
	}))
	defer srv.Close()
	w, err := newClient(t, srv.URL).Webhooks.Update(t.Context(), "proj", "wh_1", api.WebhookUpdate{
		AppID: new(*string), Status: new(api.UpdateWebhookIntegrationInputStatusDisabled),
	})
	if err != nil {
		t.Fatal(err)
	}
	if w.AppID != nil || w.Environment == nil || *w.Environment != "sandbox" || w.EventTypes == nil || len(*w.EventTypes) != 1 || (*w.EventTypes)[0] != "renewal" || w.Status != "disabled" {
		t.Errorf("unexpected response %+v", w)
	}
}

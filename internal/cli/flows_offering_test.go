package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFlowsAttachAndDetach(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantPath string
		wantBody string
	}{
		{"attach", []string{"attach", "wf_1", "ofr_x"}, "/projects/proj/flows/wf_1/actions/attach-offering", `{"offering_id":"ofr_x"}`},
		{"attach to a step", []string{"attach", "wf_1", "ofr_x", "--step-id", "upsell"}, "/projects/proj/flows/wf_1/actions/attach-offering", `{"offering_id":"ofr_x","step_id":"upsell"}`},
		{"detach", []string{"detach", "wf_1"}, "/projects/proj/flows/wf_1/actions/detach-offering", `{}`},
		{"detach from a step", []string{"detach", "wf_1", "--step-id", "upsell"}, "/projects/proj/flows/wf_1/actions/detach-offering", `{"step_id":"upsell"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				body, _ := io.ReadAll(r.Body)
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath || string(body) != tc.wantBody {
					t.Errorf("request = %s %s %s", r.Method, r.URL.Path, body)
				}
				_, _ = io.WriteString(w, `{"object":"flow_offering","flow_id":"wf_1","step_id":"welcome","offering_id":"ofr_x","claim":"referenced","revision":2}`)
			}))
			defer server.Close()

			args := append([]string{"flows"}, append(tc.args, "--no-input", "--json")...)
			if _, _, err := runProjectSetupCommand(t, server.URL, args...); err != nil {
				t.Fatal(err)
			}
			if requests != 1 {
				t.Errorf("requests = %d, want 1", requests)
			}
		})
	}
}

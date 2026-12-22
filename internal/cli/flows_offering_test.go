package cli_test

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestFlowsAttachAndDetach(t *testing.T) {
	// Each save is recorded as "<screen.offering_id or ->/<step offering or ->";
	// "/x" means the screen was left out.
	for _, tc := range []struct {
		name      string
		args      []string
		published bool
		claimed   string
		reference string
		flowType  string
		held      bool
		ignore    bool
		keepClaim bool
		wantSaves []string
		wantErr   string
	}{
		{name: "general flow writes only the reference", args: []string{"attach", "wf_1", "ofr_x"}, published: true, claimed: "ofr_y", wantSaves: []string{"x/ofr_x"}},
		{name: "general draft releases the old claim first", args: []string{"attach", "wf_1", "ofr_x"}, claimed: "ofr_y", wantSaves: []string{"-/-", "x/ofr_x"}},
		{name: "paywall flow claims a free offering", flowType: "paywall", args: []string{"attach", "wf_1", "ofr_x"}, claimed: "ofr_y", wantSaves: []string{"ofr_x/ofr_x"}},
		{name: "paywall flow refers to a held offering", flowType: "paywall", args: []string{"attach", "wf_1", "ofr_x"}, held: true, wantSaves: []string{"ofr_x/ofr_x", "x/ofr_x"}},
		{name: "paywall flow releases the old claim for a held offering", flowType: "paywall", args: []string{"attach", "wf_1", "ofr_x"}, claimed: "ofr_y", held: true, wantSaves: []string{"ofr_x/ofr_x", "-/-", "x/ofr_x"}},
		{name: "published paywall flow is refused", flowType: "paywall", args: []string{"attach", "wf_1", "ofr_x"}, published: true, wantErr: "is published"},
		{name: "ignored save is an error", args: []string{"attach", "wf_1", "ofr_x"}, ignore: true, wantSaves: []string{"x/ofr_x"}, wantErr: "still does not use"},
		{name: "ignored release stops the attach", args: []string{"attach", "wf_1", "ofr_x"}, claimed: "ofr_y", keepClaim: true, wantSaves: []string{"-/-"}, wantErr: "still claims"},
		{name: "detach releases the claim", args: []string{"detach", "wf_1"}, claimed: "ofr_y", wantSaves: []string{"-/-"}},
		{name: "detach refuses a published claim", args: []string{"detach", "wf_1"}, published: true, claimed: "ofr_y", wantErr: "is published"},
		{name: "detach refuses a published reference", args: []string{"detach", "wf_1"}, published: true, reference: "ofr_y", wantErr: "is published"},
		{name: "unknown step", args: []string{"detach", "wf_1", "--step-id", "nope"}, wantErr: "not a paywall screen"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screenOffering, stepOffering := tc.claimed, tc.claimed
			if tc.reference != "" {
				stepOffering = tc.reference
			}
			revision := 1
			var saves []string
			flow := func() string {
				published := "null"
				if tc.published {
					published = "1700000000000"
				}
				params := map[string]any{"keep": "me", "big": json.RawMessage("9007199254740993")}
				if stepOffering != "" {
					params["offering"] = map[string]any{"type": "offering", "id": stepOffering}
				}
				body, _ := json.Marshal(map[string]any{
					"id": "wf_1", "object": "flow", "type": cmp.Or(tc.flowType, "general"), "name": "F",
					"revision": revision, "published_at": json.RawMessage(published),
					"single_step_fallback_id": "welcome",
					"steps": map[string]any{"welcome": map[string]any{
						"type": "screen", "param_values": params,
						"screen": map[string]any{"offering_id": screenOffering, "default_locale": "en_US"},
					}},
				})
				return string(body)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasPrefix(r.URL.Path, "/projects/proj/offerings/"):
					_, _ = io.WriteString(w, `{"id":"ofr_x","object":"offering","lookup_key":"x"}`)
				case r.Method == http.MethodGet:
					_, _ = io.WriteString(w, flow())
				default:
					raw, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(raw), `"big":9007199254740993`) {
						t.Errorf("large integer was rewritten: %s", raw)
					}
					var body struct {
						Revision     int `json:"revision"`
						UpdatedSteps map[string]struct {
							ParamValues map[string]any  `json:"param_values"`
							Screen      *map[string]any `json:"screen"`
						} `json:"updated_steps"`
					}
					if err := json.Unmarshal(raw, &body); err != nil {
						t.Error(err)
					}
					if body.Revision != revision {
						t.Errorf("revision = %d, want %d", body.Revision, revision)
					}
					step := body.UpdatedSteps["welcome"]
					if step.ParamValues["keep"] != "me" {
						t.Errorf("param_values lost settings: %v", step.ParamValues)
					}
					ref, _ := step.ParamValues["offering"].(map[string]any)
					refID, _ := ref["id"].(string)
					screen := "x"
					if step.Screen != nil {
						screen, _ = (*step.Screen)["offering_id"].(string)
					}
					saves = append(saves, strings.Join([]string{orDash(screen), orDash(refID)}, "/"))
					if tc.held && step.Screen != nil && screen != "" {
						w.WriteHeader(http.StatusConflict)
						_, _ = io.WriteString(w, `{"type":"resource_already_exists","param":"offering_id","message":"taken"}`)
						return
					}
					if !tc.ignore {
						stepOffering = refID
						if step.Screen != nil && !tc.keepClaim {
							screenOffering = screen
						}
					}
					revision++
					_, _ = io.WriteString(w, flow())
				}
			}))
			defer server.Close()

			args := append([]string{"flows"}, append(tc.args, "--no-input", "--json")...)
			_, _, err := runProjectSetupCommand(t, server.URL, args...)
			if !slices.Equal(saves, tc.wantSaves) {
				t.Fatalf("saves = %v, want %v", saves, tc.wantSaves)
			}
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

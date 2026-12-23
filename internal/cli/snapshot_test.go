package cli_test

// Output snapshot tests: lock the human-mode layout and copy of
// representative commands into golden files so design regressions fail CI
// instead of being discovered by a human squinting at a terminal.
//
// Regenerate after intentional design changes:
//
//	UPDATE_SNAPSHOTS=1 go test ./internal/cli/ -run TestOutputSnapshots
//
// Then eyeball `make preview` (renders the goldens to SVGs) and commit both.
// Goldens are colorless (tests run without a TTY); color choices live in
// internal/output/brand.go and are reviewed there.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/cli"
)

const snapshotAudienceRules = `{"groups":[{"conditions":[{"field":"totalRenewals","operator":"greaterThan","value":"3"},{"field":"country","operator":"is","value":"DE"}]},{"conditions":[{"field":"totalSpent","operator":"greaterThan","value":"100","currency":"EUR"}]}]}`

func snapshotServer(t *testing.T) *httptest.Server {
	t.Helper()
	snapshotIteration := `{"object":"experiment_iteration","id":"expiter_snap2","iteration_number":2,"started_at":1785000000000,"ended_at":null,"is_current":true}`
	snapshotEarlierIteration := `{"object":"experiment_iteration","id":"expiter_snap1","iteration_number":1,"started_at":1784300000000,"ended_at":1785000000000,"is_current":false}`
	snapshotPinnedAudience := `{"object":"pinned_audience","name":null,"pinned_at":1785000000000,"rules":{"groups":[{"conditions":[{"field":"country","operator":"isAnyOf","value":"US"},{"field":"platform","operator":"is","value":"iOS"}]},{"conditions":[{"field":"country","operator":"isAnyOf","value":"GB"}]}]}}`
	snapshotIterExperiment := func(status string) string {
		pausedAt := ""
		if status == "paused" {
			pausedAt = `"paused_at":1785100000000,`
		}
		return `{"object":"experiment","id":"exp_iter","display_name":"Annual price","status":"` + status + `","created_at":1784297950368,"updated_at":1785000000000,"started_at":1784300000000,` + pausedAt + `"enrollment_percentage":50,"audience_id":"aud_snap","pinned_audience":` + snapshotPinnedAudience + `,"iteration":` + snapshotIteration + `,"variants":[{"key":"a","is_control":true,"offering":{"id":"ofrng_control"},"placements":null},{"key":"c","is_control":false,"offering":{"id":"ofrng_annual"},"placements":null}]}`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/projects/proj_snap/flows/wf_snap" || r.URL.Path == "/projects/proj_snap/flows/wf_stale" || r.URL.Path == "/projects/proj_snap/flows/wf_sibling":
			fmt.Fprintf(w, `{"id":%q,"object":"flow","revision":4,"type":"paywall","steps":{"welcome":{"type":"screen","screen":{"components_config":{}}},"pricing":{"type":"screen","screen":{"components_config":{}}}}}`, path.Base(r.URL.Path))
		case r.URL.Path == "/editor/v3/stream/apply":
			io.WriteString(w, "data: {\"type\":\"run.started\",\"session_id\":\"sess_snap\"}\n\n")
			var req struct {
				WorkflowContext struct {
					WorkflowID string `json:"workflow_id"`
				} `json:"workflow_context"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			switch req.WorkflowContext.WorkflowID {
			case "wf_sibling":
				io.WriteString(w, "data: {\"type\":\"run.completed\",\"session_id\":\"sess_snap\",\"revision\":5,\"editor_url\":\"https://app.revenuecat.com/projects/snap/flows/wf_sibling/editor\",\"edited_step_ids\":[\"pricing\",\"welcome\"]}\n\n")
			case "wf_stale":
				io.WriteString(w, "data: {\"type\":\"run.failed\",\"session_id\":\"sess_snap\",\"error\":{\"code\":\"save_stale\",\"message\":\"The flow changed while Astra was editing it. Try again.\"}}\n\n")
			default:
				io.WriteString(w, "data: {\"type\":\"run.completed\",\"session_id\":\"sess_snap\",\"revision\":5,\"editor_url\":\"https://app.revenuecat.com/projects/snap/flows/wf_snap/editor\",\"edited_step_ids\":[\"welcome\"],\"result_screenshots\":[{\"color_scheme\":\"light\",\"mime_type\":\"image/png\",\"data_base64\":\"UE5H\"},{\"color_scheme\":\"dark\",\"mime_type\":\"image/png\",\"data_base64\":\"UE5H\"}]}\n\n")
			}
		case strings.HasSuffix(r.URL.Path, "/experiments/exp_snap/actions/stop"):
			io.WriteString(w, `{"id":"exp_snap","display_name":"Price paywall","status":"stopped"}`)
		case strings.HasSuffix(r.URL.Path, "/targeting_rules/chkptrule_snap"):
			if r.Method == http.MethodPost {
				io.WriteString(w, `{"id":"chkptrule_snap","rule_type":"checkpoint","state":"active","display_name":"Onboarding","flow_id":"wf_new","audience_id":"aud_new","checkpoints":[{"checkpoint_id":"chkpt_new","position":0}]}`)
			} else {
				io.WriteString(w, `{"id":"chkptrule_snap","rule_type":"checkpoint","state":"scheduled","display_name":"Onboarding","flow_id":"wf_original","audience_id":"aud_original","checkpoints":[{"checkpoint_id":"chkpt_original","position":0}],"schedule":{"start_date":"2030-12-01T00:00:00Z"}}`)
			}
		case strings.HasSuffix(r.URL.Path, "/targeting_rules/trle_custom"):
			io.WriteString(w, `{"object":"targeting_rule","id":"trle_custom","rule_type":"legacy","state":"active","display_name":"Loyal customers","offering_id":"ofrng_loyal","audience_id":"aud_hidden","audience_rules":`+snapshotAudienceRules+`,"conditions":[]}`)
		case strings.HasSuffix(r.URL.Path, "/targeting_rules/trle_custom/actions/duplicate"):
			io.WriteString(w, `{"object":"targeting_rule","id":"trle_copy","rule_type":"legacy","state":"inactive","display_name":"Loyal customers (copy)","offering_id":"ofrng_loyal","audience_id":"aud_hidden","audience_rules":`+snapshotAudienceRules+`,"conditions":[]}`)
		case strings.HasSuffix(r.URL.Path, "/targeting_rules/trle_snap"):
			io.WriteString(w, `{"object":"targeting_rule","id":"trle_snap","rule_type":"legacy","state":"active","display_name":"US annual paywall","offering_id":"ofrng_us","conditions":[{"field":"platform","operator":"in","value":["ios"]}],"placements":{"fallback_offering_id":"ofrng_default","placement_offerings":[{"placement_identifier":"onboarding","offering_id":"ofrng_us"}]},"schedule":{"start_date":"2026-09-25T12:00:00Z","end_date":null}}`)
		case strings.HasSuffix(r.URL.Path, "/targeting_rules"):
			if r.Method == http.MethodPost {
				var body struct {
					DisplayName string `json:"display_name"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.DisplayName == "Holiday paywall" {
					io.WriteString(w, `{"object":"targeting_rule","id":"trle_holiday","rule_type":"legacy","state":"active","display_name":"Holiday paywall","offering_id":"ofrng_holiday","schedule":{"start_date":"2030-12-01T00:00:00Z","end_date":"2030-12-31T23:59:59Z"}}`)
				} else if body.DisplayName == "Onboarding" {
					io.WriteString(w, `{"id":"chkptrule_snap","rule_type":"checkpoint","state":"active","display_name":"Onboarding","flow_id":"wf_new","audience_id":"aud_new","checkpoints":[{"checkpoint_id":"chkpt_new","position":3}]}`)
				} else {
					io.WriteString(w, `{"object":"targeting_rule","id":"trle_snap","rule_type":"legacy","state":"active","display_name":"Default paywall","offering_id":"ofrng_default"}`)
				}
			} else {
				io.WriteString(w, `{"object":"list","items":[{"object":"targeting_rule","id":"trle_snap","rule_type":"legacy","state":"active","display_name":"US annual paywall","offering_id":"ofrng_us"}],"next_page":null,"url":"/projects/proj_snap/targeting_rules"}`)
			}
		case strings.HasSuffix(r.URL.Path, "/experiments/exp_snap/actions/start"):
			io.WriteString(w, `{"object":"experiment","id":"exp_snap","display_name":"New paywall","status":"running","created_at":1784297950368,"updated_at":1784297950368}`)

		case strings.HasSuffix(r.URL.Path, "/experiments/exp_iter/actions/pause"):
			io.WriteString(w, snapshotIterExperiment("paused"))
		case strings.HasSuffix(r.URL.Path, "/experiments/exp_iter") && r.URL.Query().Get("iteration_id") == "expiter_snap1":
			io.WriteString(w, `{"object":"experiment","id":"exp_iter","display_name":"Annual price","status":"running","created_at":1784297950368,"updated_at":1785000000000,"started_at":1784300000000,"enrollment_percentage":20,"iteration":`+snapshotEarlierIteration+`,"variants":[{"key":"a","is_control":true,"offering":{"id":"ofrng_control"},"placements":null},{"key":"b","is_control":false,"offering":{"id":"ofrng_monthly"},"placements":null}]}`)
		case strings.HasSuffix(r.URL.Path, "/experiments/exp_iter"):
			io.WriteString(w, snapshotIterExperiment("running"))
		case strings.HasSuffix(r.URL.Path, "/experiments/exp_iter/iterations"):
			io.WriteString(w, `{"object":"list","items":[{"object":"experiment_iteration_summary","id":"expiter_snap2","iteration_number":2,"started_at":1785000000000,"ended_at":null,"is_current":true,"changes":[{"type":"variant_added","variant_added":{"key":"c","offering":{"id":"ofrng_annual"}}},{"type":"variant_removed","variant_removed":{"key":"b","offering":{"id":"ofrng_monthly"}}},{"type":"audience_changed","audience_changed":{"previous":null,"current":`+snapshotPinnedAudience+`}}]},{"object":"experiment_iteration_summary","id":"expiter_snap1","iteration_number":1,"started_at":1784300000000,"ended_at":1785000000000,"is_current":false,"changes":[]}],"next_page":null,"url":"/projects/proj_snap/experiments/exp_iter/iterations"}`)
		case strings.HasSuffix(r.URL.Path, "/experiments/exp_iter/results"):
			iteration := snapshotIteration
			if r.URL.Query().Get("iteration_id") == "expiter_snap1" {
				iteration = snapshotEarlierIteration
			}
			io.WriteString(w, `{"object":"experiment_results","currency":"USD","control_variant":"a","iteration":`+iteration+`,"sections":[{"object":"experiment_results_section","section":"Conversion","metrics":[{"name":"trial_conversion_rate","unit":"%"}],"segments":[{"object":"experiment_results_segment","id":"total","display_name":"Total","is_total":true}],"values":[{"object":"experiment_results_value","metric":0,"segment":0,"variant":"a","value":12.5,"change":null,"credible_interval":null,"lift_credible_interval":null},{"object":"experiment_results_value","metric":0,"segment":0,"variant":"c","value":14.0,"change":12,"credible_interval":null,"lift_credible_interval":null}]}],"statistics":[],"predicted_ltv":null}`)
		case strings.HasSuffix(r.URL.Path, "/experiments"):
			io.WriteString(w, `{"items":[{"id":"exp_snap","display_name":"Four variants","status":"draft","iteration":null,"variants":[{"key":"a","is_control":true,"offering":{"id":"ofrng_a"}},{"key":"b","is_control":false,"offering":{"id":"ofrng_b"}},{"key":"c","is_control":false,"offering":{"id":"ofrng_c"}},{"key":"e","is_control":false,"offering":{"id":"ofrng_e"}}]},{"id":"exp_iter","display_name":"Annual price","status":"running","iteration":`+snapshotIteration+`,"variants":[{"key":"a","is_control":true,"offering":{"id":"ofrng_control"}},{"key":"c","is_control":false,"offering":{"id":"ofrng_annual"}}]}],"next_page":null}`)
		case strings.HasSuffix(r.URL.Path, "/experiments/exp_snap"):
			io.WriteString(w, `{"object":"experiment","id":"exp_snap","display_name":"Price — paywall","status":"draft","created_at":1784297950368,"updated_at":1784297950368,"total_running_time_seconds":1989824,"enrollment_percentage":50,"variants":[{"key":"a","is_control":true,"offering":{"id":"ofrng_control","display_name":"Control","paywall_id":"pw_control"},"placements":{"fallback_offering":null,"placement_offerings":[{"placement_identifier":"onboarding","offering":{"id":"ofrng_control"}}]}},{"key":"b","is_control":false,"offering":{"id":"ofrng_treatment","display_name":"Treatment","paywall_id":"pw_treatment"},"placements":{"fallback_offering":null,"placement_offerings":[{"placement_identifier":"onboarding","offering":{"id":"ofrng_treatment"}}]}},{"key":"e","is_control":false,"offering":{"id":"ofrng_extra"},"placements":{"fallback_offering":null,"placement_offerings":[{"placement_identifier":"onboarding","offering":null}]}}],"targeting_conditions":[{"field":"platform","operator":"in","value":["ios"]}],"experiment_type":"paywall_design","primary_metric":"initial_conversion_rate","secondary_metrics":["realized_ltv_per_customer","trial_conversion_rate"],"enrollment_mode":"only_new","experiment_duration_settings":{"chance_to_win_percentage":95},"conflicts":[{"id":"exp_other"}]}`)
		case strings.HasSuffix(r.URL.Path, "/experiments/exp_opaque/results"):
			fixture, err := os.ReadFile("testdata/experiment-results-opaque-keys.json")
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write(fixture)
		case strings.HasSuffix(r.URL.Path, "/experiments/exp_snap/results"):
			io.WriteString(w, `{"object":"experiment_results","currency":"USD","sections":[{"object":"experiment_results_section","section":"Conversion","metrics":[{"name":"trial_conversion_rate","unit":"%"}],"segments":[{"object":"experiment_results_segment","id":"total","display_name":"Total","is_total":true}],"values":[{"object":"experiment_results_value","metric":0,"segment":0,"variant":"Control","value":12.5,"change":null,"credible_interval":null,"lift_credible_interval":null},{"object":"experiment_results_value","metric":0,"segment":0,"variant":"Treatment","value":15.0,"change":20,"credible_interval":null,"lift_credible_interval":null}]}],"statistics":[{"object":"experiment_results_statistic","metric_name":"trial_conversion_rate","variants":[{"object":"experiment_results_variant_statistic","name":"Control","chance_to_win":null,"chance_to_win_status":"unavailable","credible_interval_lower":0.1,"credible_interval_upper":0.15,"credible_interval_status":"ok","lift_credible_interval_lower":null,"lift_credible_interval_upper":null,"lift_credible_interval_status":"unavailable"},{"object":"experiment_results_variant_statistic","name":"Treatment","chance_to_win":0.98,"chance_to_win_status":"ok","credible_interval_lower":0.11,"credible_interval_upper":0.18,"credible_interval_status":"ok","lift_credible_interval_lower":-5,"lift_credible_interval_upper":22,"lift_credible_interval_status":"ok"}]}],"predicted_ltv":null}`)
		case strings.HasSuffix(r.URL.Path, "/charts/ad_revenue") && r.URL.Query().Get("segment") == "ad_placement":
			io.WriteString(w, `{"object":"chart_data","display_name":"Ad Revenue","resolution":"day","measures":[{"display_name":"Impressions","chartable":false,"unit":"#"},{"display_name":"Revenue","chartable":true,"unit":"$"}],"segments":[{"display_name":"Total","is_total":true},{"display_name":"level_end","is_total":false},{"display_name":"home_banner","is_total":false}],"values":[{"cohort":1784246400,"measure":0,"segment":0,"value":21720,"incomplete":false}],"summary":{"total":{"Total":{"Impressions":21720,"Revenue":35.84},"level_end":{"Impressions":2520,"Revenue":20.16},"home_banner":{"Impressions":19200,"Revenue":15.68}}}}`)
		case strings.HasSuffix(r.URL.Path, "/ads/onboarding"):
			io.WriteString(w, `{"object":"list","items":[{"object":"ads_onboarding_app","app_id":"app_snap1","onboarding_status":"live","detected_sdk":{"framework":"native","sdk_version":"5.107.0"},"framework":"native","mediator":"admob","ilrd_confirmed":true,"has_recent_sandbox_events":true,"has_recent_production_events":true,"verified_at":1784241909459,"completed_at":1784241909459}],"next_page":null}`)
		case strings.HasSuffix(r.URL.Path, "/ads/admob_connection"):
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"object":"error","type":"authorization_error","message":"The API key needs at least the project_configuration:integrations:read permission defined"}`)
		case strings.HasSuffix(r.URL.Path, "/ads/integration_warnings"):
			io.WriteString(w, `{"object":"list","items":[{"object":"ad_integration_warning","key":"ad_format_missing_revenue:app_open","severity":"warning","title":"No revenue for app open ads","message":"Your app reported 5,600 app open impressions in the last 7 days but no revenue.","docs_url":"https://www.revenuecat.com/docs/ad-monetization","evidence":{"ad_format":"app_open","impressions":5600}}],"next_page":null}`)
		case strings.HasSuffix(r.URL.Path, "/ads/sandbox_events") && r.URL.Query().Get("limit") == "10":
			io.WriteString(w, `{"object":"list","items":[{"object":"ad_sandbox_event","id":"evt_2","type":"ad_revenue","occurred_at":1784241969459,"ad_format":"rewarded","placement":"level_end","platform":"iOS","revenue_in_usd":0.0125,"mediator_name":"AdMob","network_name":"AdMob","app_version":"1.0","sdk_version":"5.107.0","impression_id":"imp_1"},{"object":"ad_sandbox_event","id":"evt_1","type":"ad_failed_to_load","occurred_at":1784241909459,"ad_format":"banner","placement":null,"platform":"Android","revenue_in_usd":null,"mediator_name":"AdMob","network_name":null,"app_version":"1.0","sdk_version":"8.4.0","impression_id":null}],"next_page":null}`)
		case strings.HasSuffix(r.URL.Path, "/customers/cus_snap/ads/stats") && r.URL.Query().Get("environment") == "production":
			io.WriteString(w, `{"object":"customer.ad_stats","impressions_count":28,"clicks_count":12,"revenue_in_usd":0.797735,"first_impression_at":1784241909459,"last_impression_at":1785000000000,"fill_rate":96.55172413793103,"ctr":42.857142857142854,"rpm_in_usd":28.490535714285716}`)
		case strings.HasSuffix(r.URL.Path, "/customers/cus_snap/ads/reward_grants") && r.URL.Query().Get("limit") == "20":
			io.WriteString(w, `{"object":"list","items":[{"object":"customer.ad_reward_grant","id":"grant_2","entitlement_id":"entl_pro","entitlement_lookup_key":"pro","granted_at":1785000000000,"expires_at":1785003600000,"mediator":"admob","ad_unit_id":"ca-app-pub-3940256099942544/1712485313","ad_unit_display_name":"Level end reward","client_transaction_id":"txn_2"},{"object":"customer.ad_reward_grant","id":"grant_1","entitlement_id":null,"entitlement_lookup_key":"old_pro","granted_at":1784241909459,"expires_at":1784243709459,"mediator":"admob","ad_unit_id":"ca-app-pub-3940256099942544/5224354917","ad_unit_display_name":null,"client_transaction_id":"txn_1"}],"next_page":null}`)
		case strings.HasSuffix(r.URL.Path, "/customers/cus_snap/events") && r.URL.Query().Get("environment") == "production":
			io.WriteString(w, `{"object":"list","items":[{"object":"customer.event","id":"evt_3","type":"VIRTUAL_CURRENCY_TRANSACTION","created_at":1785000000000,"occurred_at":1785000000000,"body":{"source":"ad_reward","adjustments":[{"amount":5,"currency":{"code":"COINS","name":"Coins"}},{"amount":1,"currency":{"code":"GEMS","name":"Gems"}}]}},{"object":"customer.event","id":"evt_2","type":"VIRTUAL_CURRENCY_TRANSACTION","created_at":1784900000000,"occurred_at":1784900000000,"body":{"source":"admin_api","adjustments":[{"amount":3,"currency":{"code":"COINS","name":"Coins"}}]}},{"object":"customer.event","id":"evt_1","type":"INITIAL_PURCHASE","created_at":1784241909459,"body":{}}],"next_page":null}`)
		case strings.HasSuffix(r.URL.Path, "/offerings/ofrng_snap/actions/duplicate"):
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"object":"offering","id":"ofrng_snapcopy","lookup_key":"default_v2","display_name":"Default v2","is_current":false,"state":"active","created_at":1784297950368,"project_id":"proj_snap","paywall_id":"pw_snapcopy","default_flow_id":"wf_snapcopy"}`)
		case strings.HasSuffix(r.URL.Path, "/offerings/ofrng_snap"):
			io.WriteString(w, `{"object":"offering","id":"ofrng_snap","lookup_key":"default","display_name":"Default","is_current":true,"created_at":1784297950368,"project_id":"proj_snap"}`)
		case strings.HasSuffix(r.URL.Path, "/apps/app_snap1"):
			io.WriteString(w, `{"object":"app","id":"app_snap1","name":"Moodly (App Store)","type":"app_store","created_at":1784241909459,"project_id":"proj_snap","app_store":{"bundle_id":"com.example.moodly","subscription_key_configured":true,"app_store_connect_api_key_configured":false}}`)
		case strings.HasSuffix(r.URL.Path, "/projects"):
			io.WriteString(w, `{"object":"list","items":[{"id":"proj_snap","name":"Moodly"},{"id":"proj_snap2","name":"Moodly Staging"}],"next_page":null}`)
		case strings.HasSuffix(r.URL.Path, "/proj_snap2/apps"):
			io.WriteString(w, `{"object":"list","items":[{"object":"app","id":"app_snap3","name":"Moodly Staging (App Store)","type":"app_store","created_at":1784241909459,"project_id":"proj_snap2","app_store":{"bundle_id":"com.example.moodly","subscription_key_configured":true,"app_store_connect_api_key_configured":true}}],"next_page":null,"url":"/apps"}`)
		case strings.HasSuffix(r.URL.Path, "/apps"):
			io.WriteString(w, `{"object":"list","items":[{"object":"app","id":"app_snap1","name":"Moodly (App Store)","type":"app_store","created_at":1784241909459,"project_id":"proj_snap","app_store":{"bundle_id":"com.example.moodly","subscription_key_configured":true,"app_store_connect_api_key_configured":false}},{"object":"app","id":"app_snap2","name":"Test Store","type":"test_store","created_at":1784241905823,"project_id":"proj_snap"}],"next_page":null,"url":"/apps"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"object":"error","type":"resource_missing","message":"not found"}`)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestOutputSnapshots(t *testing.T) {
	server := snapshotServer(t)
	t.Setenv("RC_BASE_URL", server.URL)
	t.Setenv("RC_PAYWALL_AI_BASE_URL", server.URL)

	scenarios := []struct {
		name string
		args []string
	}{
		{"version", []string{"version"}},
		{"api-describe", []string{"api", "describe", "list-customer-events"}},
		{"auth-status-logged-out", []string{"auth", "status", "--no-input"}},
		{"offerings-show", []string{"offerings", "show", "ofrng_snap", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"offerings-duplicate-flow", []string{"offerings", "duplicate", "ofrng_snap", "--lookup-key", "default_v2", "--display-name", "Default v2", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-list", []string{"experiments", "list", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-show", []string{"experiments", "show", "exp_snap", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-results", []string{"experiments", "results", "exp_snap", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-show-iteration", []string{"experiments", "show", "exp_iter", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-show-earlier-iteration", []string{"experiments", "show", "exp_iter", "--iteration", "expiter_snap1", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-iterations", []string{"experiments", "iterations", "exp_iter", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-results-iteration", []string{"experiments", "results", "exp_iter", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-results-earlier-iteration", []string{"experiments", "results", "exp_iter", "--iteration", "expiter_snap1", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-pause-iteration", []string{"experiments", "pause", "exp_iter", "--yes", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-results-opaque-keys", []string{"experiments", "results", "exp_opaque", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-stop", []string{"experiments", "stop", "exp_snap", "--yes", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"experiments-start", []string{"experiments", "start", "exp_snap", "--yes", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"targeting-update-checkpoint", []string{"targeting", "update", "chkptrule_snap", "--config", "testdata/checkpoint-targeting-update.json", "--yes", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"targeting-list", []string{"targeting", "list", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"targeting-show", []string{"targeting", "show", "trle_snap", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"targeting-duplicate", []string{"targeting", "duplicate", "trle_custom", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"targeting-create-active", []string{"targeting", "create", "--name", "Default paywall", "--offering", "ofrng_default", "--state", "active", "--yes", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"targeting-create-checkpoint", []string{"targeting", "create", "--config", "testdata/checkpoint-targeting-create.json", "--yes", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"targeting-create-scheduled", []string{"targeting", "create", "--config", "testdata/scheduled-targeting.json", "--yes", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"apps-list", []string{"apps", "list", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"apps-list-all-projects", []string{"apps", "list", "--all-projects", "--bundle-id", "com.example.moodly", "--no-input", "--api-key", "sk_snap"}},
		{"error-not-found", []string{"offerings", "show", "ofrng_missing", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"flows-edit-saved", []string{"flows", "edit", "wf_snap", "--step-ids", "welcome", "--prompt", "Bolder CTA", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"flows-edit-stale-revision", []string{"flows", "edit", "wf_stale", "--step-ids", "welcome", "--prompt", "Bolder CTA", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"flows-edit-whole-flow-saved", []string{"flows", "edit", "wf_snap", "--prompt", "Bolder CTA", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"flows-edit-sibling", []string{"flows", "edit", "wf_sibling", "--step-ids", "welcome", "--prompt", "Bolder CTA", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"charts-show-segment", []string{"charts", "show", "ad_revenue", "--segment", "ad_placement", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"ads-status", []string{"ads", "status", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"customers-ads", []string{"customers", "ads", "cus_snap", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
		{"apps-apple-setup", []string{"apps", "apple", "setup", "app_snap1", "--no-input", "--project-id", "proj_snap", "--api-key", "sk_snap"}},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			configDir := t.TempDir()
			t.Setenv("RC_CONFIG_DIR", configDir)
			var b strings.Builder
			fmt.Fprintf(&b, "$ rc %s\n", strings.Join(sc.args, " "))
			root := cli.NewRootCmd("test")
			// A shared writer preserves terminal ordering across stdout and stderr.
			root.SetOut(&b)
			root.SetErr(&b)
			root.SetArgs(sc.args)
			err := root.ExecuteContext(context.Background())
			if err != nil {
				fmt.Fprintf(&b, "(exit: %v)\n", err)
			}
			got := strings.ReplaceAll(b.String(), configDir, "<config-dir>")

			golden := filepath.Join("testdata", "snapshots", sc.name+".golden")
			if os.Getenv("UPDATE_SNAPSHOTS") != "" {
				if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("missing golden %s — run UPDATE_SNAPSHOTS=1 go test ./internal/cli/ -run TestOutputSnapshots", golden)
			}
			if string(want) != got {
				t.Errorf("output changed vs %s\n--- want\n%s\n--- got\n%s\nIf intentional: UPDATE_SNAPSHOTS=1 go test ./internal/cli/ -run TestOutputSnapshots, review `make preview`, commit both.", golden, want, got)
			}
		})
	}
}

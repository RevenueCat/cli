package api

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/google/uuid"
)

type ChartsService struct{ c *Client }

// ValidChartNames is the closed enum the API enforces server-side: the
// chart_name enum of get-chart-data in docs/specs/openapi-cli.yaml (a test
// keeps them equal). Kept here so we can validate locally and offer shell
// completion.
var ValidChartNames = []string{
	"actives", "actives_movement", "actives_new", "ad_arpdau", "ad_clicks",
	"ad_ctr", "ad_fill_rate", "ad_impressions", "ad_monetized_customers",
	"ad_revenue", "ad_reward_acceptance_rate", "ad_reward_completion_rate",
	"ad_reward_grants", "ad_rpm", "app_store_save_outcomes",
	"app_store_save_rate_conversion", "arr", "churn", "cohort_explorer",
	"conversion_to_paying", "customers_active", "customers_new",
	"initial_conversion", "ltv_per_customer", "ltv_per_paying_customer", "mrr",
	"mrr_movement", "non-subscription_purchases", "paywall_abandonment",
	"paywall_conversion", "paywall_encounter", "paywall_ltv",
	"prediction_explorer", "refund_rate", "refund_request", "refunds",
	"revenue", "subscription_retention", "subscription_status",
	"trial_cancellation", "trial_conversion", "trial_conversion_rate", "trials",
	"trials_movement", "trials_new",
}

func IsValidChartName(name string) bool {
	idx := sort.SearchStrings(ValidChartNames, name)
	return idx < len(ValidChartNames) && ValidChartNames[idx] == name
}

// ChartData is what GET /charts/{name} returns. Most fields are pass-through:
// the chart shape is highly variable per chart_name and we don't want to lose
// fields by over-modeling.
type ChartData struct {
	DisplayName       string         `json:"display_name,omitempty"`
	Category          string         `json:"category,omitempty"`
	Description       string         `json:"description,omitempty"`
	Resolution        string         `json:"resolution,omitempty"`
	StartDate         int64          `json:"start_date,omitempty"` // unix SECONDS (not millis — note inconsistency)
	EndDate           int64          `json:"end_date,omitempty"`
	LastComputedAt    any            `json:"last_computed_at,omitempty"`
	Measures          []any          `json:"measures,omitempty"`
	Values            []ChartValue   `json:"values,omitempty"`
	Segments          any            `json:"segments,omitempty"`
	Summary           map[string]any `json:"summary,omitempty"`
	UserSelectors     map[string]any `json:"user_selectors,omitempty"`
	UnsupportedParams any            `json:"unsupported_params,omitempty"`
	Object            string         `json:"object,omitempty"`
	YAxis             string         `json:"yaxis,omitempty"`
	YAxisCurrency     string         `json:"yaxis_currency,omitempty"`
}

// ChartValue is one data point in the values array. Cohort is unix seconds.
// Measure and Segment index into Measures and Segments; Segment is only set
// on segmented charts.
type ChartValue struct {
	Cohort     int64   `json:"cohort"`
	Value      float64 `json:"value"`
	Measure    float64 `json:"measure"`
	Segment    *int    `json:"segment,omitempty"`
	Incomplete bool    `json:"incomplete"`
}

// ChartShowOptions controls what the chart endpoint returns.
type ChartShowOptions struct {
	// Resolution: "0"=day "1"=week "2"=month "3"=quarter "4"=year (empty = server default)
	Resolution string
	// StartDate / EndDate are unix seconds (converted to YYYY-MM-DD by Show). Zero means no filter.
	StartDate int64
	EndDate   int64
	// Filters are chart-specific key=value params (from --filter flags).
	Filters map[string]string
	// Segment splits the chart by a segment ID from the chart's options.
	Segment string
}

func (s *ChartsService) Show(ctx context.Context, projectID, name string, opts ChartShowOptions) (*ChartData, error) {
	path, err := getChartDataPath(projectID, GetChartDataParamsChartName(name))
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if opts.Resolution != "" {
		q.Set("resolution", opts.Resolution)
	}
	if opts.StartDate != 0 {
		q.Set("start_date", time.Unix(opts.StartDate, 0).UTC().Format("2006-01-02"))
	}
	if opts.EndDate != 0 {
		q.Set("end_date", time.Unix(opts.EndDate, 0).UTC().Format("2006-01-02"))
	}
	for k, v := range opts.Filters {
		q.Set(k, v)
	}
	if opts.Segment != "" {
		q.Set("segment", opts.Segment)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out ChartData
	err = s.c.do(ctx, http.MethodGet, path, nil, &out)
	return &out, err
}

func (s *ChartsService) Options(ctx context.Context, projectID, name string) (map[string]any, error) {
	path, err := getChartOptionsPath(projectID, GetChartOptionsParamsChartName(name))
	if err != nil {
		return nil, err
	}
	var out map[string]any
	err = s.c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (s *ChartsService) ExportSubscribers(ctx context.Context, projectID, name string, params CreateChartSubscriberListExportParams) (*ChartSubscriberListExport, error) {
	return s.c.CreateChartSubscriberListExport(ctx, projectID, CreateChartSubscriberListExportParamsChartName(name), params)
}

func (s *ChartsService) SubscriberExport(ctx context.Context, projectID, name string, id uuid.UUID) (*ChartSubscriberListExport, error) {
	return s.c.GetChartSubscriberListExport(ctx, projectID, GetChartSubscriberListExportParamsChartName(name), id)
}

func init() {
	sort.Strings(ValidChartNames)
}

func (s *ChartsService) Annotations(ctx context.Context, projectID string, opts ListOptions, filters ListChartAnnotationsParams) (*Page[ChartAnnotation], error) {
	return listPages(ctx, opts, &filters, func(ctx context.Context, p *ListChartAnnotationsParams) (*Page[ChartAnnotation], error) {
		return s.c.ListChartAnnotations(ctx, projectID, p)
	})
}

func (s *ChartsService) CreateAnnotation(ctx context.Context, projectID string, body CreateChartAnnotationRequest) (*ChartAnnotation, error) {
	return s.c.CreateChartAnnotation(ctx, projectID, body)
}

func (s *ChartsService) UpdateAnnotation(ctx context.Context, projectID, id string, body UpdateChartAnnotationRequest) (*ChartAnnotation, error) {
	return s.c.UpdateChartAnnotation(ctx, projectID, id, body)
}

func (s *ChartsService) DeleteAnnotation(ctx context.Context, projectID, id string) (*DeletedObject, error) {
	return s.c.DeleteChartAnnotation(ctx, projectID, id)
}

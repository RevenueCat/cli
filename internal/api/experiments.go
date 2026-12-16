package api

import (
	"context"
	"encoding/json"
	"net/http"
)

type ExperimentsService struct{ c *Client }

type ExperimentOffering struct {
	ID          string `json:"id"`
	Identifier  string `json:"identifier,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	PaywallID   string `json:"paywall_id,omitempty"`
}

type ExperimentCondition struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    any    `json:"value"`
	Context  any    `json:"context,omitempty"`
}

type ExperimentVariantPlacementOffering struct {
	PlacementIdentifier string              `json:"placement_identifier"`
	Offering            *ExperimentOffering `json:"offering"`
}

type ExperimentVariantPlacements struct {
	FallbackOffering   *ExperimentOffering                  `json:"fallback_offering"`
	PlacementOfferings []ExperimentVariantPlacementOffering `json:"placement_offerings"`
}

type ExperimentVariant struct {
	Object     string                       `json:"object"`
	Key        string                       `json:"key"`
	IsControl  bool                         `json:"is_control"`
	Offering   *ExperimentOffering          `json:"offering"`
	Placements *ExperimentVariantPlacements `json:"placements"`
}

type ExperimentDurationSettings struct {
	ConversionRatePercentage          *float64 `json:"conversion_rate_percentage,omitempty"`
	DailyEnrolledCustomers            *int     `json:"daily_enrolled_customers,omitempty"`
	MinimumDetectableEffectPercentage *int     `json:"minimum_detectable_effect_percentage,omitempty"`
	ChanceToWinPercentage             *int     `json:"chance_to_win_percentage,omitempty"`
	ConversionRateIsOverride          *bool    `json:"conversion_rate_percentage_is_override,omitempty"`
	DailyEnrolledIsOverride           *bool    `json:"daily_enrolled_customers_is_override,omitempty"`
}

type ExperimentConflict struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
}

type ExperimentIteration struct {
	Object          string  `json:"object"`
	ID              string  `json:"id"`
	IterationNumber int     `json:"iteration_number"`
	StartedAt       Millis  `json:"started_at"`
	EndedAt         *Millis `json:"ended_at"`
	IsCurrent       bool    `json:"is_current"`
}

// ExperimentIterationSummary is an iteration as the iterations list returns it.
type ExperimentIterationSummary struct {
	ExperimentIteration
	Changes []ExperimentIterationChange `json:"changes"`
}

// ExperimentIterationChange holds its details in the field named by Type.
type ExperimentIterationChange struct {
	Type            string                             `json:"type"`
	VariantAdded    *ExperimentIterationVariantChange  `json:"variant_added,omitempty"`
	VariantRemoved  *ExperimentIterationVariantChange  `json:"variant_removed,omitempty"`
	AudienceChanged *ExperimentIterationAudienceChange `json:"audience_changed,omitempty"`
}

type ExperimentIterationVariantChange struct {
	Key      string              `json:"key"`
	Offering *ExperimentOffering `json:"offering"`
}

// ExperimentIterationAudienceChange has a nil audience when the iteration
// targets everyone.
type ExperimentIterationAudienceChange struct {
	Previous *ExperimentPinnedAudience `json:"previous"`
	Current  *ExperimentPinnedAudience `json:"current"`
}

type ExperimentPinnedAudience struct {
	Object   string          `json:"object"`
	Name     *string         `json:"name"`
	PinnedAt Millis          `json:"pinned_at"`
	Rules    json.RawMessage `json:"rules"`
}

// ParsedRules returns the rules when the API sent a groups list and each group
// has a conditions list. Empty lists mean everyone. A missing or unreadable
// list returns false.
func (a *ExperimentPinnedAudience) ParsedRules() (AudienceRules, bool) {
	return parseAudienceRules(a.Rules)
}

// ParsedAudienceRules reads the custom rules in the same way as ParsedRules.
// The API sends audience_rules only for custom rules; AudienceID is then a
// hidden audience that the audiences endpoints do not find.
func (e *Experiment) ParsedAudienceRules() (AudienceRules, bool) {
	if e.AudienceRules == nil {
		return AudienceRules{}, false
	}
	return parseAudienceRules(*e.AudienceRules)
}

func parseAudienceRules(raw json.RawMessage) (AudienceRules, bool) {
	var rules AudienceRules
	if err := json.Unmarshal(raw, &rules); err != nil || rules.Groups == nil {
		return AudienceRules{}, false
	}
	for _, group := range rules.Groups {
		if group.Conditions == nil {
			return AudienceRules{}, false
		}
	}
	return rules, true
}

type Experiment struct {
	Object              string                      `json:"object"`
	ID                  string                      `json:"id"`
	DisplayName         string                      `json:"display_name"`
	Status              string                      `json:"status"`
	CreatedAt           Millis                      `json:"created_at"`
	UpdatedAt           Millis                      `json:"updated_at"`
	StartedAt           *Millis                     `json:"started_at,omitempty"`
	StoppedAt           *Millis                     `json:"stopped_at,omitempty"`
	PausedAt            *Millis                     `json:"paused_at,omitempty"`
	ResumedAt           *Millis                     `json:"resumed_at,omitempty"`
	TotalRunningSeconds *int                        `json:"total_running_time_seconds,omitempty"`
	EnrollmentPercent   *int                        `json:"enrollment_percentage,omitempty"`
	Priority            *int                        `json:"priority,omitempty"`
	Iteration           *ExperimentIteration        `json:"iteration"`
	Variants            []ExperimentVariant         `json:"variants"`
	Notes               *string                     `json:"notes,omitempty"`
	ExperimentType      *string                     `json:"experiment_type,omitempty"`
	PrimaryMetric       *string                     `json:"primary_metric,omitempty"`
	SecondaryMetrics    []string                    `json:"secondary_metrics,omitempty"`
	EnrollmentMode      *string                     `json:"enrollment_mode,omitempty"`
	AudienceID          *string                     `json:"audience_id,omitempty"`
	AudienceRules       *json.RawMessage            `json:"audience_rules,omitempty"`
	TargetingConditions []ExperimentCondition       `json:"targeting_conditions,omitempty"`
	PinnedAudience      *ExperimentPinnedAudience   `json:"pinned_audience,omitempty"`
	DurationSettings    *ExperimentDurationSettings `json:"experiment_duration_settings,omitempty"`
	Conflicts           []ExperimentConflict        `json:"conflicts,omitempty"`
}

type ListExperimentsOptions struct {
	ListOptions
	Status string
}

func (s *ExperimentsService) List(ctx context.Context, projectID string, opts ListExperimentsOptions) (*Page[Experiment], error) {
	params := &ListExperimentsParams{Status: optional(ListExperimentsParamsStatus(opts.Status))}
	return listPages(ctx, opts.ListOptions, params, func(ctx context.Context, p *ListExperimentsParams) (*Page[Experiment], error) {
		return s.c.ListExperiments(ctx, projectID, p)
	})
}

// ExperimentGetOptions selects the iteration whose setup Get returns. An empty
// IterationID returns the current iteration.
type ExperimentGetOptions struct {
	IterationID    string
	ExpandPaywalls bool
}

func (s *ExperimentsService) Get(ctx context.Context, projectID, id string, opts ExperimentGetOptions) (*Experiment, error) {
	p := &GetExperimentParams{}
	if opts.ExpandPaywalls {
		p.Expand = &[]GetExperimentParamsExpand{GetExperimentParamsExpandOfferingPaywall}
	}
	if opts.IterationID != "" {
		p.IterationID = &opts.IterationID
	}
	return s.c.GetExperiment(ctx, projectID, id, p)
}

func (s *ExperimentsService) ListIterations(ctx context.Context, projectID, id string, opts ListOptions) (*Page[ExperimentIterationSummary], error) {
	return listPages(ctx, opts, &ListExperimentIterationsParams{}, func(ctx context.Context, p *ListExperimentIterationsParams) (*Page[ExperimentIterationSummary], error) {
		return s.c.ListExperimentIterations(ctx, projectID, id, p)
	})
}

type ExperimentResults struct {
	ControlVariant string                      `json:"control_variant,omitempty"`
	Object         string                      `json:"object"`
	Sections       []ExperimentResultsSection  `json:"sections"`
	Currency       string                      `json:"currency"`
	Statistics     []ExperimentResultStatistic `json:"statistics"`
	PredictedLTV   *ExperimentPredictedLTV     `json:"predicted_ltv"`
	Iteration      *ExperimentIteration        `json:"iteration"`
}

type ExperimentResultsSection struct {
	Object      string                    `json:"object"`
	Section     string                    `json:"section"`
	Description *string                   `json:"description,omitempty"`
	Metrics     []ExperimentResultMetric  `json:"metrics"`
	Segments    []ExperimentResultSegment `json:"segments"`
	Values      []ExperimentResultValue   `json:"values"`
}

type ExperimentResultMetric struct {
	Name   string `json:"name"`
	Unit   string `json:"unit,omitempty"`
	Effect string `json:"effect,omitempty"`
}

type ExperimentResultSegment struct {
	Object      string `json:"object"`
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	IsTotal     bool   `json:"is_total"`
}

type ExperimentResultValue struct {
	Object               string   `json:"object"`
	Metric               int      `json:"metric"`
	Segment              int      `json:"segment"`
	Variant              string   `json:"variant"`
	Value                *float64 `json:"value"`
	Change               *float64 `json:"change"`
	CredibleInterval     any      `json:"credible_interval"`
	LiftCredibleInterval any      `json:"lift_credible_interval"`
}

type ExperimentResultStatistic struct {
	Object     string            `json:"object"`
	MetricName string            `json:"metric_name"`
	Variants   []json.RawMessage `json:"variants"`
}

type ExperimentResultVariantStatistic struct {
	Object                     string   `json:"object"`
	Name                       string   `json:"name"`
	ChanceToWin                *float64 `json:"chance_to_win"`
	ChanceToWinStatus          string   `json:"chance_to_win_status"`
	CredibleIntervalLower      *float64 `json:"credible_interval_lower"`
	CredibleIntervalUpper      *float64 `json:"credible_interval_upper"`
	CredibleIntervalStatus     string   `json:"credible_interval_status"`
	LiftCredibleIntervalLower  *float64 `json:"lift_credible_interval_lower"`
	LiftCredibleIntervalUpper  *float64 `json:"lift_credible_interval_upper"`
	LiftCredibleIntervalStatus string   `json:"lift_credible_interval_status"`
}

type ExperimentPredictedLTV struct {
	Object                 string `json:"object"`
	PredictedWinnerVariant string `json:"predicted_winner_variant"`
	Confidence             int    `json:"confidence"`
}

type ExperimentResultsOptions struct {
	Platform       string
	Country        string
	ExposureStatus string
	Currency       string
	IterationID    string
}

type ExperimentCreate struct {
	DisplayName                string          `json:"display_name"`
	EnrollmentPercentage       int             `json:"enrollment_percentage"`
	OfferingAID                string          `json:"offering_a_id"`
	OfferingBID                string          `json:"offering_b_id"`
	OfferingCID                *string         `json:"offering_c_id,omitempty"`
	OfferingDID                *string         `json:"offering_d_id,omitempty"`
	AudienceID                 *string         `json:"audience_id,omitempty"`
	Placements                 json.RawMessage `json:"placements,omitempty"`
	Notes                      *string         `json:"notes,omitempty"`
	ExperimentType             *string         `json:"experiment_type,omitempty"`
	PrimaryMetric              string          `json:"primary_metric"`
	SecondaryMetrics           []string        `json:"secondary_metrics,omitempty"`
	EnrollmentMode             *string         `json:"enrollment_mode,omitempty"`
	ExperimentDurationSettings json.RawMessage `json:"experiment_duration_settings,omitempty"`
}

// ExperimentCreate and ExperimentUpdate pass placements and duration settings
// through as raw JSON, so they post via c.do rather than the generated request types.
type ExperimentUpdate map[string]json.RawMessage

func (s *ExperimentsService) Create(ctx context.Context, projectID string, body ExperimentCreate) (*Experiment, error) {
	path, err := createExperimentPath(projectID)
	if err != nil {
		return nil, err
	}
	var out Experiment
	if err := s.c.do(ctx, http.MethodPost, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *ExperimentsService) Update(ctx context.Context, projectID, id string, body ExperimentUpdate) (*Experiment, error) {
	path, err := updateExperimentPath(projectID, id)
	if err != nil {
		return nil, err
	}
	var out Experiment
	if err := s.c.do(ctx, http.MethodPost, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *ExperimentsService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteExperiment(ctx, projectID, id)
	return err
}

func (s *ExperimentsService) Start(ctx context.Context, projectID, id string) (*Experiment, error) {
	return s.c.StartExperiment(ctx, projectID, id)
}

func (s *ExperimentsService) Pause(ctx context.Context, projectID, id string) (*Experiment, error) {
	return s.c.PauseExperiment(ctx, projectID, id)
}

func (s *ExperimentsService) Resume(ctx context.Context, projectID, id string) (*Experiment, error) {
	return s.c.ResumeExperiment(ctx, projectID, id)
}

func (s *ExperimentsService) Stop(ctx context.Context, projectID, id string) (*Experiment, error) {
	return s.c.StopExperiment(ctx, projectID, id)
}

func (s *ExperimentsService) Results(ctx context.Context, projectID, id string, opts ExperimentResultsOptions) (*ExperimentResults, error) {
	return s.c.GetExperimentResults(ctx, projectID, id, &GetExperimentResultsParams{
		Platform:       optional(opts.Platform),
		Country:        optional(Country(opts.Country)),
		ExposureStatus: optional(GetExperimentResultsParamsExposureStatus(opts.ExposureStatus)),
		Currency:       optional(GetExperimentResultsParamsCurrency(opts.Currency)),
		IterationID:    optional(opts.IterationID),
	})
}

package api

import (
	"context"
	"encoding/json"
	"net/http"
)

type ExperimentsService struct{ c *Client }

type ExperimentCondition struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    any    `json:"value"`
	Context  any    `json:"context,omitempty"`
}

// ParsedRules returns the rules when the API sent a groups list and each group
// has a conditions list. Empty lists mean everyone. A missing or unreadable
// list returns false.
func (a *PinnedAudience) ParsedRules() (AudienceRules, bool) {
	var rules AudienceRules
	if err := json.Unmarshal(a.Rules, &rules); err != nil || rules.Groups == nil {
		return AudienceRules{}, false
	}
	for _, group := range rules.Groups {
		if group.Conditions == nil {
			return AudienceRules{}, false
		}
	}
	return rules, true
}

type ListExperimentsOptions struct {
	ListOptions
	Status string
}

func (s *ExperimentsService) List(ctx context.Context, projectID string, opts ListExperimentsOptions) (*Page[Experiment], error) {
	limit, after := opts.cursor()
	return s.c.ListExperiments(ctx, projectID, &ListExperimentsParams{
		Limit:         limit,
		StartingAfter: after,
		Status:        optional(ListExperimentsParamsStatus(opts.Status)),
	})
}

// ListAll follows next_page until every Experiment is loaded, for pickers.
func (s *ExperimentsService) ListAll(ctx context.Context, projectID string) (*Page[Experiment], error) {
	return drain(ctx, func(ctx context.Context, startingAfter *string) (*Page[Experiment], error) {
		return s.c.ListExperiments(ctx, projectID, &ListExperimentsParams{Limit: new(maxPageSize), StartingAfter: startingAfter})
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

func (s *ExperimentsService) ListIterations(ctx context.Context, projectID, id string, opts *ListOptions) (*Page[ExperimentIterationSummary], error) {
	limit, after := opts.cursor()
	return s.c.ListExperimentIterations(ctx, projectID, id, &ListExperimentIterationsParams{Limit: limit, StartingAfter: after})
}

type ExperimentResultsOptions struct {
	Platform       string
	Country        string
	ExposureStatus string
	Currency       string
	IterationID    string
}

// ExperimentUpdate retains explicit nulls in partial updates.
type ExperimentUpdate map[string]json.RawMessage

func (s *ExperimentsService) Create(ctx context.Context, projectID string, body CreateExperimentRequest) (*Experiment, error) {
	return s.c.CreateExperiment(ctx, projectID, body)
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

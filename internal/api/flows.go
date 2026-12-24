package api

import (
	"context"
	"encoding/json"
)

// FlowsService wraps /flows. Feedback surveys are not returned by the API.
type FlowsService struct{ c *Client }

// Flow carries the settings and Steps only when fetched with FlowExpandSteps.
type Flow struct {
	FlowSettings
	ID                    string  `json:"id"`
	Object                string  `json:"object,omitempty"`
	Name                  string  `json:"name"`
	ProjectID             string  `json:"project_id,omitempty"`
	Type                  string  `json:"type"`
	CreatedAt             Millis  `json:"created_at,omitempty"`
	PublishedAt           *Millis `json:"published_at"`
	HasUnpublishedChanges bool    `json:"has_unpublished_changes"`
	Revision              int     `json:"revision"`

	Steps        map[string]json.RawMessage       `json:"steps,omitempty"`
	StepWarnings map[string][]FlowValidationIssue `json:"step_warnings,omitempty"`
}

// Settings are RawMessage so omitted stays unchanged and a literal null clears the field.
type FlowSettings struct {
	DisplayName          *string         `json:"display_name,omitempty"`
	InitialStepID        json.RawMessage `json:"initial_step_id,omitempty"`
	SingleStepFallbackID json.RawMessage `json:"single_step_fallback_id,omitempty"`
	AppID                json.RawMessage `json:"app_id,omitempty"`
	Metadata             json.RawMessage `json:"metadata,omitempty"`
	CustomParameters     json.RawMessage `json:"custom_parameters,omitempty"`
	ContentMaxWidth      json.RawMessage `json:"content_max_width,omitempty"`
}

type UpdateFlow struct {
	FlowSettings
	Revision       int                        `json:"revision"`
	UpdatedSteps   map[string]json.RawMessage `json:"updated_steps,omitempty"`
	DeletedStepIDs []string                   `json:"deleted_step_ids,omitempty"`
}

type CreateFlow struct {
	FlowSettings
	Type  string                     `json:"type,omitempty"`
	Steps map[string]json.RawMessage `json:"steps,omitempty"`
}

// FlowListOptions filters by Flow type. Type and ExcludeType can't be combined.
type FlowListOptions struct {
	ListOptions
	Type        []string
	ExcludeType []string
}

func (s *FlowsService) List(ctx context.Context, projectID string, opts FlowListOptions) (*Page[Flow], error) {
	params := &ListFlowsParams{
		Type:        enumSlice[ListFlowsParamsType](opts.Type),
		ExcludeType: enumSlice[ListFlowsParamsExcludeType](opts.ExcludeType),
	}
	return listPages(ctx, opts.ListOptions, params, func(ctx context.Context, p *ListFlowsParams) (*Page[Flow], error) {
		return s.c.ListFlows(ctx, projectID, p)
	})
}

// FlowExpand names the optional sections get-flow can embed.
type FlowExpand = GetFlowParamsExpand

// FlowExpandSteps adds the draft steps, settings and revision.
const FlowExpandSteps = GetFlowParamsExpandSteps

func (s *FlowsService) GetWithSteps(ctx context.Context, projectID, id string) (*Flow, error) {
	return s.Get(ctx, projectID, id, FlowExpandSteps)
}

func (s *FlowsService) Get(ctx context.Context, projectID, id string, expand ...FlowExpand) (*Flow, error) {
	var params *GetFlowParams
	if len(expand) > 0 {
		params = &GetFlowParams{Expand: &expand}
	}
	return s.c.GetFlow(ctx, projectID, id, params)
}

// FlowVersion selects which version of a Flow get-flow returns.
type FlowVersion = GetFlowParamsVersion

// FlowVersionPublished is what customers are served. It has no custom_parameters.
const FlowVersionPublished = GetFlowParamsVersionPublished

// GetPublished fetches the published steps and settings. The API answers 404 for a Flow that was never published.
func (s *FlowsService) GetPublished(ctx context.Context, projectID, id string) (*Flow, error) {
	expand := []FlowExpand{FlowExpandSteps}
	version := FlowVersionPublished
	return s.c.GetFlow(ctx, projectID, id, &GetFlowParams{Expand: &expand, Version: &version})
}

func (s *FlowsService) Update(ctx context.Context, projectID, id string, body UpdateFlow) (*Flow, error) {
	return s.c.UpdateFlow(ctx, projectID, id, body)
}

func (s *FlowsService) Create(ctx context.Context, projectID string, body CreateFlow) (*Flow, error) {
	return s.c.CreateFlow(ctx, projectID, body)
}

func (s *FlowsService) Duplicate(ctx context.Context, projectID, id string, body DuplicateFlow) (*Flow, error) {
	return s.c.DuplicateFlow(ctx, projectID, id, body)
}

// Older servers ignore Prefer and return the original response shape.
func (ValidateFlow) responsePreference() string { return "include-flow-warnings" }
func (PublishFlow) responsePreference() string  { return "include-flow-warnings" }

func (s *FlowsService) Validate(ctx context.Context, projectID, id string, body ValidateFlow) (*FlowValidation, error) {
	return s.c.ValidateFlow(ctx, projectID, id, body)
}

func (s *FlowsService) Publish(ctx context.Context, projectID, id string, body PublishFlow) (*Flow, error) {
	return s.c.PublishFlow(ctx, projectID, id, body)
}

func (s *FlowsService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteFlow(ctx, projectID, id)
	return err
}

func (s *FlowsService) Unpublish(ctx context.Context, projectID, id string) (*Flow, error) {
	return s.c.UnpublishFlow(ctx, projectID, id)
}

func (s *FlowsService) AttachOffering(ctx context.Context, projectID, id string, body AttachFlowOfferingRequest) (*FlowOffering, error) {
	return s.c.AttachOfferingToFlow(ctx, projectID, id, body)
}

func (s *FlowsService) DetachOffering(ctx context.Context, projectID, id string, body DetachFlowOfferingRequest) (*FlowOffering, error) {
	return s.c.DetachOfferingFromFlow(ctx, projectID, id, body)
}

// DiscardDraft puts the draft's steps and screens back to the published ones.
func (s *FlowsService) DiscardDraft(ctx context.Context, projectID, id string, body DiscardFlowDraftRequest) (*Flow, error) {
	return s.c.DiscardFlowDraft(ctx, projectID, id, body)
}

// Versions lists saved versions, newest first.
func (s *FlowsService) Versions(ctx context.Context, projectID, id string, opts ListOptions) (*Page[SavedFlowVersion], error) {
	return listPages(ctx, opts, &ListFlowVersionsParams{}, func(ctx context.Context, p *ListFlowVersionsParams) (*Page[SavedFlowVersion], error) {
		return s.c.ListFlowVersions(ctx, projectID, id, p)
	})
}

func (s *FlowsService) SaveVersion(ctx context.Context, projectID, id string, body CreateFlowVersionRequest) (*SavedFlowVersion, error) {
	return s.c.CreateFlowVersion(ctx, projectID, id, body)
}

// RestoreVersion replaces the draft with a saved version. It never publishes.
func (s *FlowsService) RestoreVersion(ctx context.Context, projectID, id, versionID string, body RestoreFlowVersionRequest) (*Flow, error) {
	return s.c.RestoreFlowVersion(ctx, projectID, id, versionID, body)
}

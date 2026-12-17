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
	ID                    string                           `json:"id"`
	Object                string                           `json:"object,omitempty"`
	Name                  string                           `json:"name"`
	ProjectID             string                           `json:"project_id,omitempty"`
	Type                  string                           `json:"type"`
	CreatedAt             Millis                           `json:"created_at,omitempty"`
	PublishedAt           *Millis                          `json:"published_at"`
	HasUnpublishedChanges bool                             `json:"has_unpublished_changes"`
	Revision              int                              `json:"revision"`
	Steps                 map[string]json.RawMessage       `json:"steps,omitempty"`
	StepWarnings          map[string][]FlowValidationIssue `json:"step_warnings,omitempty"`
	Versions              *FlowVersionsEnvelope            `json:"versions,omitempty"`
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

// FlowVersionsEnvelope preserves the raw API JSON for each version so that
// export can round-trip fields the codegen'd FlowVersion struct does not model.
type FlowVersionsEnvelope struct {
	Published    *FlowVersion `json:"published"`
	Draft        *FlowVersion `json:"draft"`
	publishedRaw json.RawMessage
	draftRaw     json.RawMessage
}

func (e *FlowVersionsEnvelope) UnmarshalJSON(data []byte) error {
	var raw struct {
		Published json.RawMessage `json:"published"`
		Draft     json.RawMessage `json:"draft"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	e.publishedRaw = raw.Published
	e.draftRaw = raw.Draft
	if len(raw.Published) > 0 && string(raw.Published) != "null" {
		e.Published = new(FlowVersion)
		if err := json.Unmarshal(raw.Published, e.Published); err != nil {
			return err
		}
	}
	if len(raw.Draft) > 0 && string(raw.Draft) != "null" {
		e.Draft = new(FlowVersion)
		if err := json.Unmarshal(raw.Draft, e.Draft); err != nil {
			return err
		}
	}
	return nil
}

// PublishedUpdateFlow builds an UpdateFlow from the raw published JSON,
// preserving fields the typed FlowVersion struct does not model.
func (e *FlowVersionsEnvelope) PublishedUpdateFlow() (UpdateFlow, error) {
	return versionRawToUpdateFlow(e.publishedRaw)
}

// DraftUpdateFlow builds an UpdateFlow from the raw draft JSON.
func (e *FlowVersionsEnvelope) DraftUpdateFlow() (UpdateFlow, error) {
	return versionRawToUpdateFlow(e.draftRaw)
}

func versionRawToUpdateFlow(raw json.RawMessage) (UpdateFlow, error) {
	var v struct {
		Revision             json.RawMessage            `json:"revision"`
		InitialStepID        json.RawMessage            `json:"initial_step_id"`
		SingleStepFallbackID json.RawMessage            `json:"single_step_fallback_id"`
		AppID                json.RawMessage            `json:"app_id"`
		Metadata             json.RawMessage            `json:"metadata"`
		CustomParameters     json.RawMessage            `json:"custom_parameters"`
		ContentMaxWidth      json.RawMessage            `json:"content_max_width"`
		Steps                map[string]json.RawMessage `json:"steps"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return UpdateFlow{}, err
	}
	var revision int
	if v.Revision != nil {
		_ = json.Unmarshal(v.Revision, &revision)
	}
	return UpdateFlow{
		FlowSettings: FlowSettings{
			InitialStepID:        preserveRaw(v.InitialStepID),
			SingleStepFallbackID: preserveRaw(v.SingleStepFallbackID),
			AppID:                preserveRaw(v.AppID),
			Metadata:             preserveRaw(v.Metadata),
			CustomParameters:     preserveRaw(v.CustomParameters),
			ContentMaxWidth:      preserveRaw(v.ContentMaxWidth),
		},
		Revision:     revision,
		UpdatedSteps: v.Steps,
	}, nil
}

func preserveRaw(raw json.RawMessage) json.RawMessage {
	if raw == nil {
		return json.RawMessage("null")
	}
	return raw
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

// FlowExpandVersions adds published and draft content as an envelope.
const FlowExpandVersions = GetFlowParamsExpandVersions

func (s *FlowsService) Get(ctx context.Context, projectID, id string, expand ...FlowExpand) (*Flow, error) {
	var params *GetFlowParams
	if len(expand) > 0 {
		params = &GetFlowParams{Expand: &expand}
	}
	return s.c.GetFlow(ctx, projectID, id, params)
}

// GetWithVersions fetches a flow including its published and draft versions.
func (s *FlowsService) GetWithVersions(ctx context.Context, projectID, id string) (*Flow, error) {
	return s.Get(ctx, projectID, id, FlowExpandVersions)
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

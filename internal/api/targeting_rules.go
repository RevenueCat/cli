package api

import (
	"context"
	"encoding/json"
	"net/http"
)

type TargetingRulesService struct{ c *Client }

// TargetingRule stays hand-written: --json must pass frequency_cap through
// as sent, where null (uncapped) differs from omitted.
type TargetingRule struct {
	Object       string          `json:"object"`
	ID           string          `json:"id"`
	RuleType     string          `json:"rule_type"`
	State        string          `json:"state"`
	DisplayName  string          `json:"display_name"`
	OfferingID   string          `json:"offering_id,omitempty"`
	AudienceID   *string         `json:"audience_id,omitempty"`
	Conditions   []any           `json:"conditions,omitempty"`
	Schedule     any             `json:"schedule,omitempty"`
	Placements   any             `json:"placements,omitempty"`
	FlowID       string          `json:"flow_id,omitempty"`
	Checkpoints  []any           `json:"checkpoints,omitempty"`
	FrequencyCap json.RawMessage `json:"frequency_cap,omitempty"`
}

type ListTargetingRulesOptions struct {
	ListOptions
	State string
}

func (s *TargetingRulesService) List(ctx context.Context, projectID string, opts ListTargetingRulesOptions) (*Page[TargetingRule], error) {
	limit, after := opts.cursor()
	return s.c.ListTargetingRules(ctx, projectID, &ListTargetingRulesParams{
		Limit:         limit,
		StartingAfter: after,
		State:         optional(ListTargetingRulesParamsState(opts.State)),
	})
}

// ListAll follows next_page until every targeting rule is loaded, for pickers.
func (s *TargetingRulesService) ListAll(ctx context.Context, projectID string) (*Page[TargetingRule], error) {
	return drain(ctx, func(ctx context.Context, startingAfter *string) (*Page[TargetingRule], error) {
		return s.c.ListTargetingRules(ctx, projectID, &ListTargetingRulesParams{Limit: new(maxPageSize), StartingAfter: startingAfter})
	})
}

func (s *TargetingRulesService) Get(ctx context.Context, projectID, id string) (*TargetingRule, error) {
	return s.c.GetTargetingRule(ctx, projectID, id)
}

// TargetingRuleCreate and TargetingRuleUpdate pass rule bodies through as raw
// JSON, so they post via c.do rather than the generated request types.
type TargetingRuleCreate struct {
	RuleType     string          `json:"rule_type,omitempty"`
	Position     *int            `json:"position,omitempty"`
	ID           string          `json:"id,omitempty"`
	State        string          `json:"state,omitempty"`
	DisplayName  string          `json:"display_name"`
	OfferingID   string          `json:"offering_id,omitempty"`
	AudienceID   string          `json:"audience_id,omitempty"`
	Conditions   json.RawMessage `json:"conditions,omitempty"`
	Schedule     json.RawMessage `json:"schedule,omitempty"`
	Placements   json.RawMessage `json:"placements,omitempty"`
	FlowID       string          `json:"flow_id,omitempty"`
	Checkpoints  json.RawMessage `json:"checkpoints,omitempty"`
	FrequencyCap json.RawMessage `json:"frequency_cap,omitempty"`
}

type TargetingRuleUpdate map[string]json.RawMessage

func (s *TargetingRulesService) Create(ctx context.Context, projectID string, body TargetingRuleCreate) (*TargetingRule, error) {
	path, err := createTargetingRulePath(projectID)
	if err != nil {
		return nil, err
	}
	var out TargetingRule
	if err := s.c.do(ctx, http.MethodPost, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *TargetingRulesService) Update(ctx context.Context, projectID, id string, body TargetingRuleUpdate) (*TargetingRule, error) {
	path, err := updateTargetingRulePath(projectID, id)
	if err != nil {
		return nil, err
	}
	var out TargetingRule
	if err := s.c.do(ctx, http.MethodPost, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *TargetingRulesService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteTargetingRule(ctx, projectID, id)
	return err
}

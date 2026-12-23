package api

import (
	"context"
	"encoding/json"
	"net/http"
)

type TargetingRulesService struct{ c *Client }

// TargetingRule stays hand-written: --json must pass frequency_cap and
// audience_rules through as sent. A null cap (uncapped) differs from an omitted
// one. Rules with audience_rules also have the audience_id of a hidden audience.
type TargetingRule struct {
	Object        string          `json:"object"`
	ID            string          `json:"id"`
	RuleType      string          `json:"rule_type"`
	State         string          `json:"state"`
	DisplayName   string          `json:"display_name"`
	OfferingID    string          `json:"offering_id,omitempty"`
	AudienceID    *string         `json:"audience_id,omitempty"`
	AudienceRules json.RawMessage `json:"audience_rules,omitempty"`
	Conditions    []any           `json:"conditions,omitempty"`
	Schedule      any             `json:"schedule,omitempty"`
	Placements    any             `json:"placements,omitempty"`
	FlowID        string          `json:"flow_id,omitempty"`
	Checkpoints   []any           `json:"checkpoints,omitempty"`
	FrequencyCap  json.RawMessage `json:"frequency_cap,omitempty"`
}

type ListTargetingRulesOptions struct {
	ListOptions
	State        string
	CheckpointID string
	// Expand accepts items.checkpoint.
	Expand []string
}

func (s *TargetingRulesService) List(ctx context.Context, projectID string, opts ListTargetingRulesOptions) (*Page[TargetingRule], error) {
	params := &ListTargetingRulesParams{
		State:        optional(ListTargetingRulesParamsState(opts.State)),
		CheckpointID: optional(opts.CheckpointID),
		Expand:       enumSlice[ListTargetingRulesParamsExpand](opts.Expand),
	}
	return listPages(ctx, opts.ListOptions, params, func(ctx context.Context, p *ListTargetingRulesParams) (*Page[TargetingRule], error) {
		return s.c.ListTargetingRules(ctx, projectID, p)
	})
}

func (s *TargetingRulesService) Get(ctx context.Context, projectID, id string) (*TargetingRule, error) {
	return s.c.GetTargetingRule(ctx, projectID, id)
}

// TargetingRuleCreate and TargetingRuleUpdate pass rule bodies through as raw
// JSON, so they post via c.do rather than the generated request types.
type TargetingRuleCreate struct {
	RuleType      string          `json:"rule_type,omitempty"`
	Position      *int            `json:"position,omitempty"`
	ID            string          `json:"id,omitempty"`
	State         string          `json:"state,omitempty"`
	DisplayName   string          `json:"display_name"`
	OfferingID    string          `json:"offering_id,omitempty"`
	AudienceID    string          `json:"audience_id,omitempty"`
	AudienceRules json.RawMessage `json:"audience_rules,omitempty"`
	Conditions    json.RawMessage `json:"conditions,omitempty"`
	Schedule      json.RawMessage `json:"schedule,omitempty"`
	Placements    json.RawMessage `json:"placements,omitempty"`
	FlowID        string          `json:"flow_id,omitempty"`
	Checkpoints   json.RawMessage `json:"checkpoints,omitempty"`
	FrequencyCap  json.RawMessage `json:"frequency_cap,omitempty"`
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

func (s *TargetingRulesService) Duplicate(ctx context.Context, projectID, id string, body DuplicateTargetingRuleRequest) (*TargetingRule, error) {
	return s.c.DuplicateTargetingRule(ctx, projectID, id, body)
}

func (s *TargetingRulesService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteTargetingRule(ctx, projectID, id)
	return err
}

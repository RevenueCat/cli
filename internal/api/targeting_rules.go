package api

import (
	"context"
	"encoding/json"
	"net/http"
)

type TargetingRulesService struct{ c *Client }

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

// TargetingRuleUpdate retains explicit nulls in partial updates.
type TargetingRuleUpdate map[string]json.RawMessage

func (s *TargetingRulesService) Create(ctx context.Context, projectID string, body CreateTargetingRule) (*TargetingRule, error) {
	return s.c.CreateTargetingRule(ctx, projectID, body)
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

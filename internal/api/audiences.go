package api

import (
	"context"
)

// AudiencesService wraps /audiences. The list endpoint is not paginated: it
// returns every audience in one page.
type AudiencesService struct{ c *Client }

// AudienceRuleGroup is one OR'd group of AND'd conditions.
type AudienceRuleGroup = AudienceRulesGroupsItem

// AudienceExpand names the optional sections get-audience can embed.
type AudienceExpand = GetAudienceParamsExpand

const (
	AudienceExpandStats          = GetAudienceParamsExpandStats
	AudienceExpandCustomerSample = GetAudienceParamsExpandCustomerSample
	AudienceExpandUsedBy         = GetAudienceParamsExpandUsedBy
)

func (s *AudiencesService) GetAll(ctx context.Context, projectID string) (*Page[Audience], error) {
	return s.c.ListAudiences(ctx, projectID)
}

func (s *AudiencesService) Get(ctx context.Context, projectID, id string, expand ...AudienceExpand) (*Audience, error) {
	var params *GetAudienceParams
	if len(expand) > 0 {
		params = &GetAudienceParams{Expand: &expand}
	}
	return s.c.GetAudience(ctx, projectID, id, params)
}

func (s *AudiencesService) FilterOptions(ctx context.Context, projectID string, fields []string) (*ListAudienceFilterOptions, error) {
	return s.c.GetAudienceFilterOptions(ctx, projectID, &GetAudienceFilterOptionsParams{Fields: fields})
}

func (s *AudiencesService) Preview(ctx context.Context, projectID string, rules AudienceRules, params *PreviewAudienceParams) (*AudiencePreview, error) {
	var body PreviewAudienceRequest
	if err := body.FromAudiencePreviewByRules(AudiencePreviewByRules{Rules: rules}); err != nil {
		return nil, err
	}
	return s.c.PreviewAudience(ctx, projectID, params, body)
}

func (s *AudiencesService) Create(ctx context.Context, projectID string, body CreateAudienceRequest) (*Audience, error) {
	return s.c.CreateAudience(ctx, projectID, body)
}

func (s *AudiencesService) Update(ctx context.Context, projectID, id string, body UpdateAudienceRequest) (*Audience, error) {
	return s.c.UpdateAudience(ctx, projectID, id, body)
}

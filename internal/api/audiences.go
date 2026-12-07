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

func (s *AudiencesService) List(ctx context.Context, projectID string) (*Page[Audience], error) {
	return s.c.ListAudiences(ctx, projectID)
}

func (s *AudiencesService) Get(ctx context.Context, projectID, id string, expand ...AudienceExpand) (*Audience, error) {
	var params *GetAudienceParams
	if len(expand) > 0 {
		params = &GetAudienceParams{Expand: &expand}
	}
	return s.c.GetAudience(ctx, projectID, id, params)
}

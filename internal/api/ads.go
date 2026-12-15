package api

import "context"

// AdsService wraps /ads: ad setup per app, the AdMob connection, integration
// warnings, sandbox events and ad units.
type AdsService struct{ c *Client }

type AdUnitListOptions struct {
	ListOptions
	Name     string
	Format   []string
	Mediator []string
}

func (s *AdsService) Units(ctx context.Context, projectID string, opts AdUnitListOptions) (*Page[AdUnit], error) {
	params := &ListAdUnitsParams{
		DisplayName: optional(opts.Name),
		AdFormat:    enumSlice[ListAdUnitsParamsAdFormat](opts.Format),
		Mediator:    enumSlice[ListAdUnitsParamsMediator](opts.Mediator),
	}
	return listPages(ctx, opts.ListOptions, params, func(ctx context.Context, p *ListAdUnitsParams) (*Page[AdUnit], error) {
		return s.c.ListAdUnits(ctx, projectID, p)
	})
}

// RefreshUnits syncs ad units from the mediation platform.
func (s *AdsService) RefreshUnits(ctx context.Context, projectID string) error {
	_, err := s.c.RefreshAdUnits(ctx, projectID)
	return err
}

func (s *AdsService) Onboarding(ctx context.Context, projectID string) (*Page[AdsOnboardingApp], error) {
	return s.c.ListAdsOnboarding(ctx, projectID)
}

func (s *AdsService) AdMobConnection(ctx context.Context, projectID string) (*AdMobConnection, error) {
	return s.c.GetAdmobConnection(ctx, projectID)
}

func (s *AdsService) IntegrationWarnings(ctx context.Context, projectID string) (*Page[AdIntegrationWarning], error) {
	return s.c.ListAdIntegrationWarnings(ctx, projectID)
}

func (s *AdsService) SandboxEvents(ctx context.Context, projectID string, limit int) (*Page[AdSandboxEvent], error) {
	return s.c.ListAdSandboxEvents(ctx, projectID, &ListAdSandboxEventsParams{Limit: &limit})
}

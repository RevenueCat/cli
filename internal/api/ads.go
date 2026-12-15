package api

import "context"

// AdsService wraps /ads: ad setup per app, the AdMob connection, integration
// warnings, sandbox events, ad units and ad rewards.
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

func (s *AdsService) EntitlementRewards(ctx context.Context, projectID string, opts ListOptions) (*Page[EntitlementAdReward], error) {
	return listPages(ctx, opts, &ListEntitlementAdRewardsParams{}, func(ctx context.Context, p *ListEntitlementAdRewardsParams) (*Page[EntitlementAdReward], error) {
		return s.c.ListEntitlementAdRewards(ctx, projectID, p)
	})
}

func (s *AdsService) CurrencyRewards(ctx context.Context, projectID string, opts ListOptions) (*Page[VirtualCurrencyAdReward], error) {
	return listPages(ctx, opts, &ListVirtualCurrencyAdRewardsParams{}, func(ctx context.Context, p *ListVirtualCurrencyAdRewardsParams) (*Page[VirtualCurrencyAdReward], error) {
		return s.c.ListVirtualCurrencyAdRewards(ctx, projectID, p)
	})
}

func (s *AdsService) EntitlementReward(ctx context.Context, projectID, id string) (*EntitlementAdReward, error) {
	return s.c.GetEntitlementAdReward(ctx, projectID, id)
}

func (s *AdsService) CurrencyReward(ctx context.Context, projectID, id string) (*VirtualCurrencyAdReward, error) {
	return s.c.GetVirtualCurrencyAdReward(ctx, projectID, id)
}

func (s *AdsService) CreateEntitlementReward(ctx context.Context, projectID string, body CreateEntitlementAdRewardRequest) (*EntitlementAdReward, error) {
	return s.c.CreateEntitlementAdReward(ctx, projectID, body)
}

func (s *AdsService) CreateCurrencyReward(ctx context.Context, projectID string, body CreateVirtualCurrencyAdRewardRequest) (*VirtualCurrencyAdReward, error) {
	return s.c.CreateVirtualCurrencyAdReward(ctx, projectID, body)
}

func (s *AdsService) UpdateEntitlementReward(ctx context.Context, projectID, id string, body UpdateEntitlementAdRewardRequest) (*EntitlementAdReward, error) {
	return s.c.UpdateEntitlementAdReward(ctx, projectID, id, body)
}

func (s *AdsService) UpdateCurrencyReward(ctx context.Context, projectID, id string, body UpdateVirtualCurrencyAdRewardRequest) (*VirtualCurrencyAdReward, error) {
	return s.c.UpdateVirtualCurrencyAdReward(ctx, projectID, id, body)
}

func (s *AdsService) DeleteEntitlementReward(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteEntitlementAdReward(ctx, projectID, id)
	return err
}

func (s *AdsService) DeleteCurrencyReward(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteVirtualCurrencyAdReward(ctx, projectID, id)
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

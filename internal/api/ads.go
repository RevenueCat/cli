package api

import "context"

// AdsService wraps /ads: ad setup per app, the AdMob connection, integration
// warnings and sandbox events.
type AdsService struct{ c *Client }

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

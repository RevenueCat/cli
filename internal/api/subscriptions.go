package api

import (
	"context"
)

type SubscriptionsService struct{ c *Client }

func (s *SubscriptionsService) Get(ctx context.Context, projectID, id string) (*Subscription, error) {
	return s.c.GetSubscription(ctx, projectID, id, nil)
}

func (s *SubscriptionsService) Transactions(ctx context.Context, projectID, id string, opts ListOptions) (*Page[SubscriptionTransaction], error) {
	return listPages(ctx, opts, &GetPlayStoreOrAppStoreSubscriptionTransactionsParams{}, func(ctx context.Context, p *GetPlayStoreOrAppStoreSubscriptionTransactionsParams) (*Page[SubscriptionTransaction], error) {
		return s.c.GetPlayStoreOrAppStoreSubscriptionTransactions(ctx, projectID, id, p)
	})
}

func (s *SubscriptionsService) Entitlements(ctx context.Context, projectID, id string, opts ListOptions) (*Page[Entitlement], error) {
	return listPages(ctx, opts, &ListSubscriptionEntitlementsParams{}, func(ctx context.Context, p *ListSubscriptionEntitlementsParams) (*Page[Entitlement], error) {
		return s.c.ListSubscriptionEntitlements(ctx, projectID, id, p)
	})
}

func (s *SubscriptionsService) ManagementURL(ctx context.Context, projectID, id string) (*AuthenticatedManagementURL, error) {
	return s.c.GetAuthorizedSubscriptionManagementURL(ctx, projectID, id)
}

// Cancel is Web Billing only.
func (s *SubscriptionsService) Cancel(ctx context.Context, projectID, id string) (*Subscription, error) {
	return s.c.CancelSubscription(ctx, projectID, id)
}

func (s *SubscriptionsService) Extend(ctx context.Context, projectID, id string, days int) (*Subscription, error) {
	var body ExtendSubscriptionRequest
	if err := body.FromExtendSubscriptionByDuration(ExtendSubscriptionByDuration{ExtendByDays: days}); err != nil {
		return nil, err
	}
	return s.c.ExtendSubscription(ctx, projectID, id, body)
}

// Refund is Web Billing only.
func (s *SubscriptionsService) Refund(ctx context.Context, projectID, id string) error {
	_, err := s.c.RefundSubscription(ctx, projectID, id)
	return err
}

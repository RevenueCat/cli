package api

import (
	"context"
)

type PurchasesService struct{ c *Client }

func (s *PurchasesService) Get(ctx context.Context, projectID, id string) (*Purchase, error) {
	return s.c.GetPurchase(ctx, projectID, id, nil)
}

func (s *PurchasesService) Entitlements(ctx context.Context, projectID, id string, opts ListOptions) (*Page[Entitlement], error) {
	return listPages(ctx, opts, &ListPurchaseEntitlementsParams{}, func(ctx context.Context, p *ListPurchaseEntitlementsParams) (*Page[Entitlement], error) {
		return s.c.ListPurchaseEntitlements(ctx, projectID, id, p)
	})
}

// Refund is Web Billing only.
func (s *PurchasesService) Refund(ctx context.Context, projectID, id string) error {
	_, err := s.c.RefundPurchase(ctx, projectID, id)
	return err
}

package api

import (
	"context"
)

type PurchasesService struct{ c *Client }

func (s *PurchasesService) Get(ctx context.Context, projectID, id string) (*Purchase, error) {
	return s.c.GetPurchase(ctx, projectID, id, nil)
}

func (s *PurchasesService) Entitlements(ctx context.Context, projectID, id string, opts ListOptions) (*Page[Entitlement], error) {
	return ListPurchaseEntitlementsOperation.Fetch(ctx, s.c, projectID, id, opts, ListPurchaseEntitlementsParams{})
}

// Refund is Web Billing only.
func (s *PurchasesService) Refund(ctx context.Context, projectID, id string) error {
	_, err := s.c.RefundPurchase(ctx, projectID, id)
	return err
}

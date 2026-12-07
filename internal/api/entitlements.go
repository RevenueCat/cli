package api

import (
	"context"
)

type EntitlementsService struct{ c *Client }

func (s *EntitlementsService) List(ctx context.Context, projectID string) (*Page[Entitlement], error) {
	return s.c.ListEntitlements(ctx, projectID, nil)
}

// ListAll follows next_page until every Entitlement is loaded, for pickers.
func (s *EntitlementsService) ListAll(ctx context.Context, projectID string) (*Page[Entitlement], error) {
	return drain(ctx, func(ctx context.Context, startingAfter *string) (*Page[Entitlement], error) {
		return s.c.ListEntitlements(ctx, projectID, &ListEntitlementsParams{Limit: new(maxPageSize), StartingAfter: startingAfter})
	})
}

func (s *EntitlementsService) Get(ctx context.Context, projectID, id string) (*Entitlement, error) {
	return s.c.GetEntitlement(ctx, projectID, id, nil)
}

func (s *EntitlementsService) Create(ctx context.Context, projectID string, body CreateEntitlementRequest) (*Entitlement, error) {
	return s.c.CreateEntitlement(ctx, projectID, body)
}

func (s *EntitlementsService) Update(ctx context.Context, projectID, id string, body UpdateEntitlementRequest) (*Entitlement, error) {
	return s.c.UpdateEntitlement(ctx, projectID, id, body)
}

func (s *EntitlementsService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteEntitlement(ctx, projectID, id)
	return err
}

func (s *EntitlementsService) Archive(ctx context.Context, projectID, id string) (*Entitlement, error) {
	return s.c.ArchiveEntitlement(ctx, projectID, id)
}

func (s *EntitlementsService) Restore(ctx context.Context, projectID, id string) (*Entitlement, error) {
	return s.c.UnarchiveEntitlement(ctx, projectID, id)
}

func (s *EntitlementsService) ListProducts(ctx context.Context, projectID, id string) (*Page[Product], error) {
	return s.c.GetProductsFromEntitlement(ctx, projectID, id, nil)
}

func (s *EntitlementsService) AttachProducts(ctx context.Context, projectID, id string, productIDs []string) error {
	_, err := s.c.AttachProductsToEntitlement(ctx, projectID, id, AttachProductsToEntitlementRequest{ProductIds: productIDs})
	return err
}

func (s *EntitlementsService) DetachProducts(ctx context.Context, projectID, id string, productIDs []string) error {
	_, err := s.c.DetachProductsFromEntitlement(ctx, projectID, id, DetachProductsFromEntitlementRequest{ProductIds: productIDs})
	return err
}

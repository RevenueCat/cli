package api

import (
	"context"
)

type EntitlementsService struct{ c *Client }

func (s *EntitlementsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[Entitlement], error) {
	return listPages(ctx, opts, &ListEntitlementsParams{}, func(ctx context.Context, p *ListEntitlementsParams) (*Page[Entitlement], error) {
		return s.c.ListEntitlements(ctx, projectID, p)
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

func (s *EntitlementsService) ListProducts(ctx context.Context, projectID, id string, opts ListOptions) (*Page[Product], error) {
	return listPages(ctx, opts, &GetProductsFromEntitlementParams{}, func(ctx context.Context, p *GetProductsFromEntitlementParams) (*Page[Product], error) {
		return s.c.GetProductsFromEntitlement(ctx, projectID, id, p)
	})
}

func (s *EntitlementsService) AttachProducts(ctx context.Context, projectID, id string, productIDs []string) error {
	_, err := s.c.AttachProductsToEntitlement(ctx, projectID, id, AttachProductsToEntitlementRequest{ProductIds: productIDs})
	return err
}

func (s *EntitlementsService) DetachProducts(ctx context.Context, projectID, id string, productIDs []string) error {
	_, err := s.c.DetachProductsFromEntitlement(ctx, projectID, id, DetachProductsFromEntitlementRequest{ProductIds: productIDs})
	return err
}

// ListWithProducts is List with each entitlement's products embedded, so
// reading them costs one request per page of entitlements.
func (s *EntitlementsService) ListWithProducts(ctx context.Context, projectID string, opts ListOptions) (*Page[Entitlement], error) {
	params := &ListEntitlementsParams{Expand: &[]ListEntitlementsParamsExpand{ListEntitlementsParamsExpandItemsProduct}}
	page, err := listPages(ctx, opts, params, func(ctx context.Context, p *ListEntitlementsParams) (*Page[Entitlement], error) {
		return s.c.ListEntitlements(ctx, projectID, p)
	})
	if err != nil {
		return nil, err
	}
	for i := range page.Items {
		e := &page.Items[i]
		e.Products, err = completeNested(ctx, e.Products, func(ctx context.Context, after string) (*EntitlementProducts, error) {
			return s.ListProducts(ctx, projectID, e.ID, ListOptions{All: true, StartingAfter: after})
		})
		if err != nil {
			return nil, err
		}
	}
	return page, nil
}

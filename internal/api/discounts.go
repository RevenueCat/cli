package api

import "context"

type DiscountsService struct{ c *Client }

func (s *DiscountsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[Discount], error) {
	return listPages(ctx, opts, &ListDiscountsParams{}, func(ctx context.Context, p *ListDiscountsParams) (*Page[Discount], error) {
		return s.c.ListDiscounts(ctx, projectID, p)
	})
}

func (s *DiscountsService) Get(ctx context.Context, projectID, id string) (*Discount, error) {
	return s.c.GetDiscount(ctx, projectID, id)
}

func (s *DiscountsService) ListCodes(ctx context.Context, projectID, id string, opts ListOptions) (*Page[DiscountCode], error) {
	return listPages(ctx, opts, &ListDiscountCodesParams{}, func(ctx context.Context, p *ListDiscountCodesParams) (*Page[DiscountCode], error) {
		return s.c.ListDiscountCodes(ctx, projectID, id, p)
	})
}

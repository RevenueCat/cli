package api

import "context"

type DiscountsService struct{ c *Client }

func (s *DiscountsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[Discount], error) {
	return ListDiscountsOperation.Fetch(ctx, s.c, projectID, "", opts, ListDiscountsParams{})
}

func (s *DiscountsService) Get(ctx context.Context, projectID, id string) (*Discount, error) {
	return s.c.GetDiscount(ctx, projectID, id)
}

func (s *DiscountsService) ListCodes(ctx context.Context, projectID, id string, opts ListOptions) (*Page[DiscountCode], error) {
	return ListDiscountCodesOperation.Fetch(ctx, s.c, projectID, id, opts, ListDiscountCodesParams{})
}

func (s *DiscountsService) Create(ctx context.Context, projectID string, body CreateDiscountRequest) (*Discount, error) {
	return s.c.CreateDiscount(ctx, projectID, body)
}

func (s *DiscountsService) Update(ctx context.Context, projectID, id string, body UpdateDiscountOfferRequest) (*Discount, error) {
	return s.c.UpdateDiscountOffer(ctx, projectID, id, body)
}

func (s *DiscountsService) Enable(ctx context.Context, projectID, id string) (*Discount, error) {
	return s.c.EnableDiscount(ctx, projectID, id)
}

func (s *DiscountsService) Disable(ctx context.Context, projectID, id string) (*Discount, error) {
	return s.c.DisableDiscount(ctx, projectID, id)
}

func (s *DiscountsService) CreateCodes(ctx context.Context, projectID, id string, body CreateDiscountCodesRequest) (*DiscountCodes, error) {
	return s.c.CreateDiscountCodes(ctx, projectID, id, body)
}

func (s *DiscountsService) DeleteCode(ctx context.Context, projectID, id, code string) (*DeletedObject, error) {
	return s.c.DeleteDiscountCode(ctx, projectID, id, code)
}

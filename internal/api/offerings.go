package api

import (
	"context"
)

type OfferingsService struct{ c *Client }

func (s *OfferingsService) List(ctx context.Context, projectID string) (*Page[Offering], error) {
	return s.c.ListOfferings(ctx, projectID, nil)
}

// ListAll follows next_page until every Offering is loaded, for pickers.
func (s *OfferingsService) ListAll(ctx context.Context, projectID string) (*Page[Offering], error) {
	return drain(ctx, func(ctx context.Context, startingAfter *string) (*Page[Offering], error) {
		return s.c.ListOfferings(ctx, projectID, &ListOfferingsParams{Limit: new(maxPageSize), StartingAfter: startingAfter})
	})
}

func (s *OfferingsService) Get(ctx context.Context, projectID, id string) (*Offering, error) {
	return s.c.GetOffering(ctx, projectID, id, nil)
}

func (s *OfferingsService) Create(ctx context.Context, projectID string, body CreateOfferingRequest) (*Offering, error) {
	return s.c.CreateOffering(ctx, projectID, body)
}

func (s *OfferingsService) Update(ctx context.Context, projectID, id string, body UpdateOfferingRequest) (*Offering, error) {
	return s.c.UpdateOffering(ctx, projectID, id, body)
}

func (s *OfferingsService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteOffering(ctx, projectID, id)
	return err
}

func (s *OfferingsService) Duplicate(ctx context.Context, projectID, id string, body DuplicateOfferingRequest) (*Offering, error) {
	return s.c.DuplicateOffering(ctx, projectID, id, body)
}

func (s *OfferingsService) Archive(ctx context.Context, projectID, id string) (*Offering, error) {
	return s.c.ArchiveOffering(ctx, projectID, id)
}

func (s *OfferingsService) Restore(ctx context.Context, projectID, id string) (*Offering, error) {
	return s.c.UnarchiveOffering(ctx, projectID, id, UnarchiveOfferingRequest{})
}

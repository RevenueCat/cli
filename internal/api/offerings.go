package api

import (
	"bytes"
	"context"
	"encoding/json"
)

// Keep large integers exact in arbitrary metadata, including nested values.
func (m *OfferingMetadata) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode((*map[string]any)(m))
}

type OfferingsService struct{ c *Client }

func (s *OfferingsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[Offering], error) {
	return listPages(ctx, opts, &ListOfferingsParams{}, func(ctx context.Context, p *ListOfferingsParams) (*Page[Offering], error) {
		return s.c.ListOfferings(ctx, projectID, p)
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

// ListWithPackages is List with each offering's packages embedded, so reading
// the packages of every offering costs one request per page of offerings.
func (s *OfferingsService) ListWithPackages(ctx context.Context, projectID string, opts ListOptions) (*Page[Offering], error) {
	params := &ListOfferingsParams{Expand: &[]ListOfferingsParamsExpand{ListOfferingsParamsExpandItemsPackage}}
	page, err := listPages(ctx, opts, params, func(ctx context.Context, p *ListOfferingsParams) (*Page[Offering], error) {
		return s.c.ListOfferings(ctx, projectID, p)
	})
	if err != nil {
		return nil, err
	}
	for i := range page.Items {
		o := &page.Items[i]
		o.Packages, err = completeNested(ctx, o.Packages, func(ctx context.Context, after string) (*Page[Package], error) {
			return s.c.Packages.List(ctx, projectID, o.ID, ListOptions{All: true, StartingAfter: after})
		})
		if err != nil {
			return nil, err
		}
	}
	return page, nil
}

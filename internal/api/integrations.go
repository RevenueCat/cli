package api

import "context"

type IntegrationsService struct{ c *Client }

func (s *IntegrationsService) List(ctx context.Context, projectID, vendor string, opts ListOptions) (*Page[Integration], error) {
	params := &ListIntegrationsParams{Vendor: optional(IntegrationVendorName(vendor))}
	return listPages(ctx, opts, params, func(ctx context.Context, p *ListIntegrationsParams) (*Page[Integration], error) {
		return s.c.ListIntegrations(ctx, projectID, p)
	})
}

func (s *IntegrationsService) Get(ctx context.Context, projectID, id string) (*Integration, error) {
	return s.c.GetIntegration(ctx, projectID, id)
}

func (s *IntegrationsService) ListVendors(ctx context.Context, projectID string, opts ListOptions) (*Page[IntegrationVendor], error) {
	return listPages(ctx, opts, &ListIntegrationVendorsParams{}, func(ctx context.Context, p *ListIntegrationVendorsParams) (*Page[IntegrationVendor], error) {
		return s.c.ListIntegrationVendors(ctx, projectID, p)
	})
}

func (s *IntegrationsService) Vendor(ctx context.Context, projectID, vendor string) (*IntegrationVendor, error) {
	return s.c.GetIntegrationVendor(ctx, projectID, IntegrationVendorName(vendor))
}

func (s *IntegrationsService) Create(ctx context.Context, projectID string, body CreateIntegrationRequest) (*Integration, error) {
	return s.c.CreateIntegration(ctx, projectID, body)
}

func (s *IntegrationsService) Update(ctx context.Context, projectID, id string, body UpdateIntegrationRequest) (*Integration, error) {
	return s.c.UpdateIntegration(ctx, projectID, id, body)
}

func (s *IntegrationsService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteIntegration(ctx, projectID, id)
	return err
}

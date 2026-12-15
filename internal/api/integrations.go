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

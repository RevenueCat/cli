package api

import (
	"context"
	"net/http"
)

type InvoicesService struct{ c *Client }

// Get calls GET /projects/{project_id}/invoices/{id}, which is not in the spec.
func (s *InvoicesService) Get(ctx context.Context, projectID, id string) (*Invoice, error) {
	var out Invoice
	err := s.c.do(ctx, http.MethodGet, encodePath("projects", projectID, "invoices", id), nil, &out)
	return &out, err
}

// ListForCustomer lives here rather than on CustomersService because the
// invoice is the noun being listed; the customer is just the filter.
func (s *InvoicesService) ListForCustomer(ctx context.Context, projectID, customerID string, opts ListOptions) (*Page[Invoice], error) {
	return listPages(ctx, opts, &ListCustomerInvoicesParams{}, func(ctx context.Context, p *ListCustomerInvoicesParams) (*Page[Invoice], error) {
		return s.c.ListCustomerInvoices(ctx, projectID, customerID, p)
	})
}

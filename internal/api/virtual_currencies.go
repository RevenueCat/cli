package api

import "context"

// VirtualCurrenciesService wraps the project's in-app currencies (virtual currencies).
type VirtualCurrenciesService struct{ c *Client }

func (s *VirtualCurrenciesService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[VirtualCurrency], error) {
	return listPages(ctx, opts, &ListVirtualCurrenciesParams{}, func(ctx context.Context, p *ListVirtualCurrenciesParams) (*Page[VirtualCurrency], error) {
		return s.c.ListVirtualCurrencies(ctx, projectID, p)
	})
}

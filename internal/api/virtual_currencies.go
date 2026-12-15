package api

import "context"

type CurrenciesService struct{ c *Client }

func (s *CurrenciesService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[VirtualCurrency], error) {
	return listPages(ctx, opts, &ListVirtualCurrenciesParams{}, func(ctx context.Context, p *ListVirtualCurrenciesParams) (*Page[VirtualCurrency], error) {
		return s.c.ListVirtualCurrencies(ctx, projectID, p)
	})
}

func (s *CurrenciesService) Get(ctx context.Context, projectID, code string) (*VirtualCurrency, error) {
	return s.c.GetVirtualCurrency(ctx, projectID, code)
}

func (s *CurrenciesService) Create(ctx context.Context, projectID string, body CreateVirtualCurrencyRequest) (*VirtualCurrency, error) {
	return s.c.CreateVirtualCurrency(ctx, projectID, body)
}

func (s *CurrenciesService) Update(ctx context.Context, projectID, code string, body UpdateVirtualCurrencyRequest) (*VirtualCurrency, error) {
	return s.c.UpdateVirtualCurrency(ctx, projectID, code, body)
}

func (s *CurrenciesService) Archive(ctx context.Context, projectID, code string) (*VirtualCurrency, error) {
	return s.c.ArchiveVirtualCurrency(ctx, projectID, code)
}

func (s *CurrenciesService) Restore(ctx context.Context, projectID, code string) (*VirtualCurrency, error) {
	return s.c.UnarchiveVirtualCurrency(ctx, projectID, code)
}

func (s *CurrenciesService) Delete(ctx context.Context, projectID, code string) (*DeletedObject, error) {
	return s.c.DeleteVirtualCurrency(ctx, projectID, code)
}

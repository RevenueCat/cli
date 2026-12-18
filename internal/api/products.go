package api

import (
	"context"
)

type ProductsService struct{ c *Client }

type ProductListOptions struct {
	ListOptions
	AppID string
}

// ProductPriceInput is the required-field view of CreateProductPricesRequestPricesItem,
// whose fields the spec leaves optional.
type ProductPriceInput struct {
	Currency     string `json:"currency"`
	AmountMicros int64  `json:"amount_micros"`
}

type ProductPricesCreate struct {
	Prices []ProductPriceInput `json:"prices"`
}

func (s *ProductsService) List(ctx context.Context, projectID string, opts ProductListOptions) (*Page[Product], error) {
	return listPages(ctx, opts.ListOptions, &ListProductsParams{AppID: optional(opts.AppID)}, func(ctx context.Context, p *ListProductsParams) (*Page[Product], error) {
		return s.c.ListProducts(ctx, projectID, p)
	})
}

// FindByStoreIdentifier returns the app's product with this store identifier,
// or nil if there is none. It stops at the first match and returns
// ErrTooManyItems if the app has more than 10,000 products before one matches.
func (s *ProductsService) FindByStoreIdentifier(ctx context.Context, projectID, appID, storeIdentifier string) (*Product, error) {
	var found *Product
	_, err := scanPages(ctx, ListOptions{All: true}, &ListProductsParams{AppID: optional(appID)}, func(ctx context.Context, p *ListProductsParams) (*Page[Product], error) {
		return s.c.ListProducts(ctx, projectID, p)
	}, func(items []Product) bool {
		for i := range items {
			if items[i].StoreIdentifier == storeIdentifier {
				found = &items[i]
				return true
			}
		}
		return false
	})
	return found, err
}

func (s *ProductsService) Create(ctx context.Context, projectID string, body CreateProductRequest) (*Product, error) {
	return s.c.CreateProduct(ctx, projectID, body)
}

func (s *ProductsService) Get(ctx context.Context, projectID, id string) (*Product, error) {
	return s.c.GetProduct(ctx, projectID, id, nil)
}

func (s *ProductsService) Update(ctx context.Context, projectID, id string, body UpdateProductRequest) (*Product, error) {
	return s.c.UpdateProduct(ctx, projectID, id, nil, body)
}

// ListPrices returns the complete price array. This endpoint has no cursor.
func (s *ProductsService) ListPrices(ctx context.Context, projectID, productID string) (*Prices, error) {
	return s.c.ListPrices(ctx, projectID, productID)
}

func (s *ProductsService) CreateTestStorePrices(ctx context.Context, projectID, productID string, body ProductPricesCreate) ([]TestStorePrice, error) {
	items := make([]CreateProductPricesRequestPricesItem, len(body.Prices))
	for i, p := range body.Prices {
		items[i] = CreateProductPricesRequestPricesItem{
			Currency:     new(Currency(p.Currency)),
			AmountMicros: new(AmountMicros(p.AmountMicros)),
		}
	}
	out, err := s.c.CreateProductPrices(ctx, projectID, productID, CreateProductPricesRequest{Prices: &items})
	if err != nil {
		return nil, err
	}
	return *out, nil
}

func (s *ProductsService) UpdatePrice(ctx context.Context, projectID, productID, currency string, amountMicros int64) (*Price, error) {
	return s.c.UpdateProductPrice(ctx, projectID, productID, Currency(currency), UpdateProductPriceRequest{AmountMicros: int(amountMicros)})
}

func (s *ProductsService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteProduct(ctx, projectID, id)
	return err
}

func (s *ProductsService) Archive(ctx context.Context, projectID, id string) (*Product, error) {
	return s.c.ArchiveProduct(ctx, projectID, id)
}

func (s *ProductsService) Restore(ctx context.Context, projectID, id string) (*Product, error) {
	return s.c.UnarchiveProduct(ctx, projectID, id)
}

// Push the product configuration to the underlying store.
func (s *ProductsService) Push(ctx context.Context, projectID, id string) error {
	_, err := s.c.CreateProductInStore(ctx, projectID, id, CreateProductInStoreRequest{})
	return err
}

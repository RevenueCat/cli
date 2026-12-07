package api

import (
	"context"
)

type PackagesService struct{ c *Client }

func (s *PackagesService) List(ctx context.Context, projectID, offeringID string) (*Page[Package], error) {
	return s.c.ListPackages(ctx, projectID, offeringID, nil)
}

// ListAll follows next_page until every Package is loaded, for pickers.
func (s *PackagesService) ListAll(ctx context.Context, projectID, offeringID string) (*Page[Package], error) {
	return drain(ctx, func(ctx context.Context, startingAfter *string) (*Page[Package], error) {
		return s.c.ListPackages(ctx, projectID, offeringID, &ListPackagesParams{Limit: new(maxPageSize), StartingAfter: startingAfter})
	})
}

func (s *PackagesService) Get(ctx context.Context, projectID, id string) (*Package, error) {
	return s.c.GetPackage(ctx, projectID, id, &GetPackageParams{Expand: &[]GetPackageParamsExpand{GetPackageParamsExpandProduct}})
}

func (s *PackagesService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeletePackageFromOffering(ctx, projectID, id)
	return err
}

func (s *PackagesService) Create(ctx context.Context, projectID, offeringID string, body CreatePackagesRequest) (*Package, error) {
	return s.c.CreatePackages(ctx, projectID, offeringID, body)
}

func (s *PackagesService) Update(ctx context.Context, projectID, id string, body UpdatePackageRequest) (*Package, error) {
	return s.c.UpdatePackage(ctx, projectID, id, body)
}

func (s *PackagesService) ListProducts(ctx context.Context, projectID, id string) (*ProductsFromPackage, error) {
	return s.c.GetProductsFromPackage(ctx, projectID, id, nil)
}

func (s *PackagesService) AttachProducts(ctx context.Context, projectID, id string, productIDs []string) error {
	products := make([]PackageProductIDAssociation, len(productIDs))
	for i, productID := range productIDs {
		products[i] = PackageProductIDAssociation{
			ProductID:           productID,
			EligibilityCriteria: EligibilityCriteriaAll,
		}
	}
	_, err := s.c.AttachProductsToPackage(ctx, projectID, id, AttachProductsToPackageRequest{Products: products})
	return err
}

func (s *PackagesService) DetachProducts(ctx context.Context, projectID, id string, productIDs []string) error {
	_, err := s.c.DetachProductsFromPackage(ctx, projectID, id, DetachProductsFromPackageRequest{ProductIds: productIDs})
	return err
}

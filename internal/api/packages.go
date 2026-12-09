package api

import (
	"context"
)

type PackagesService struct{ c *Client }

func (s *PackagesService) List(ctx context.Context, projectID, offeringID string, opts ListOptions) (*Page[Package], error) {
	return listPages(ctx, opts, &ListPackagesParams{}, func(ctx context.Context, p *ListPackagesParams) (*Page[Package], error) {
		return s.c.ListPackages(ctx, projectID, offeringID, p)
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

func (s *PackagesService) ListProducts(ctx context.Context, projectID, id string, opts ListOptions) (*ProductsFromPackage, error) {
	return listPages(ctx, opts, &GetProductsFromPackageParams{}, func(ctx context.Context, p *GetProductsFromPackageParams) (*ProductsFromPackage, error) {
		return s.c.GetProductsFromPackage(ctx, projectID, id, p)
	})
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

// ListWithProducts is List with each package's product associations embedded,
// so reading them costs one request per page of packages.
func (s *PackagesService) ListWithProducts(ctx context.Context, projectID, offeringID string, opts ListOptions) (*Page[Package], error) {
	params := &ListPackagesParams{Expand: &[]ListPackagesParamsExpand{ListPackagesParamsExpandItemsProduct}}
	page, err := listPages(ctx, opts, params, func(ctx context.Context, p *ListPackagesParams) (*Page[Package], error) {
		return s.c.ListPackages(ctx, projectID, offeringID, p)
	})
	if err != nil {
		return nil, err
	}
	for i := range page.Items {
		pkg := &page.Items[i]
		pkg.Products, err = completeNested(ctx, pkg.Products, func(ctx context.Context, after string) (*ProductsFromPackage, error) {
			return s.ListProducts(ctx, projectID, pkg.ID, ListOptions{All: true, StartingAfter: after})
		})
		if err != nil {
			return nil, err
		}
	}
	return page, nil
}

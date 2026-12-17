package api

import (
	"context"
)

type MediaAssetsService struct{ c *Client }

func (s *MediaAssetsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[MediaAsset], error) {
	return listPages(ctx, opts, &ListMediaAssetsParams{}, func(ctx context.Context, p *ListMediaAssetsParams) (*Page[MediaAsset], error) {
		return s.c.ListMediaAssets(ctx, projectID, p)
	})
}

func (s *MediaAssetsService) Create(ctx context.Context, projectID string, body CreateMediaAssetRequest) (*MediaAsset, error) {
	return s.c.CreateMediaAsset(ctx, projectID, body)
}

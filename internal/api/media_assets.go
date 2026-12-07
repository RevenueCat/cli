package api

import (
	"context"
)

type MediaAssetsService struct{ c *Client }

func (s *MediaAssetsService) List(ctx context.Context, projectID string, opts *ListOptions) (*Page[MediaAsset], error) {
	limit, after := opts.cursor()
	return s.c.ListMediaAssets(ctx, projectID, &ListMediaAssetsParams{Limit: limit, StartingAfter: after})
}

func (s *MediaAssetsService) Create(ctx context.Context, projectID string, body CreateMediaAssetRequest) (*MediaAsset, error) {
	return s.c.CreateMediaAsset(ctx, projectID, body)
}

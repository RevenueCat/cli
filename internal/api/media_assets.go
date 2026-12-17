package api

import (
	"context"
)

type MediaAssetsService struct{ c *Client }

func (s *MediaAssetsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[MediaAsset], error) {
	return ListMediaAssetsOperation.Fetch(ctx, s.c, projectID, "", opts, ListMediaAssetsParams{})
}

func (s *MediaAssetsService) Create(ctx context.Context, projectID string, body CreateMediaAssetRequest) (*MediaAsset, error) {
	return s.c.CreateMediaAsset(ctx, projectID, body)
}

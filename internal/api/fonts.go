package api

import (
	"context"
)

type FontsService struct{ c *Client }

func (s *FontsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[Font], error) {
	return ListFontsOperation.Fetch(ctx, s.c, projectID, "", opts, ListFontsParams{})
}

func (s *FontsService) Create(ctx context.Context, projectID string, body CreateFontRequest) (*Font, error) {
	return s.c.CreateFont(ctx, projectID, body)
}

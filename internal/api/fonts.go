package api

import (
	"context"
)

type FontsService struct{ c *Client }

func (s *FontsService) List(ctx context.Context, projectID string, opts *ListOptions) (*Page[Font], error) {
	limit, after := opts.cursor()
	return s.c.ListFonts(ctx, projectID, &ListFontsParams{Limit: limit, StartingAfter: after})
}

func (s *FontsService) Create(ctx context.Context, projectID string, body CreateFontRequest) (*Font, error) {
	return s.c.CreateFont(ctx, projectID, body)
}

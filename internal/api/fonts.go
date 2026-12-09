package api

import (
	"context"
)

type FontsService struct{ c *Client }

func (s *FontsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[Font], error) {
	return listPages(ctx, opts, &ListFontsParams{}, func(ctx context.Context, p *ListFontsParams) (*Page[Font], error) {
		return s.c.ListFonts(ctx, projectID, p)
	})
}

func (s *FontsService) Create(ctx context.Context, projectID string, body CreateFontRequest) (*Font, error) {
	return s.c.CreateFont(ctx, projectID, body)
}

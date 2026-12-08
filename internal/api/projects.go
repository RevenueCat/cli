package api

import (
	"context"
)

type ProjectsService struct{ c *Client }

func (s *ProjectsService) List(ctx context.Context, opts ListOptions) (*Page[Project], error) {
	return listPages(ctx, opts, &ListProjectsParams{}, func(ctx context.Context, p *ListProjectsParams) (*Page[Project], error) {
		return s.c.ListProjects(ctx, p)
	})
}

func (s *ProjectsService) Create(ctx context.Context, body ProjectCreate) (*Project, error) {
	return s.c.CreateProject(ctx, body)
}

// Get resolves a single project by ID. The v2 API has no per-project GET, so
// this lists and filters.
func (s *ProjectsService) Get(ctx context.Context, id string) (*Project, error) {
	page, err := s.List(ctx, ListOptions{All: true})
	if err != nil {
		return nil, err
	}
	for i := range page.Items {
		if page.Items[i].ID == id {
			return &page.Items[i], nil
		}
	}
	return nil, &APIError{Status: 404, Type: string(ErrorTypeResourceMissing), Message: "project " + id + " not found"}
}

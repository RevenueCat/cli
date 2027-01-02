package api

import (
	"context"
)

// CollaboratorsService wraps /collaborators, the people with access to a project.
type CollaboratorsService struct{ c *Client }

func (s *CollaboratorsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[Collaborator], error) {
	return listPages(ctx, opts, &ListCollaboratorsParams{}, func(ctx context.Context, p *ListCollaboratorsParams) (*Page[Collaborator], error) {
		return s.c.ListCollaborators(ctx, projectID, p)
	})
}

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

func (s *CollaboratorsService) Invite(ctx context.Context, projectID string, in InviteCollaboratorRequest) (*Collaborator, error) {
	return s.c.InviteCollaborator(ctx, projectID, in)
}

func (s *CollaboratorsService) Update(ctx context.Context, projectID, collaboratorID string, in UpdateCollaboratorRequest) (*Collaborator, error) {
	return s.c.UpdateCollaborator(ctx, projectID, collaboratorID, in)
}

func (s *CollaboratorsService) Remove(ctx context.Context, projectID, collaboratorID string) (*RemovedCollaborator, error) {
	return s.c.RemoveCollaborator(ctx, projectID, collaboratorID)
}

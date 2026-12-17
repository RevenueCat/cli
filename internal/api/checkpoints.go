package api

import (
	"context"
)

// CheckpointsService wraps /checkpoints, the points in an app where
// Checkpoint rules decide which Flow to show.
type CheckpointsService struct{ c *Client }

func (s *CheckpointsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[Checkpoint], error) {
	return ListCheckpointsOperation.Fetch(ctx, s.c, projectID, "", opts, ListCheckpointsParams{})
}

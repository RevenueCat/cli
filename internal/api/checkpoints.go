package api

import (
	"context"
)

// CheckpointsService wraps /checkpoints, the points in an app where
// Checkpoint rules decide which Flow to show.
type CheckpointsService struct{ c *Client }

func (s *CheckpointsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[Checkpoint], error) {
	return listPages(ctx, opts, &ListCheckpointsParams{}, func(ctx context.Context, p *ListCheckpointsParams) (*Page[Checkpoint], error) {
		return s.c.ListCheckpoints(ctx, projectID, p)
	})
}

func (s *CheckpointsService) Create(ctx context.Context, projectID string, body CreateCheckpointRequest) (*Checkpoint, error) {
	return s.c.CreateCheckpoint(ctx, projectID, body)
}

// ReorderRules replaces the whole evaluation order. ruleIDs must name exactly
// the rules assigned to the checkpoint, or the API answers 409.
func (s *CheckpointsService) ReorderRules(ctx context.Context, projectID, checkpointID string, ruleIDs []string) (*CheckpointRuleOrder, error) {
	return s.c.ReorderCheckpointRules(ctx, projectID, checkpointID, ReorderCheckpointRulesRequest{RuleIds: ruleIDs})
}

package api

import (
	"context"
)

type AuditService struct{ c *Client }

type ListAuditOptions = ListOptions

func (s *AuditService) List(ctx context.Context, projectID string, opts *ListAuditOptions) (*Page[AuditLog], error) {
	limit, after := opts.cursor()
	return s.c.ListAuditLogs(ctx, projectID, &ListAuditLogsParams{Limit: limit, StartingAfter: after})
}

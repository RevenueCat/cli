package api

import (
	"context"
)

type AuditService struct{ c *Client }

func (s *AuditService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[AuditLog], error) {
	return listPages(ctx, opts, &ListAuditLogsParams{}, func(ctx context.Context, p *ListAuditLogsParams) (*Page[AuditLog], error) {
		return s.c.ListAuditLogs(ctx, projectID, p)
	})
}

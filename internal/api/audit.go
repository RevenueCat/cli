package api

import (
	"context"
)

type AuditService struct{ c *Client }

func (s *AuditService) List(ctx context.Context, projectID string, opts ListOptions, filters ListAuditLogsParams) (*Page[AuditLog], error) {
	return listPages(ctx, opts, &filters, func(ctx context.Context, p *ListAuditLogsParams) (*Page[AuditLog], error) {
		return s.c.ListAuditLogs(ctx, projectID, p)
	})
}

package api

import (
	"context"
)

type MetricsService struct{ c *Client }

// Overview is not paginated; it returns a fixed bundle of project-wide KPIs.
func (s *MetricsService) Overview(ctx context.Context, projectID string) (*OverviewMetrics, error) {
	return s.c.GetOverviewMetrics(ctx, projectID, nil)
}

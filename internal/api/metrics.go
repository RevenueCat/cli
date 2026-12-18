package api

import (
	"context"
)

type MetricsService struct{ c *Client }

// GetOverview is not paginated; it returns a fixed bundle of project-wide KPIs.
func (s *MetricsService) GetOverview(ctx context.Context, projectID string) (*OverviewMetrics, error) {
	return s.c.GetOverviewMetrics(ctx, projectID, nil)
}

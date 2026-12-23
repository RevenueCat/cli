package api

import "context"

// UIConfigService wraps /ui_config, the project's one paywall UI configuration.
type UIConfigService struct{ c *Client }

func (s *UIConfigService) Get(ctx context.Context, projectID string) (*UIConfig, error) {
	return s.c.GetProjectUIConfig(ctx, projectID)
}

func (s *UIConfigService) Update(ctx context.Context, projectID string, body UpdateProjectUIConfigRequest) (*UIConfig, error) {
	return s.c.UpdateProjectUIConfig(ctx, projectID, body)
}

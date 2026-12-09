package api

import (
	"context"
)

// WebhooksService wraps /integrations/webhooks — the bare /integrations URL
// 404s, the sub-type is part of the path.
type WebhooksService struct{ c *Client }

func (s *WebhooksService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[WebhookIntegration], error) {
	return listPages(ctx, opts, &ListWebhookIntegrationsParams{}, func(ctx context.Context, p *ListWebhookIntegrationsParams) (*Page[WebhookIntegration], error) {
		return s.c.ListWebhookIntegrations(ctx, projectID, p)
	})
}

func (s *WebhooksService) Get(ctx context.Context, projectID, id string) (*WebhookIntegration, error) {
	return s.c.GetWebhookIntegration(ctx, projectID, id)
}

func (s *WebhooksService) Create(ctx context.Context, projectID string, body CreateWebhookIntegrationInput) (*WebhookIntegration, error) {
	return s.c.CreateWebhookIntegration(ctx, projectID, body)
}

func (s *WebhooksService) Update(ctx context.Context, projectID, id string, body UpdateWebhookIntegrationInput) (*WebhookIntegration, error) {
	return s.c.UpdateWebhookIntegration(ctx, projectID, id, body)
}

func (s *WebhooksService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteWebhookIntegration(ctx, projectID, id)
	return err
}

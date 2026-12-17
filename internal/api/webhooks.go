package api

import (
	"context"
	"net/http"

	"github.com/google/uuid"
)

// WebhooksService wraps the webhook-specific /integrations/webhooks endpoints.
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

// WebhookUpdate distinguishes an omitted filter (keep) from explicit null (clear).
// The generated input collapses both into nil. A pointer to a nil value sends null.
type WebhookUpdate struct {
	Name        *string                                    `json:"name,omitempty"`
	URL         *string                                    `json:"url,omitempty"`
	AppID       **string                                   `json:"app_id,omitempty"`
	Environment **UpdateWebhookIntegrationInputEnvironment `json:"environment,omitempty"`
	EventTypes  *[]WebhookEventType                        `json:"event_types,omitempty"`
	Status      *UpdateWebhookIntegrationInputStatus       `json:"status,omitempty"`
}

// CreateInput omits cleared filters so new webhooks use the server defaults.
func (w WebhookUpdate) CreateInput(name, url string) CreateWebhookIntegrationInput {
	body := CreateWebhookIntegrationInput{Name: name, URL: url, Status: (*CreateWebhookIntegrationInputStatus)(w.Status)}
	if w.AppID != nil {
		body.AppID = *w.AppID
	}
	if w.Environment != nil {
		body.Environment = (*CreateWebhookIntegrationInputEnvironment)(*w.Environment)
	}
	if w.EventTypes != nil && *w.EventTypes != nil {
		body.EventTypes = w.EventTypes
	}
	return body
}

func (s *WebhooksService) Update(ctx context.Context, projectID, id string, body WebhookUpdate) (*WebhookIntegration, error) {
	path, err := updateWebhookIntegrationPath(projectID, id)
	if err != nil {
		return nil, err
	}
	var out WebhookIntegration
	if err := s.c.do(ctx, http.MethodPost, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *WebhooksService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteWebhookIntegration(ctx, projectID, id)
	return err
}

// Signing uses the generic integration resource. Only rotation returns the value.
func (s *WebhooksService) RotateSigningSecret(ctx context.Context, projectID, id string) (string, error) {
	result, err := s.c.RotateIntegrationSecret(ctx, projectID, id, "signing_secret")
	if err != nil {
		return "", err
	}
	return result.Value, nil
}

func (s *WebhooksService) DisableSigning(ctx context.Context, projectID, id string) error {
	return s.c.DeleteIntegrationSecret(ctx, projectID, id, "signing_secret")
}

func (s *WebhooksService) SendTest(ctx context.Context, projectID, id string) (*IntegrationTestResult, error) {
	return s.c.TestIntegration(ctx, projectID, id)
}

func (s *WebhooksService) Retry(ctx context.Context, projectID, id string, eventID uuid.UUID) (*IntegrationEventDeliveryRetry, error) {
	return s.c.RetryIntegrationEventDelivery(ctx, projectID, id, eventID)
}

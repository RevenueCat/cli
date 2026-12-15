package api

import (
	"context"
	"net/http"

	"github.com/google/uuid"
)

func (s *IntegrationsService) ListDeliveries(ctx context.Context, projectID, id string, opts ListOptions, filters ListIntegrationEventDeliveriesParams) (*Page[IntegrationEventDelivery], error) {
	return listPages(ctx, opts, &filters, func(ctx context.Context, p *ListIntegrationEventDeliveriesParams) (*Page[IntegrationEventDelivery], error) {
		return s.c.ListIntegrationEventDeliveries(ctx, projectID, id, p)
	})
}

// The generated request_body union cannot decode a text or array payload.
// Decode response text and metadata without request bodies or headers.
type DeliveryDetail struct {
	IntegrationEventDelivery
	Attempts []struct {
		ResponseBody  *string                               `json:"response_body,omitempty"`
		AttemptNumber int                                   `json:"attempt_number"`
		AttemptedAt   int64                                 `json:"attempted_at"`
		LatencyMs     *int                                  `json:"latency_ms"`
		ResponseCode  *int                                  `json:"response_code"`
		Status        IntegrationEventDeliveryAttemptStatus `json:"status"`
		SkipReasons   *[]string                             `json:"skip_reasons"`
	} `json:"attempts"`
}

// A single event can have several templates, returned together without pagination.
func (s *IntegrationsService) EventDeliveries(ctx context.Context, projectID, id string, eventID uuid.UUID) (*Page[DeliveryDetail], error) {
	path, err := getIntegrationEventDeliveriesPath(projectID, id, eventID)
	if err != nil {
		return nil, err
	}
	var page Page[DeliveryDetail]
	if err := s.c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

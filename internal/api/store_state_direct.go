package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
)

// StoreStateService covers the direct per-product store-state endpoints
// (POST /products/{id}/store_state and friends), as opposed to the
// plan/review/apply lifecycle in StoreStatePlansService.
type StoreStateService struct {
	c *Client
}

// LiveStoreState is the live read of a product's state in its store. Pricing
// is the next effective price per territory (scheduled changes carry
// start_date). It flattens the spec's store-discriminated ProductStoreState
// oneOf, so Get and Set stay on c.do.
type LiveStoreState struct {
	ProjectID   string            `json:"project_id"`
	ProductID   string            `json:"product_id"`
	Store       string            `json:"store"`
	StoreStatus *StoreStatus      `json:"store_status"`
	Common      *StoreStateCommon `json:"common"`
	StoreState  map[string]any    `json:"store_state"`
	// Warnings is a live-only field: human-readable notes about what's missing
	// or needs attention (e.g. incomplete territory pricing). Empty when clean.
	Warnings []string `json:"warnings"`
}

type StoreStatus struct {
	// Status is RevenueCat's normalized health: ok | needs_action | not_found.
	Status string `json:"status"`
	// RawStoreStatus is the store's own state passed through verbatim (e.g. the
	// App Store's MISSING_METADATA, READY_TO_SUBMIT, APPROVED); nil when the
	// product has no store presence yet (e.g. Test Store).
	RawStoreStatus *string `json:"raw_store_status"`
}

type StoreStateCommon struct {
	Pricing *struct {
		TerritoryPrices map[string]TerritoryPrice `json:"territory_prices"`
	} `json:"pricing"`
	Availability *struct {
		Territories map[string]bool `json:"territories"`
	} `json:"availability"`
	Localizations map[string]struct {
		Name        string  `json:"name"`
		Description *string `json:"description"`
	} `json:"localizations"`
}

type TerritoryPrice struct {
	AmountMicros int64   `json:"amount_micros"`
	Currency     string  `json:"currency"`
	StartDate    *string `json:"start_date"`
}

func (s *StoreStateService) Get(ctx context.Context, projectID, productID string) (*LiveStoreState, error) {
	path, err := getProductStoreStatePath(projectID, productID)
	if err != nil {
		return nil, err
	}
	var out LiveStoreState
	if err := s.c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *StoreStateService) ReserveScreenshotUpload(ctx context.Context, projectID, productID, filename string, fileSize int64) (*ProductStoreStateScreenshotUpload, error) {
	return s.c.UploadProductStoreStateScreenshot(ctx, projectID, productID, UploadProductStoreStateScreenshotRequest{Filename: filename, FileSize: fileSize})
}

// Set enqueues a partial store-state update for a product; omitted fields
// leave App Store Connect unchanged.
func (s *StoreStateService) Set(ctx context.Context, projectID, productID string, body map[string]any) (*ProductStoreStateOperationAccepted, error) {
	path, err := setProductStoreStatePath(projectID, productID)
	if err != nil {
		return nil, err
	}
	var out ProductStoreStateOperationAccepted
	if err := s.c.do(ctx, http.MethodPost, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *StoreStateService) GetOperation(ctx context.Context, projectID, productID, operationID string) (*ProductStoreStateOperation, error) {
	id, err := uuid.Parse(operationID)
	if err != nil {
		return nil, fmt.Errorf("invalid operation ID %q: %w", operationID, err)
	}
	return s.c.GetProductStoreStateOperation(ctx, projectID, productID, id)
}

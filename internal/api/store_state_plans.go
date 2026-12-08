package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/google/uuid"
)

type StoreStatePlansService struct{ c *Client }

func (s *StoreStatePlansService) Create(ctx context.Context, projectID string, body CreateProductStoreStatePlanRequest) (*ProductStoreStatePlanCreated, error) {
	return s.c.CreateProductStoreStatePlan(ctx, projectID, body)
}

// List decodes into full plans to preserve the existing list JSON shape and
// retain detail fields when the server provides them.
func (s *StoreStatePlansService) List(ctx context.Context, projectID, status string) (*Page[ProductStoreStatePlan], error) {
	path, err := listProductStoreStatePlansPath(projectID)
	if err != nil {
		return nil, err
	}
	if status != "" {
		path += "?status=" + url.QueryEscape(status)
	}
	var out Page[ProductStoreStatePlan]
	if err := s.c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *StoreStatePlansService) Get(ctx context.Context, projectID, planID string) (*ProductStoreStatePlan, error) {
	id, err := parsePlanID(planID)
	if err != nil {
		return nil, err
	}
	return s.c.GetProductStoreStatePlan(ctx, projectID, id)
}

func (s *StoreStatePlansService) Plan(ctx context.Context, projectID, planID string) (*ProductStoreStatePlanPlanQueued, error) {
	id, err := parsePlanID(planID)
	if err != nil {
		return nil, err
	}
	return s.c.PlanProductStoreStatePlan(ctx, projectID, id, PlanProductStoreStatePlanRequest{})
}

func (s *StoreStatePlansService) Apply(ctx context.Context, projectID, planID string) (*ProductStoreStatePlanApplyQueued, error) {
	id, err := parsePlanID(planID)
	if err != nil {
		return nil, err
	}
	return s.c.ApplyProductStoreStatePlan(ctx, projectID, id, ApplyProductStoreStatePlanRequest{})
}

func (s *StoreStatePlansService) Discard(ctx context.Context, projectID, planID string) (*ProductStoreStatePlanDiscarded, error) {
	id, err := parsePlanID(planID)
	if err != nil {
		return nil, err
	}
	return s.c.DiscardProductStoreStatePlan(ctx, projectID, id, DiscardProductStoreStatePlanRequest{})
}

func parsePlanID(planID string) (uuid.UUID, error) {
	id, err := uuid.Parse(planID)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("invalid plan ID %q: %w", planID, err)
	}
	return id, nil
}

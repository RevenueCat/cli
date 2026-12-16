package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
)

// StoreStatePlansService stays on c.do: desired states are a store-discriminated
// oneOf and diff values are free-form, which the generated types model as opaque
// unions.
type StoreStatePlansService struct{ c *Client }

type StoreStatePlanDesiredState struct {
	ProductID               string                       `json:"product_id,omitempty"`
	CreateRevenueCatProduct *StoreStatePlanProductCreate `json:"create_revenuecat_product,omitempty"`
	Store                   string                       `json:"store"`
	Common                  map[string]any               `json:"common,omitempty"`
	StoreState              map[string]any               `json:"store_state,omitempty"`
}

type StoreStatePlanProductCreate struct {
	AppID           string `json:"app_id"`
	StoreIdentifier string `json:"store_identifier"`
	Type            string `json:"type"`
	DisplayName     string `json:"display_name"`
	Title           string `json:"title"`
}

type StoreStatePlanCreate struct {
	DesiredStates []StoreStatePlanDesiredState `json:"desired_states"`
}

type StoreStatePlanActionResponse struct {
	ID         string `json:"id"`
	Object     string `json:"object"`
	Status     string `json:"status"`
	PollingURL string `json:"polling_url,omitempty"`
}

type StoreStatePlan struct {
	ID            string                       `json:"id"`
	Object        string                       `json:"object"`
	Status        string                       `json:"status"`
	HasChanges    *bool                        `json:"has_changes"`
	Actions       []string                     `json:"actions"`
	Summary       *StoreStatePlanSummary       `json:"summary"`
	DesiredStates []StoreStatePlanDesiredState `json:"desired_states"`
	PlanItems     []StoreStatePlanItem         `json:"plan_items"`
	ErrorMessage  *string                      `json:"error_message"`
	Warnings      []StoreStatePlanWarning      `json:"warnings"`
}

type StoreStatePlanSummary struct {
	ProductsAdded     int64 `json:"products_added"`
	ProductsModified  int64 `json:"products_modified"`
	ProductsUnchanged int64 `json:"products_unchanged"`
}

type StoreStatePlanItem struct {
	ProductID         *string                 `json:"product_id"`
	AppID             *string                 `json:"app_id"`
	StoreIdentifier   *string                 `json:"store_identifier"`
	Action            string                  `json:"action"`
	Diff              []StoreStatePlanDiff    `json:"diff"`
	Warnings          []StoreStatePlanWarning `json:"warnings"`
	ErrorMessage      *string                 `json:"error_message"`
	ApplyStatus       *string                 `json:"apply_status"`
	ApplyErrorMessage *string                 `json:"apply_error_message"`
}

type StoreStatePlanDiff struct {
	Field     string `json:"field"`
	FromValue any    `json:"from_value"`
	ToValue   any    `json:"to_value"`
}

type StoreStatePlanWarning struct {
	Severity string `json:"severity"`
	Field    string `json:"field"`
	Message  string `json:"message"`
}

// CreateReviewScreenshot stages a review screenshot in RevenueCat. A plan
// attaches it to a product through store_state.review_information.screenshot.asset_id.
func (s *StoreStatePlansService) CreateReviewScreenshot(ctx context.Context, projectID, appID string, body CreateProductStoreStateReviewScreenshotRequest) (*ProductStoreStateReviewScreenshot, error) {
	return s.c.CreateProductStoreStateReviewScreenshot(ctx, projectID, appID, body)
}

func (s *StoreStatePlansService) Create(ctx context.Context, projectID string, body StoreStatePlanCreate) (*StoreStatePlanActionResponse, error) {
	path, err := createProductStoreStatePlanPath(projectID)
	if err != nil {
		return nil, err
	}
	var out StoreStatePlanActionResponse
	if err := s.c.do(ctx, http.MethodPost, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type StoreStatePlanListOptions struct {
	ListOptions
	Status string
}

func (s *StoreStatePlansService) List(ctx context.Context, projectID string, opts StoreStatePlanListOptions) (*ListProductStoreStatePlans, error) {
	params := &ListProductStoreStatePlansParams{Status: optional(ListProductStoreStatePlansParamsStatus(opts.Status))}
	return listPages(ctx, opts.ListOptions, params, func(ctx context.Context, p *ListProductStoreStatePlansParams) (*ListProductStoreStatePlans, error) {
		return s.c.ListProductStoreStatePlans(ctx, projectID, p)
	})
}

func (s *StoreStatePlansService) Get(ctx context.Context, projectID, planID string) (*StoreStatePlan, error) {
	id, err := parsePlanID(planID)
	if err != nil {
		return nil, err
	}
	path, err := getProductStoreStatePlanPath(projectID, id)
	if err != nil {
		return nil, err
	}
	var out StoreStatePlan
	if err := s.c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *StoreStatePlansService) Plan(ctx context.Context, projectID, planID string) (*StoreStatePlanActionResponse, error) {
	return s.action(ctx, projectID, planID, planProductStoreStatePlanPath)
}

func (s *StoreStatePlansService) Apply(ctx context.Context, projectID, planID string) (*StoreStatePlanActionResponse, error) {
	return s.action(ctx, projectID, planID, applyProductStoreStatePlanPath)
}

func (s *StoreStatePlansService) Discard(ctx context.Context, projectID, planID string) (*StoreStatePlanActionResponse, error) {
	return s.action(ctx, projectID, planID, discardProductStoreStatePlanPath)
}

func (s *StoreStatePlansService) action(ctx context.Context, projectID, planID string, actionPath func(string, uuid.UUID) (string, error)) (*StoreStatePlanActionResponse, error) {
	id, err := parsePlanID(planID)
	if err != nil {
		return nil, err
	}
	path, err := actionPath(projectID, id)
	if err != nil {
		return nil, err
	}
	var out StoreStatePlanActionResponse
	if err := s.c.do(ctx, http.MethodPost, path, struct{}{}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func parsePlanID(planID string) (uuid.UUID, error) {
	id, err := uuid.Parse(planID)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("invalid plan ID %q: %w", planID, err)
	}
	return id, nil
}

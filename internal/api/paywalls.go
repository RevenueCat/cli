package api

import (
	"context"
	"encoding/json"
	"net/http"
)

type PaywallsService struct{ c *Client }

type Paywall struct {
	ID                         string             `json:"id"`
	Name                       string             `json:"name,omitempty"`
	OfferingID                 string             `json:"offering_id,omitempty"`
	AutomaticallyScaleFontSize bool               `json:"automatically_scale_font_size,omitempty"`
	CreatedAt                  Millis             `json:"created_at,omitempty"`
	PublishedAt                *Millis            `json:"published_at"`
	Components                 *PaywallComponents `json:"components,omitempty"`
	Object                     string             `json:"object,omitempty"`
}

// PaywallComponents carries the published and draft component versions when
// a paywall is fetched with expand=components.
type PaywallComponents struct {
	Published *PaywallComponentsVersion `json:"published"`
	Draft     *PaywallComponentsVersion `json:"draft"`
}

type PaywallComponentsVersion struct {
	Revision                   *int            `json:"revision"`
	ComponentsConfig           json.RawMessage `json:"components_config"`
	ComponentsLocalizations    json.RawMessage `json:"components_localizations"`
	StateDeclarations          json.RawMessage `json:"state_declarations,omitempty"`
	DefaultLocale              string          `json:"default_locale"`
	AutomaticallyScaleFontSize *bool           `json:"automatically_scale_font_size"`
}

// PaywallDraftUpdate is the PATCH body that saves component state onto a
// paywall draft. Revision must match the server's current draft revision;
// stale writes are rejected with HTTP 409.
type PaywallDraftUpdate struct {
	Revision                int             `json:"revision"`
	ComponentsConfig        json.RawMessage `json:"components_config"`
	ComponentsLocalizations json.RawMessage `json:"components_localizations"`
	// Unset must marshal as an omitted field, never as null: the server keeps
	// stored declarations when the field is absent but clears them on explicit null.
	StateDeclarations          json.RawMessage `json:"state_declarations,omitempty"`
	DefaultLocale              string          `json:"default_locale"`
	Name                       *string         `json:"name,omitempty"`
	AutomaticallyScaleFontSize *bool           `json:"automatically_scale_font_size,omitempty"`
}

func (s *PaywallsService) List(ctx context.Context, projectID string) (*Page[Paywall], error) {
	return s.c.ListPaywalls(ctx, projectID, nil)
}

// ListAll follows next_page until every Paywall is loaded, for pickers.
func (s *PaywallsService) ListAll(ctx context.Context, projectID string) (*Page[Paywall], error) {
	return drain(ctx, func(ctx context.Context, startingAfter *string) (*Page[Paywall], error) {
		return s.c.ListPaywalls(ctx, projectID, &ListPaywallsParams{Limit: new(maxPageSize), StartingAfter: startingAfter})
	})
}

func (s *PaywallsService) Get(ctx context.Context, projectID, id string) (*Paywall, error) {
	return s.c.GetPaywall(ctx, projectID, id, nil)
}

// GetWithComponents fetches a paywall including its published and draft
// component versions.
func (s *PaywallsService) GetWithComponents(ctx context.Context, projectID, id string) (*Paywall, error) {
	return s.c.GetPaywall(ctx, projectID, id, &GetPaywallParams{Expand: &[]GetPaywallParamsExpand{GetPaywallParamsExpandComponents}})
}

// UpdateDraft saves component state onto the paywall draft.
func (s *PaywallsService) UpdateDraft(ctx context.Context, projectID, id string, body PaywallDraftUpdate) (*Paywall, error) {
	return s.c.UpdatePaywall(ctx, projectID, id, body)
}

// PaywallComponentsCreate is the from-components create variant: offering
// optional, so paywalls can exist standalone and attach later. The spec's
// CreatePaywallRequest is a oneOf union, so this posts via c.do.
type PaywallComponentsCreate struct {
	OfferingID              string          `json:"offering_id,omitempty"`
	Name                    string          `json:"name,omitempty"`
	ComponentsConfig        json.RawMessage `json:"components_config"`
	ComponentsLocalizations json.RawMessage `json:"components_localizations"`
	DefaultLocale           string          `json:"default_locale,omitempty"`
}

func (s *PaywallsService) CreateFromComponents(ctx context.Context, projectID string, body PaywallComponentsCreate) (*Paywall, error) {
	path, err := createPaywallPath(projectID)
	if err != nil {
		return nil, err
	}
	var out Paywall
	if err := s.c.do(ctx, http.MethodPost, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetOffering attaches (non-nil) or detaches (nil) the paywall's offering. It
// PATCHes a partial body because PaywallDraftUpdate can't express a null offering_id.
func (s *PaywallsService) SetOffering(ctx context.Context, projectID, id string, revision int, offeringID *string) (*Paywall, error) {
	body := map[string]any{"revision": revision, "offering_id": offeringID}
	path, err := updatePaywallPath(projectID, id)
	if err != nil {
		return nil, err
	}
	var out Paywall
	if err := s.c.do(ctx, http.MethodPatch, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *PaywallsService) Publish(ctx context.Context, projectID, id string) (*Paywall, error) {
	return s.c.PublishPaywall(ctx, projectID, id)
}

func (s *PaywallsService) Unpublish(ctx context.Context, projectID, id string) (*Paywall, error) {
	return s.c.UnpublishPaywall(ctx, projectID, id)
}

func (s *PaywallsService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeletePaywall(ctx, projectID, id)
	return err
}

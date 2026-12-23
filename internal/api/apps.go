package api

import (
	"context"
)

type AppsService struct{ c *Client }

// AppCreate is hand-written for the same reason as App (apps_types.go): the
// spec models it as a oneOf union over app types.

type AppCreate struct {
	Name        string              `json:"name"`
	Type        string              `json:"type"`
	Amazon      *AmazonAppConfig    `json:"amazon,omitempty"`
	AppStore    *AppStoreAppConfig  `json:"app_store,omitempty"`
	MacAppStore *MacAppStoreConfig  `json:"mac_app_store,omitempty"`
	Paddle      *PaddleAppConfig    `json:"paddle,omitempty"`
	PlayStore   *PlayStoreAppConfig `json:"play_store,omitempty"`
	RCBilling   *RCBillingConfig    `json:"rc_billing,omitempty"`
	Roku        *RokuAppConfig      `json:"roku,omitempty"`
	Stripe      *StripeAppConfig    `json:"stripe,omitempty"`
}

type AmazonAppConfig struct {
	PackageName  string  `json:"package_name"`
	SharedSecret *string `json:"shared_secret,omitempty"`
}

type AppStoreAppConfig struct {
	BundleID                    string  `json:"bundle_id,omitempty"`
	SharedSecret                *string `json:"shared_secret,omitempty"`
	SubscriptionPrivateKey      *string `json:"subscription_private_key,omitempty"`
	SubscriptionKeyID           *string `json:"subscription_key_id,omitempty"`
	SubscriptionKeyIssuer       *string `json:"subscription_key_issuer,omitempty"`
	AppStoreConnectAPIKey       *string `json:"app_store_connect_api_key,omitempty"`
	AppStoreConnectAPIKeyID     *string `json:"app_store_connect_api_key_id,omitempty"`
	AppStoreConnectAPIKeyIssuer *string `json:"app_store_connect_api_key_issuer,omitempty"`
	AppStoreConnectVendorNumber *string `json:"app_store_connect_vendor_number,omitempty"`
}

type MacAppStoreConfig struct {
	BundleID     string  `json:"bundle_id"`
	SharedSecret *string `json:"shared_secret,omitempty"`
}

type PaddleAppConfig struct {
	PaddleAPIKey    *string `json:"paddle_api_key,omitempty"`
	PaddleIsSandbox *bool   `json:"paddle_is_sandbox,omitempty"`
}

type PlayStoreAppConfig struct {
	PackageName string `json:"package_name,omitempty"`
}

type RCBillingConfig struct {
	AppName         string  `json:"app_name"`
	DefaultCurrency *string `json:"default_currency,omitempty"`
	StripeAccountID *string `json:"stripe_account_id,omitempty"`
	SupportEmail    *string `json:"support_email,omitempty"`
}

type RokuAppConfig struct {
	RokuAPIKey      *string `json:"roku_api_key,omitempty"`
	RokuChannelID   *string `json:"roku_channel_id,omitempty"`
	RokuChannelName *string `json:"roku_channel_name,omitempty"`
}

type StripeAppConfig struct {
	StripeAccountID *string `json:"stripe_account_id,omitempty"`
}

func (s *AppsService) List(ctx context.Context, projectID string, opts ListOptions) (*Page[App], error) {
	return listPages(ctx, opts, &ListAppsParams{}, func(ctx context.Context, p *ListAppsParams) (*Page[App], error) {
		return s.c.ListApps(ctx, projectID, p)
	})
}

func (s *AppsService) Get(ctx context.Context, projectID, id string) (*App, error) {
	return s.c.GetApp(ctx, projectID, id)
}

func (s *AppsService) Create(ctx context.Context, projectID string, body AppCreate) (*App, error) {
	return s.c.CreateApp(ctx, projectID, body)
}

func (s *AppsService) Update(ctx context.Context, projectID, id string, body UpdateAppRequest) (*App, error) {
	return s.c.UpdateApp(ctx, projectID, id, body)
}

func (s *AppsService) Delete(ctx context.Context, projectID, id string) error {
	_, err := s.c.DeleteApp(ctx, projectID, id)
	return err
}

func (s *AppsService) PublicAPIKeys(ctx context.Context, projectID, appID string) (*ListPublicAPIKeys, error) {
	return s.c.ListAppPublicAPIKeys(ctx, projectID, appID)
}

func (s *AppsService) ConfigureServerNotifications(ctx context.Context, projectID, appID string, body ConfigureAppStoreServerNotificationsRequest) (*AppStoreServerNotificationsConfiguration, error) {
	return s.c.ConfigureAppStoreServerNotifications(ctx, projectID, appID, body)
}

func (s *AppsService) StoreKitConfig(ctx context.Context, projectID, appID string) (*StoreKitConfigFile, error) {
	return s.c.GetAppStorekitConfig(ctx, projectID, appID)
}

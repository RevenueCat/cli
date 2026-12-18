package api

import (
	"context"
)

type CustomersService struct{ c *Client }

func (s *CustomersService) List(ctx context.Context, projectID, search string, opts ListOptions) (*Page[Customer], error) {
	return s.ListWithFilters(ctx, projectID, opts, ListCustomersParams{Search: optional(search)})
}

func (s *CustomersService) ListWithFilters(ctx context.Context, projectID string, opts ListOptions, filters ListCustomersParams) (*Page[Customer], error) {
	return listPages(ctx, opts, &filters, func(ctx context.Context, p *ListCustomersParams) (*Page[Customer], error) {
		return s.c.ListCustomers(ctx, projectID, p)
	})
}

func (s *CustomersService) GetBlocked(ctx context.Context, projectID string) (*ListBlockedCustomers, error) {
	return s.c.ListBlockedCustomers(ctx, projectID)
}

func (s *CustomersService) Block(ctx context.Context, projectID, customerID string) error {
	return s.c.BlockCustomer(ctx, projectID, customerID)
}

func (s *CustomersService) Unblock(ctx context.Context, projectID, customerID string) error {
	return s.c.UnblockCustomer(ctx, projectID, customerID)
}

func (s *CustomersService) Get(ctx context.Context, projectID, customerID string) (*Customer, error) {
	return s.c.GetCustomer(ctx, projectID, customerID, nil)
}

func (s *CustomersService) Subscriptions(ctx context.Context, projectID, customerID string, opts ListOptions) (*Page[Subscription], error) {
	return listPages(ctx, opts, &ListSubscriptionsParams{}, func(ctx context.Context, p *ListSubscriptionsParams) (*Page[Subscription], error) {
		return s.c.ListSubscriptions(ctx, projectID, customerID, p)
	})
}

func (s *CustomersService) Purchases(ctx context.Context, projectID, customerID string, opts ListOptions) (*Page[Purchase], error) {
	return listPages(ctx, opts, &ListPurchasesParams{}, func(ctx context.Context, p *ListPurchasesParams) (*Page[Purchase], error) {
		return s.c.ListPurchases(ctx, projectID, customerID, p)
	})
}

// ActiveEntitlements is also embedded in the customer GET response.
func (s *CustomersService) ActiveEntitlements(ctx context.Context, projectID, customerID string, opts ListOptions) (*Page[CustomerEntitlement], error) {
	return listPages(ctx, opts, &ListCustomerActiveEntitlementsParams{}, func(ctx context.Context, p *ListCustomerActiveEntitlementsParams) (*Page[CustomerEntitlement], error) {
		return s.c.ListCustomerActiveEntitlements(ctx, projectID, customerID, p)
	})
}

// GrantEntitlement takes expires_at (ms since epoch) and returns the full
// Customer with the granted entitlement embedded.
func (s *CustomersService) GrantEntitlement(ctx context.Context, projectID, customerID, entitlementID string, expiresAt int64) (*Customer, error) {
	return s.c.GrantCustomerEntitlement(ctx, projectID, customerID, GrantCustomerEntitlementRequest{
		EntitlementID: entitlementID,
		ExpiresAt:     expiresAt,
	})
}

func (s *CustomersService) RevokeEntitlement(ctx context.Context, projectID, customerID, entitlementID string) error {
	_, err := s.c.RevokeCustomerGrantedEntitlement(ctx, projectID, customerID, RevokeCustomerGrantedEntitlementRequest{EntitlementID: entitlementID})
	return err
}

func (s *CustomersService) Aliases(ctx context.Context, projectID, customerID string, opts ListOptions) (*Page[CustomerAlias], error) {
	return listPages(ctx, opts, &ListCustomerAliasesParams{}, func(ctx context.Context, p *ListCustomerAliasesParams) (*Page[CustomerAlias], error) {
		return s.c.ListCustomerAliases(ctx, projectID, customerID, p)
	})
}

func (s *CustomersService) Attributes(ctx context.Context, projectID, customerID string, opts ListOptions) (*Page[CustomerAttribute], error) {
	return listPages(ctx, opts, &ListCustomerAttributesParams{}, func(ctx context.Context, p *ListCustomerAttributesParams) (*Page[CustomerAttribute], error) {
		return s.c.ListCustomerAttributes(ctx, projectID, customerID, p)
	})
}

func (s *CustomersService) SetAttributes(ctx context.Context, projectID, customerID string, attrs map[string]string) error {
	var body SetCustomerAttributesRequest
	for k, v := range attrs {
		item := SetCustomerAttributesRequestAttributesItem{Value: &v}
		if err := item.Name.FromCustomerAttributeCustomName(k); err != nil {
			return err
		}
		body.Attributes = append(body.Attributes, item)
	}
	_, err := s.c.SetCustomerAttributes(ctx, projectID, customerID, body)
	return err
}

func (s *CustomersService) Transfer(ctx context.Context, projectID, sourceCustomerID, targetCustomerID string) error {
	_, err := s.c.TransferCustomerData(ctx, projectID, sourceCustomerID, TransferCustomerDataRequest{TargetCustomerID: targetCustomerID})
	return err
}

// OverrideOffering assigns an offering override; an empty offeringID clears it
// (sends null).
func (s *CustomersService) OverrideOffering(ctx context.Context, projectID, customerID, offeringID string) error {
	var id *string
	if offeringID != "" {
		id = &offeringID
	}
	return s.c.AssignCustomerOffering(ctx, projectID, customerID, AssignCustomerOfferingRequest{OfferingID: id})
}

func (s *CustomersService) RestoreGooglePlay(ctx context.Context, projectID, customerID, orderID string) error {
	_, err := s.c.RestorePurchaseByOrderID(ctx, projectID, customerID, RestorePurchaseByOrderIDRequest{OrderID: orderID})
	return err
}

func (s *CustomersService) VirtualCurrencies(ctx context.Context, projectID, customerID string, opts ListOptions) (*Page[VirtualCurrencyBalance], error) {
	return listPages(ctx, opts, &ListVirtualCurrenciesBalancesParams{}, func(ctx context.Context, p *ListVirtualCurrenciesBalancesParams) (*Page[VirtualCurrencyBalance], error) {
		return s.c.ListVirtualCurrenciesBalances(ctx, projectID, customerID, p)
	})
}

func (s *CustomersService) AdStats(ctx context.Context, projectID, customerID string, sandbox bool) (*CustomerAdStats, error) {
	env := GetCustomerAdStatsParamsEnvironmentProduction
	if sandbox {
		env = GetCustomerAdStatsParamsEnvironmentSandbox
	}
	return s.c.GetCustomerAdStats(ctx, projectID, customerID, &GetCustomerAdStatsParams{Environment: &env})
}

func (s *CustomersService) Events(ctx context.Context, projectID, customerID string, sandbox bool, opts ListOptions) (*Page[CustomerEvent], error) {
	env := ListCustomerEventsParamsEnvironmentProduction
	if sandbox {
		env = ListCustomerEventsParamsEnvironmentSandbox
	}
	return listPages(ctx, opts, &ListCustomerEventsParams{Environment: &env}, func(ctx context.Context, p *ListCustomerEventsParams) (*Page[CustomerEvent], error) {
		return s.c.ListCustomerEvents(ctx, projectID, customerID, p)
	})
}

// AdRewardGrants returns the newest grants, expired ones included. The API
// never returns a next page.
func (s *CustomersService) AdRewardGrants(ctx context.Context, projectID, customerID string, limit int) (*Page[CustomerAdRewardGrant], error) {
	return s.c.ListCustomerAdRewardGrants(ctx, projectID, customerID, &ListCustomerAdRewardGrantsParams{Limit: &limit})
}

// VirtualCurrenciesUpdateBalance sets balances directly; adjustments maps
// currency code to amount.
func (s *CustomersService) VirtualCurrenciesUpdateBalance(ctx context.Context, projectID, customerID string, adjustments map[string]int) error {
	_, err := s.c.UpdateVirtualCurrenciesBalance(ctx, projectID, customerID, nil, UpdateVirtualCurrenciesBalanceRequest{Adjustments: adjustments})
	return err
}

// VirtualCurrenciesTransaction records a transaction; adjustments maps
// currency code to signed amount.
func (s *CustomersService) VirtualCurrenciesTransaction(ctx context.Context, projectID, customerID string, adjustments map[string]int) error {
	_, err := s.c.CreateVirtualCurrenciesTransaction(ctx, projectID, customerID, nil, CreateVirtualCurrenciesTransactionRequest{Adjustments: adjustments})
	return err
}

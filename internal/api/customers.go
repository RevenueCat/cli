package api

import (
	"context"
)

type CustomersService struct{ c *Client }

type ListCustomersOptions = ListOptions

func (s *CustomersService) List(ctx context.Context, projectID string, opts *ListCustomersOptions) (*Page[Customer], error) {
	limit, after := opts.cursor()
	return s.c.ListCustomers(ctx, projectID, &ListCustomersParams{Limit: limit, StartingAfter: after})
}

func (s *CustomersService) Get(ctx context.Context, projectID, customerID string) (*Customer, error) {
	return s.c.GetCustomer(ctx, projectID, customerID, nil)
}

func (s *CustomersService) Subscriptions(ctx context.Context, projectID, customerID string) (*Page[Subscription], error) {
	return s.c.ListSubscriptions(ctx, projectID, customerID, nil)
}

func (s *CustomersService) Purchases(ctx context.Context, projectID, customerID string) (*Page[Purchase], error) {
	return s.c.ListPurchases(ctx, projectID, customerID, nil)
}

// ActiveEntitlements is also embedded in the customer GET response.
func (s *CustomersService) ActiveEntitlements(ctx context.Context, projectID, customerID string) (*Page[CustomerEntitlement], error) {
	return s.c.ListCustomerActiveEntitlements(ctx, projectID, customerID, nil)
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

func (s *CustomersService) Aliases(ctx context.Context, projectID, customerID string) (*Page[CustomerAlias], error) {
	return s.c.ListCustomerAliases(ctx, projectID, customerID, nil)
}

func (s *CustomersService) Attributes(ctx context.Context, projectID, customerID string) (*Page[CustomerAttribute], error) {
	return s.c.ListCustomerAttributes(ctx, projectID, customerID, nil)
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

func (s *CustomersService) VirtualCurrencies(ctx context.Context, projectID, customerID string) (*Page[VirtualCurrencyBalance], error) {
	return s.c.ListVirtualCurrenciesBalances(ctx, projectID, customerID, nil)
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

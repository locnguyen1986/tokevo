package stripegw

import (
	"context"
	"errors"
	"strings"
	"time"

	stripe "github.com/stripe/stripe-go/v84"

	"tokevo/billing/internal/domain/billing"
)

func (g *Gateway) CreateSetupIntent(ctx context.Context, in billing.CreateSetupIntentInput) (billing.SetupIntent, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return billing.SetupIntent{}, errors.New("stripegw: refusing to create a setup intent without an idempotency key")
	}
	if strings.TrimSpace(in.CustomerID) == "" {
		return billing.SetupIntent{}, errors.New("stripegw: a setup intent needs the wallet's customer")
	}
	params := &stripe.SetupIntentCreateParams{
		Customer:           stripe.String(in.CustomerID),
		Usage:              stripe.String("off_session"),
		PaymentMethodTypes: stripe.StringSlice([]string{"card"}),
		Metadata: map[string]string{
			"tokevo_wallet_id":          in.WalletID,
			"tokevo_billing_subject_id": in.SubjectID,
		},
	}
	params.SetIdempotencyKey(in.IdempotencyKey)
	si, err := g.client.V1SetupIntents.Create(ctx, params)
	if err != nil {
		return billing.SetupIntent{}, providerError("create setup intent", err)
	}
	if si == nil || si.ID == "" {
		return billing.SetupIntent{}, errors.New("stripegw: setup intent create returned no id")
	}
	return setupIntentToDomain(si), nil
}

func (g *Gateway) ReadSetupIntent(ctx context.Context, setupIntentID string) (billing.SetupIntent, error) {
	if strings.TrimSpace(setupIntentID) == "" {
		return billing.SetupIntent{}, errors.New("stripegw: a setup intent id is required")
	}
	si, err := g.client.V1SetupIntents.Retrieve(ctx, setupIntentID, &stripe.SetupIntentRetrieveParams{})
	if err != nil {
		return billing.SetupIntent{}, providerError("retrieve setup intent", err)
	}
	return setupIntentToDomain(si), nil
}

func SetupIntentStatusToState(status string) billing.SetupState {
	switch stripe.SetupIntentStatus(strings.ToLower(strings.TrimSpace(status))) {
	case stripe.SetupIntentStatusSucceeded:
		return billing.SetupSucceeded
	case stripe.SetupIntentStatusCanceled:
		return billing.SetupCanceled
	case stripe.SetupIntentStatusRequiresAction, stripe.SetupIntentStatusRequiresConfirmation,
		stripe.SetupIntentStatusRequiresPaymentMethod:
		return billing.SetupRequiresAction
	case stripe.SetupIntentStatusProcessing:
		return billing.SetupProcessing
	}
	return billing.SetupProcessing
}

func setupIntentToDomain(si *stripe.SetupIntent) billing.SetupIntent {
	if si == nil {
		return billing.SetupIntent{}
	}
	out := billing.SetupIntent{
		Provider:     billing.ProviderStripe,
		ID:           si.ID,
		ClientSecret: si.ClientSecret,
		Status:       string(si.Status),
		State:        SetupIntentStatusToState(string(si.Status)),
		Livemode:     si.Livemode,
	}
	if si.Customer != nil {
		out.CustomerID = si.Customer.ID
	}
	if si.PaymentMethod != nil {
		out.PaymentMethodID = si.PaymentMethod.ID
	}
	return out
}

func (g *Gateway) ListPaymentMethods(ctx context.Context, customerID string) ([]billing.ProviderPaymentMethod, error) {
	if strings.TrimSpace(customerID) == "" {
		return nil, errors.New("stripegw: a customer id is required")
	}
	params := &stripe.PaymentMethodListParams{
		Customer: stripe.String(customerID),
		Type:     stripe.String("card"),
	}
	out := []billing.ProviderPaymentMethod{}
	for pm, err := range g.client.V1PaymentMethods.List(ctx, params) {
		if err != nil {
			return nil, providerError("list payment methods", err)
		}
		out = append(out, paymentMethodToDomain(pm))
	}
	return out, nil
}

func (g *Gateway) ReadPaymentMethod(ctx context.Context, paymentMethodID string) (billing.ProviderPaymentMethod, error) {
	if strings.TrimSpace(paymentMethodID) == "" {
		return billing.ProviderPaymentMethod{}, errors.New("stripegw: a payment method id is required")
	}
	pm, err := g.client.V1PaymentMethods.Retrieve(ctx, paymentMethodID, &stripe.PaymentMethodRetrieveParams{})
	if err != nil {
		return billing.ProviderPaymentMethod{}, providerError("retrieve payment method", err)
	}
	return paymentMethodToDomain(pm), nil
}

func (g *Gateway) DetachPaymentMethod(ctx context.Context, paymentMethodID string) error {
	if strings.TrimSpace(paymentMethodID) == "" {
		return errors.New("stripegw: a payment method id is required")
	}
	if _, err := g.client.V1PaymentMethods.Detach(ctx, paymentMethodID, &stripe.PaymentMethodDetachParams{}); err != nil {
		return providerError("detach payment method", err)
	}
	return nil
}

func (g *Gateway) SetCustomerDefaultPaymentMethod(ctx context.Context, customerID, paymentMethodID string) error {
	if strings.TrimSpace(customerID) == "" || strings.TrimSpace(paymentMethodID) == "" {
		return errors.New("stripegw: a customer id and a payment method id are required")
	}
	if _, err := g.client.V1Customers.Update(ctx, customerID, &stripe.CustomerUpdateParams{
		InvoiceSettings: &stripe.CustomerUpdateInvoiceSettingsParams{
			DefaultPaymentMethod: stripe.String(paymentMethodID),
		},
	}); err != nil {
		return providerError("update customer default payment method", err)
	}
	return nil
}

func paymentMethodToDomain(pm *stripe.PaymentMethod) billing.ProviderPaymentMethod {
	if pm == nil {
		return billing.ProviderPaymentMethod{}
	}
	out := billing.ProviderPaymentMethod{Provider: billing.ProviderStripe, ID: pm.ID, Livemode: pm.Livemode, Usable: true}
	if pm.Customer != nil {
		out.CustomerID = pm.Customer.ID
	}
	if pm.Card != nil {
		out.Brand = string(pm.Card.Brand)
		out.Last4 = pm.Card.Last4
		out.ExpMonth = int(pm.Card.ExpMonth)
		out.ExpYear = int(pm.Card.ExpYear)
	}
	if pm.Created != 0 {
		out.Created = time.Unix(pm.Created, 0).UTC()
	}
	return out
}

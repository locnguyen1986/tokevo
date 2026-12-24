package stripegw

import (
	"context"
	"errors"
	"strings"

	stripe "github.com/stripe/stripe-go/v84"

	"tokevo/billing/internal/domain/billing"
)

const paymentIntentDescription = "Tokevo API credit"

func (g *Gateway) CreatePaymentIntent(ctx context.Context, in billing.CreatePaymentIntentInput) (billing.PaymentIntent, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return billing.PaymentIntent{}, errors.New("stripegw: refusing to create a payment intent without an idempotency key")
	}
	if in.GrossMinor <= 0 {
		return billing.PaymentIntent{}, errors.New("stripegw: payment intent amount must be positive")
	}
	currency := strings.ToLower(strings.TrimSpace(in.Currency))
	if currency == "" {
		return billing.PaymentIntent{}, errors.New("stripegw: payment intent currency is required")
	}
	if strings.TrimSpace(in.CustomerID) == "" {
		return billing.PaymentIntent{}, errors.New("stripegw: a payment intent needs the wallet's customer")
	}
	if in.OffSession && in.PaymentMethodID == "" {
		return billing.PaymentIntent{}, errors.New("stripegw: an off-session charge needs a saved payment method")
	}

	meta := map[string]string{
		"tokevo_deposit_id":         in.DepositID,
		"tokevo_billing_subject_id": in.SubjectID,
		"tokevo_principal_minor":    itoa(in.PrincipalMinor),
		"tokevo_fee_minor":          itoa(in.FeeMinor),
	}
	if in.Binding != "" {
		meta[billing.BindingMetadataKey] = in.Binding
	}
	description := in.Description
	if description == "" {
		description = paymentIntentDescription
	}
	params := &stripe.PaymentIntentCreateParams{
		Amount:             stripe.Int64(in.GrossMinor),
		Currency:           stripe.String(currency),
		Customer:           stripe.String(in.CustomerID),
		Description:        stripe.String(description),
		Metadata:           meta,
		PaymentMethodTypes: stripe.StringSlice([]string{"card"}),
	}
	if in.SaveForFutureUse {
		params.SetupFutureUsage = stripe.String("off_session")
	}
	if in.PaymentMethodID != "" {
		params.PaymentMethod = stripe.String(in.PaymentMethodID)
		params.Confirm = stripe.Bool(true)
	}
	if in.OffSession {
		params.OffSession = stripe.Bool(true)
	}
	params.SetIdempotencyKey(in.IdempotencyKey)

	pi, err := g.client.V1PaymentIntents.Create(ctx, params)
	if err != nil {
		var serr *stripe.Error
		if errors.As(err, &serr) && serr.Type == stripe.ErrorTypeCard && serr.PaymentIntent != nil && serr.PaymentIntent.ID != "" {
			out := paymentIntentToDomain(serr.PaymentIntent)
			out.Declined = true
			out.FailureCode = string(serr.Code)
			if serr.DeclineCode != "" && serr.Code == stripe.ErrorCodeCardDeclined {
				out.FailureCode = string(serr.DeclineCode)
			}
			out.FailureMessage = serr.Msg
			return out, nil
		}
		return billing.PaymentIntent{}, providerError("create payment intent", err)
	}
	if pi == nil || pi.ID == "" {
		return billing.PaymentIntent{}, errors.New("stripegw: payment intent create returned no id")
	}
	return paymentIntentToDomain(pi), nil
}

func (g *Gateway) ReadPaymentIntent(ctx context.Context, intentID string) (billing.ProviderPaymentFacts, error) {
	if strings.TrimSpace(intentID) == "" {
		return billing.ProviderPaymentFacts{}, errors.New("stripegw: a payment intent id is required")
	}
	pi, err := g.client.V1PaymentIntents.Retrieve(ctx, intentID, &stripe.PaymentIntentRetrieveParams{
		Expand: []*string{
			stripe.String("latest_charge"),
			stripe.String("latest_charge.balance_transaction"),
		},
	})
	if err != nil {
		return billing.ProviderPaymentFacts{}, providerError("retrieve payment intent", err)
	}
	facts := factsFromPaymentIntent(pi)
	facts.Source = "reconcile:payment_intent.retrieve"
	return facts, nil
}

func (g *Gateway) CancelPaymentIntent(ctx context.Context, intentID string) (billing.ProviderPaymentFacts, error) {
	if strings.TrimSpace(intentID) == "" {
		return billing.ProviderPaymentFacts{}, errors.New("stripegw: a payment intent id is required")
	}
	pi, err := g.client.V1PaymentIntents.Cancel(ctx, intentID, &stripe.PaymentIntentCancelParams{
		CancellationReason: stripe.String("abandoned"),
	})
	if err != nil {
		return billing.ProviderPaymentFacts{}, providerError("cancel payment intent", err)
	}
	facts := factsFromPaymentIntent(pi)
	facts.Source = "reconcile:payment_intent.cancel"
	return facts, nil
}

func (g *Gateway) ConfirmPaymentIntent(ctx context.Context, in billing.ConfirmPaymentIntentInput) (billing.PaymentIntent, error) {
	if strings.TrimSpace(in.PaymentIntentID) == "" {
		return billing.PaymentIntent{}, errors.New("stripegw: a payment intent id is required")
	}
	pi, err := g.client.V1PaymentIntents.Retrieve(ctx, in.PaymentIntentID, &stripe.PaymentIntentRetrieveParams{})
	if err != nil {
		return billing.PaymentIntent{}, providerError("retrieve payment intent", err)
	}
	return paymentIntentToDomain(pi), nil
}

func PaymentIntentStatusToState(status string) billing.PaymentIntentState {
	switch stripe.PaymentIntentStatus(strings.ToLower(strings.TrimSpace(status))) {
	case stripe.PaymentIntentStatusSucceeded:
		return billing.PaymentIntentSucceeded
	case stripe.PaymentIntentStatusCanceled:
		return billing.PaymentIntentCanceled
	case stripe.PaymentIntentStatusRequiresAction, stripe.PaymentIntentStatusRequiresConfirmation:
		return billing.PaymentIntentRequiresAction
	case stripe.PaymentIntentStatusRequiresPaymentMethod:
		return billing.PaymentIntentRequiresPaymentMethod
	case stripe.PaymentIntentStatusProcessing, stripe.PaymentIntentStatusRequiresCapture:
		return billing.PaymentIntentProcessing
	}
	return billing.PaymentIntentProcessing
}

func PaymentIntentStatusToPayment(status string) billing.PaymentStatus {
	return PaymentIntentStatusToState(status).PaymentStatus()
}

func paymentIntentToDomain(pi *stripe.PaymentIntent) billing.PaymentIntent {
	out := billing.PaymentIntent{
		Provider:     billing.ProviderStripe,
		ID:           pi.ID,
		ClientSecret: pi.ClientSecret,
		Status:       string(pi.Status),
		State:        PaymentIntentStatusToState(string(pi.Status)),
		Livemode:     pi.Livemode,
		AmountMinor:  pi.Amount,
		Currency:     strings.ToUpper(string(pi.Currency)),
	}
	if pi.Customer != nil {
		out.CustomerID = pi.Customer.ID
	}
	if pi.PaymentMethod != nil {
		out.PaymentMethodID = pi.PaymentMethod.ID
	}
	if pi.LatestCharge != nil {
		out.LatestChargeID = pi.LatestCharge.ID
	}
	return out
}

func factsFromPaymentIntent(pi *stripe.PaymentIntent) billing.ProviderPaymentFacts {
	if pi == nil {
		return billing.ProviderPaymentFacts{}
	}
	paid := pi.Status == stripe.PaymentIntentStatusSucceeded
	f := billing.ProviderPaymentFacts{
		Provider:         billing.ProviderStripe,
		Paid:             paid,
		Status:           PaymentIntentStatusToPayment(string(pi.Status)),
		DepositID:        pi.Metadata["tokevo_deposit_id"],
		SubjectID:        pi.Metadata["tokevo_billing_subject_id"],
		Binding:          pi.Metadata[billing.BindingMetadataKey],
		AmountTotalMinor: pi.Amount,
		Currency:         strings.ToUpper(string(pi.Currency)),
		Livemode:         pi.Livemode,
		PaymentIntentID:  pi.ID,
	}
	if paid && pi.AmountReceived != 0 {
		f.AmountTotalMinor = pi.AmountReceived
	}
	if pi.Customer != nil {
		f.CustomerID = pi.Customer.ID
	}
	if ch := pi.LatestCharge; ch != nil {
		f.ChargeID = ch.ID
		f.AmountRefundedMinor = ch.AmountRefunded
		f.Disputed = ch.Disputed
		if bt := ch.BalanceTransaction; bt != nil {
			f.BalanceTransactionID = bt.ID
		}
		applyChargeReceiptFacts(&f, ch)
	}
	return f
}

func applyChargeReceiptFacts(f *billing.ProviderPaymentFacts, ch *stripe.Charge) {
	if ch == nil || ch.Created == 0 {
		return
	}
	f.ReceiptURL = ch.ReceiptURL
	if ch.PaymentMethodDetails != nil && ch.PaymentMethodDetails.Card != nil {
		f.CardBrand = string(ch.PaymentMethodDetails.Card.Brand)
		f.CardLast4 = ch.PaymentMethodDetails.Card.Last4
	}
}

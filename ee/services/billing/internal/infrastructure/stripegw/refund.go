package stripegw

import (
	"context"
	"errors"
	"strings"

	stripe "github.com/stripe/stripe-go/v84"

	"tokevo/billing/internal/domain/billing"
)

func (g *Gateway) RefundPayment(
	ctx context.Context, in billing.RefundPaymentInput,
) (billing.ProviderRefundResult, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return billing.ProviderRefundResult{}, errors.New(
			"stripegw: refusing to refund without an idempotency key")
	}
	if in.AmountMinor <= 0 {
		return billing.ProviderRefundResult{}, errors.New(
			"stripegw: a refund amount must be positive and explicit; an implicit refund would " +
				"return the gross charge including the platform fee")
	}
	charge := strings.TrimSpace(in.ChargeID)
	intent := strings.TrimSpace(in.PaymentIntentID)
	if charge == "" && intent == "" {
		return billing.ProviderRefundResult{}, errors.New(
			"stripegw: a refund needs either a charge or a payment intent to refund")
	}

	params := &stripe.RefundCreateParams{
		Amount: stripe.Int64(in.AmountMinor),
		Metadata: map[string]string{
			billing.RefundOrderMetadataKey: in.RefundOrderID,
			"tokevo_deposit_id":            in.DepositID,
		},
	}
	if charge != "" {
		params.Charge = stripe.String(charge)
	} else {
		params.PaymentIntent = stripe.String(intent)
	}
	if reason := strings.TrimSpace(in.Reason); reason != "" {
		params.Reason = stripe.String(reason)
	}
	params.SetIdempotencyKey(in.IdempotencyKey)

	r, err := g.client.V1Refunds.Create(ctx, params)
	if err == nil {
		if r == nil || r.ID == "" {
			return billing.ProviderRefundResult{}, errors.New("stripegw: refund create returned no id")
		}
		out := g.refundResultOf(r)
		out.Source = "refund:create"
		return out, nil
	}

	var serr *stripe.Error
	if errors.As(err, &serr) && serr.Code == stripe.ErrorCodeChargeAlreadyRefunded {
		return billing.ProviderRefundResult{
			Refund:          billing.ProviderRefund{Provider: billing.ProviderStripe},
			AlreadyRefunded: true,
			ChargeID:        charge,
			IntentID:        intent,
			Livemode:        g.Livemode(),
			Source:          "refund:already_refunded",
		}, nil
	}
	return billing.ProviderRefundResult{}, providerError("create refund", err)
}

func (g *Gateway) refundResultOf(r *stripe.Refund) billing.ProviderRefundResult {
	out := billing.ProviderRefundResult{
		Refund:   refundToDomain(r),
		Livemode: g.Livemode(),
	}
	if r == nil {
		return out
	}
	if r.Charge != nil {
		out.ChargeID = r.Charge.ID
		if r.Charge.Created != 0 {
			out.Livemode = r.Charge.Livemode
		}
	}
	if r.PaymentIntent != nil {
		out.IntentID = r.PaymentIntent.ID
	}
	return out
}

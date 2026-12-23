package stripegw

import (
	"context"
	"errors"
	"strings"
	"time"

	stripe "github.com/stripe/stripe-go/v84"

	"tokevo/billing/internal/domain/billing"
)

func DisputeStatusToState(status string) billing.DisputeState {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case string(stripe.DisputeStatusWarningNeedsResponse), string(stripe.DisputeStatusWarningUnderReview):
		return billing.DisputeWarning
	case string(stripe.DisputeStatusWarningClosed):
		return billing.DisputeWarningClosed
	case string(stripe.DisputeStatusNeedsResponse):
		return billing.DisputeNeedsResponse
	case string(stripe.DisputeStatusUnderReview):
		return billing.DisputeUnderReview
	case string(stripe.DisputeStatusWon):
		return billing.DisputeWon
	case string(stripe.DisputeStatusLost):
		return billing.DisputeLost
	case string(stripe.DisputeStatusPrevented):
		return billing.DisputePrevented
	}
	return ""
}

func (g *Gateway) ReadDispute(ctx context.Context, disputeID string) (billing.ProviderDisputeFacts, error) {
	if strings.TrimSpace(disputeID) == "" {
		return billing.ProviderDisputeFacts{}, errors.New("stripegw: a dispute id is required")
	}
	d, err := g.client.V1Disputes.Retrieve(ctx, disputeID, &stripe.DisputeRetrieveParams{
		Expand: []*string{stripe.String("charge"), stripe.String("payment_intent")},
	})
	if err != nil {
		return billing.ProviderDisputeFacts{}, providerError("retrieve dispute", err)
	}
	facts := factsFromDispute(d)
	facts.Source = "reconcile:dispute.retrieve"
	return facts, nil
}

func (g *Gateway) ListChargeDisputes(ctx context.Context, chargeID string) (billing.ProviderDisputeListing, error) {
	if strings.TrimSpace(chargeID) == "" {
		return billing.ProviderDisputeListing{}, errors.New("stripegw: a charge id is required")
	}
	var out []billing.ProviderDisputeFacts
	for d, err := range g.client.V1Disputes.List(ctx, &stripe.DisputeListParams{
		Charge: stripe.String(chargeID),
		Expand: []*string{stripe.String("data.charge")},
	}) {
		if err != nil {
			return billing.ProviderDisputeListing{}, providerError("list charge disputes", err)
		}
		facts := factsFromDispute(d)
		facts.Source = "reconcile:dispute.list"
		out = append(out, facts)
	}
	return billing.ProviderDisputeListing{Disputes: out, Complete: true}, nil
}

func (g *Gateway) ReadRefund(ctx context.Context, refundID string) (billing.ProviderRefundFacts, error) {
	if strings.TrimSpace(refundID) == "" {
		return billing.ProviderRefundFacts{}, errors.New("stripegw: a refund id is required")
	}
	r, err := g.client.V1Refunds.Retrieve(ctx, refundID, &stripe.RefundRetrieveParams{})
	if err != nil {
		return billing.ProviderRefundFacts{}, providerError("read refund", err)
	}
	out := billing.ProviderRefundFacts{
		Provider: billing.ProviderStripe,
		Refund:   refundToDomain(r),
		Source:   "reconcile:refund.retrieve",
		Livemode: g.Livemode(),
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
	return out, nil
}

func (g *Gateway) ReadCharge(ctx context.Context, chargeID string) (billing.ProviderChargeFacts, error) {
	if strings.TrimSpace(chargeID) == "" {
		return billing.ProviderChargeFacts{}, errors.New("stripegw: a charge id is required")
	}
	ch, err := g.client.V1Charges.Retrieve(ctx, chargeID, &stripe.ChargeRetrieveParams{
		Expand: []*string{
			stripe.String("balance_transaction"),
			stripe.String("payment_intent"),
			stripe.String("customer"),
		},
	})
	if err != nil {
		return billing.ProviderChargeFacts{}, providerError("retrieve charge", err)
	}
	facts := factsFromCharge(ch)
	facts.Source = "reconcile:charge.retrieve"

	facts.Refunds = nil
	facts.RefundsComplete = false
	for r, lerr := range g.client.V1Refunds.List(ctx, &stripe.RefundListParams{
		Charge: stripe.String(chargeID),
	}) {
		if lerr != nil {
			return billing.ProviderChargeFacts{}, providerError("list charge refunds", lerr)
		}
		facts.Refunds = append(facts.Refunds, refundToDomain(r))
	}
	facts.RefundsComplete = true
	return facts, nil
}

func factsFromDispute(d *stripe.Dispute) billing.ProviderDisputeFacts {
	if d == nil {
		return billing.ProviderDisputeFacts{}
	}
	f := billing.ProviderDisputeFacts{
		Provider:    billing.ProviderStripe,
		DisputeID:   d.ID,
		Status:      string(d.Status),
		State:       DisputeStatusToState(string(d.Status)),
		Reason:      string(d.Reason),
		AmountMinor: d.Amount,
		Currency:    strings.ToUpper(string(d.Currency)),
		Livemode:    d.Livemode,
	}
	if d.Created != 0 {
		f.OpenedAt = time.Unix(d.Created, 0).UTC()
	}
	if d.EvidenceDetails != nil && d.EvidenceDetails.DueBy != 0 {
		due := time.Unix(d.EvidenceDetails.DueBy, 0).UTC()
		f.EvidenceDue = &due
	}
	if d.PaymentIntent != nil {
		f.IntentID = d.PaymentIntent.ID
	}
	if ch := d.Charge; ch != nil {
		f.ChargeID = ch.ID
		f.DepositID = ch.Metadata["tokevo_deposit_id"]
		f.SubjectID = ch.Metadata["tokevo_billing_subject_id"]
		f.Binding = ch.Metadata[billing.BindingMetadataKey]
		if f.IntentID == "" && ch.PaymentIntent != nil {
			f.IntentID = ch.PaymentIntent.ID
		}
	}
	return f
}

func factsFromCharge(ch *stripe.Charge) billing.ProviderChargeFacts {
	if ch == nil {
		return billing.ProviderChargeFacts{}
	}
	f := billing.ProviderChargeFacts{
		Provider:            billing.ProviderStripe,
		ChargeID:            ch.ID,
		AmountMinor:         ch.Amount,
		AmountRefundedMinor: ch.AmountRefunded,
		Refunded:            ch.Refunded,
		Disputed:            ch.Disputed,
		Currency:            strings.ToUpper(string(ch.Currency)),
		Livemode:            ch.Livemode,
		DepositID:           ch.Metadata["tokevo_deposit_id"],
		SubjectID:           ch.Metadata["tokevo_billing_subject_id"],
		Binding:             ch.Metadata[billing.BindingMetadataKey],
		RefundsComplete:     true,
	}
	if ch.PaymentIntent != nil {
		f.IntentID = ch.PaymentIntent.ID
	}
	if ch.Customer != nil {
		f.CustomerID = ch.Customer.ID
	}
	if ch.BalanceTransaction != nil {
		f.BalanceTransactionID = ch.BalanceTransaction.ID
	}
	return f
}

func refundToDomain(r *stripe.Refund) billing.ProviderRefund {
	if r == nil {
		return billing.ProviderRefund{}
	}
	out := billing.ProviderRefund{
		Provider:    billing.ProviderStripe,
		RefundID:    r.ID,
		AmountMinor: r.Amount,
		Currency:    strings.ToUpper(string(r.Currency)),
		Status:      strings.ToLower(string(r.Status)),
		State:       RefundStatusToState(string(r.Status)),
		Reason:      string(r.Reason),
		Metadata:    copyMetadata(r.Metadata),
	}
	if r.Created != 0 {
		out.Created = time.Unix(r.Created, 0).UTC()
	}
	return out
}

func RefundStatusToState(status string) billing.RefundState {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "succeeded":
		return billing.RefundSucceeded
	case "pending", "requires_action":
		return billing.RefundPending
	case "failed":
		return billing.RefundFailed
	case "canceled", "cancelled":
		return billing.RefundCanceled
	}
	return ""
}

func copyMetadata(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

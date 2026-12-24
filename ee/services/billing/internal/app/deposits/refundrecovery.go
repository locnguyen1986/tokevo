package deposits

import (
	"context"
	"net/http"
	"strconv"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

type refundCandidates struct {
	charge      billing.ProviderChargeFacts
	adopt       billing.ProviderRefund
	hasAdopt    bool
	blocking    billing.ProviderRefund
	hasBlocking bool
}

func (s *Service) recoverUnboundOrder(
	ctx context.Context, order billing.RefundOrder, in billing.RefundPaymentInput, source string,
) (billing.RefundOrder, bool, error) {
	found, err := s.candidatesOnCharge(ctx, order, in)
	if err != nil {
		return order, false, err
	}
	if found.hasAdopt {
		s.metrics.Refunds.WithLabelValues("recovered_lost_response").Inc()
		log.Warn().
			Str("refund_order_id", order.RefundOrderID).
			Str("provider_refund_id", found.adopt.RefundID).
			Str("provider_status", found.adopt.Status).
			Str("source", source).
			Msg("a refund whose response we lost was found at the provider and adopted")
		return s.bindAndApply(ctx, order, in, found, source)
	}
	if found.hasBlocking {
		s.metrics.Refunds.WithLabelValues("awaiting_provider_refund").Inc()
		return order, false, refundAwaitsProviderRefund(order, found.blocking)
	}
	if found.charge.AmountRefundedMinor == 0 {
		stamped, merr := s.refunds.MarkRefundRequested(ctx, billing.RefundOrderStepCommand{
			RefundOrderID: order.RefundOrderID, Now: s.now(),
		})
		if merr != nil {
			return order, false, merr
		}
		s.metrics.Refunds.WithLabelValues("redriven").Inc()
		return s.askProvider(ctx, stamped, in, source)
	}
	failed, ferr := s.failRefundOrder(ctx, order,
		"charge "+in.ChargeID+" reports "+strconv.FormatInt(found.charge.AmountRefundedMinor, 10)+
			" already refunded and no unclaimed refund object of "+
			strconv.FormatInt(in.AmountMinor, 10)+" matches this order", source)
	if ferr != nil {
		return order, false, ferr
	}
	s.metrics.Refunds.WithLabelValues("superseded_by_other_refund").Inc()
	return failed, false, nil
}

func (s *Service) convergeOnExistingRefund(
	ctx context.Context, order billing.RefundOrder, in billing.RefundPaymentInput,
	source, why string,
) (billing.RefundOrder, bool, error) {
	found, err := s.candidatesOnCharge(ctx, order, in)
	if err != nil {
		return order, false, err
	}
	if found.hasAdopt {
		s.metrics.Refunds.WithLabelValues("converged_already_refunded").Inc()
		log.Warn().
			Str("refund_order_id", order.RefundOrderID).
			Str("provider_refund_id", found.adopt.RefundID).
			Str("provider_status", found.adopt.Status).
			Str("source", source).
			Msg(why + "; converged on the existing refund object")
		return s.bindAndApply(ctx, order, in, found, source)
	}
	if found.hasBlocking {
		s.metrics.Refunds.WithLabelValues("awaiting_provider_refund").Inc()
		return order, false, refundAwaitsProviderRefund(order, found.blocking)
	}
	failed, ferr := s.failRefundOrder(ctx, order,
		why+", and no unclaimed refund object of "+strconv.FormatInt(in.AmountMinor, 10)+
			" matches this order (the charge reports "+
			strconv.FormatInt(found.charge.AmountRefundedMinor, 10)+" refunded)", source)
	if ferr != nil {
		return order, false, ferr
	}
	s.metrics.Refunds.WithLabelValues("superseded_by_other_refund").Inc()
	return failed, false, nil
}

func (s *Service) bindAndApply(
	ctx context.Context, order billing.RefundOrder, in billing.RefundPaymentInput,
	found refundCandidates, source string,
) (billing.RefundOrder, bool, error) {
	provider, perr := s.providerNamed(order.Provider)
	if perr != nil {
		return order, false, perr
	}
	if err := providerIdentity(provider, &found.adopt.Provider, "a refund"); err != nil {
		return order, false, err
	}
	if verr := verifyRefundAnswer(order, in, billing.ProviderRefundResult{
		Refund:   found.adopt,
		ChargeID: found.charge.ChargeID,
		IntentID: found.charge.IntentID,
		Livemode: found.charge.Livemode,
	}, provider.Livemode()); verr != nil {
		return order, false, verr
	}
	bound, berr := s.refunds.BindProviderRefund(ctx, billing.BindProviderRefundCommand{
		RefundOrderID:    order.RefundOrderID,
		ProviderRefundID: found.adopt.Key(),
		Status:           found.adopt.Status,
		State:            found.adopt.State,
		Now:              s.now(),
	})
	if berr != nil {
		return order, false, berr
	}
	return s.applyRefundStatus(ctx, bound, found.adopt, source)
}

func refundAwaitsProviderRefund(order billing.RefundOrder, refund billing.ProviderRefund) error {
	return &billing.ProtocolError{
		Code: billing.CodeRefundOrderAwaitsProviderRefund, Status: http.StatusConflict,
		Message: "refund order " + order.RefundOrderID + " cannot be resolved yet: the charge " +
			"carries refund " + refund.RefundID + " for exactly this order's amount with status " +
			refund.Status + ", which may be this order's own create with a lost response. " +
			"Creating another would refund the customer twice and binding this one would claim a " +
			"refund that may be somebody else's, so the reservation stands until the provider " +
			"settles or fails it",
		Rule: "B4b-redrive", Alert: billingcontract.AlertWarn, Retryable: true,
	}
}

func (s *Service) candidatesOnCharge(
	ctx context.Context, order billing.RefundOrder, in billing.RefundPaymentInput,
) (refundCandidates, error) {
	if in.ChargeID == "" {
		return refundCandidates{}, billing.ErrRefundOrderNeedsOperator(order.RefundOrderID,
			"it names no charge, so the provider cannot be asked whether the refund happened")
	}
	provider, perr := s.providerNamed(order.Provider)
	if perr != nil {
		return refundCandidates{}, perr
	}
	charge, err := provider.ReadCharge(ctx, in.ChargeID)
	if err != nil {
		return refundCandidates{}, err
	}
	if err := providerIdentity(provider, &charge.Provider, "a charge"); err != nil {
		return refundCandidates{}, err
	}
	out := refundCandidates{charge: charge}
	if charge.ChargeID != in.ChargeID {
		return out, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "the provider returned charge " + charge.ChargeID + " for a read of " + in.ChargeID,
			Rule:    "B4b-provenance", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if charge.Livemode != provider.Livemode() {
		return out, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "charge " + charge.ChargeID + " is livemode=" + boolStr(charge.Livemode) +
				" but this process is livemode=" + boolStr(provider.Livemode()),
			Rule: "B4b-band", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if verr := validateRefundSnapshot(charge); verr != nil {
		return out, verr
	}

	orders, oerr := s.refunds.RefundOrdersForDeposit(ctx, order.DepositID)
	if oerr != nil {
		return out, oerr
	}
	claimed := make(map[string]bool, len(orders))
	for _, o := range orders {
		if o.ProviderRefundID != "" {
			claimed[o.ProviderRefundID] = true
		}
	}

	var tagged, mistagged, settled []billing.ProviderRefund
	for _, r := range charge.Refunds {
		if r.Provider == "" {
			r.Provider = charge.Provider
		}
		if r.Provider != charge.Provider {
			return refundCandidates{}, &billing.ProtocolError{
				Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
				Message: "charge " + charge.ChargeID + " lists refund " + r.RefundID + " belonging to provider " + string(r.Provider),
				Rule:    "MP-4", Alert: billingcontract.AlertPage, Terminal: true,
			}
		}
		if r.RefundID == "" || claimed[r.Key()] {
			continue
		}
		if r.NamesRefundOrder(order.RefundOrderID) {
			if r.AmountMinor != in.AmountMinor {
				mistagged = append(mistagged, r)
				continue
			}
			tagged = append(tagged, r)
			continue
		}
		if r.AmountMinor != in.AmountMinor {
			continue
		}
		switch {
		case r.SucceededStatus():
			settled = append(settled, r)
		case !r.TerminalStatus():
			out.blocking, out.hasBlocking = r, true
		}
	}
	if len(mistagged) > 0 {
		return out, billing.ErrRefundOrderNeedsOperator(order.RefundOrderID,
			"the charge carries refund "+mistagged[0].RefundID+" tagged with this order for "+
				strconv.FormatInt(mistagged[0].AmountMinor, 10)+" while the order reserved "+
				strconv.FormatInt(in.AmountMinor, 10)+
				"; a refund the provider made from our own request disagrees with it about the "+
				"money, and neither settling it nor creating another is safe on a guess")
	}
	switch {
	case len(tagged) == 1:
		out.adopt, out.hasAdopt = tagged[0], true
	case len(tagged) > 1:
		return out, billing.ErrRefundOrderNeedsOperator(order.RefundOrderID,
			"the charge carries "+strconv.Itoa(len(tagged))+" refund objects tagged with this "+
				"order, so more of the customer's money has gone back than this order can account for")
	case len(settled) == 1:
		out.adopt, out.hasAdopt = settled[0], true
		out.hasBlocking = false
	case len(settled) > 1:
		out.hasBlocking = false
	}
	return out, nil
}

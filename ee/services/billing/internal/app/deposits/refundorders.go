package deposits

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func refundPortMissing(depositID string) error {
	return &billing.ProtocolError{
		Code: billing.CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
		Message: "refunding deposit " + depositID + " needs the refund-order port, which this " +
			"store does not implement",
		Rule: "B4b-wiring", Alert: billingcontract.AlertPage, Retryable: true,
	}
}

type RefundDepositRequest struct {
	DepositID       string
	Actor           string
	OnBehalfOf      string
	Reason          string
	RequestedAmount string
}

type RefundOutcome struct {
	Order   billing.RefundOrder
	Created bool
	Settled bool
}

func (s *Service) RefundDeposit(ctx context.Context, req RefundDepositRequest) (RefundOutcome, error) {
	if s.refunds == nil {
		return RefundOutcome{}, refundPortMissing(req.DepositID)
	}
	if strings.TrimSpace(req.Actor) == "" || strings.TrimSpace(req.Reason) == "" {
		return RefundOutcome{}, billing.ErrInvalidRequest(
			"actor and reason are required: a refund is a discretionary movement of a customer's " +
				"money and an unattributed one is indistinguishable from a bug")
	}
	if aerr := s.auditRefundAttempt(ctx, req); aerr != nil {
		return RefundOutcome{}, aerr
	}
	dep, err := s.store.ReadDeposit(ctx, req.DepositID)
	if err != nil {
		return RefundOutcome{}, err
	}

	principal := dep.Quote.PrincipalAmount
	if raw := strings.TrimSpace(req.RequestedAmount); raw != "" {
		asked, perr := money.Parse(raw)
		if perr != nil {
			return RefundOutcome{}, billing.ErrInvalidRequest("amount: " + perr.Error())
		}
		if asked != principal {
			return RefundOutcome{}, billing.ErrRefundPartialUnsupported(asked, principal)
		}
	}

	provider, perr := s.providerFor(dep)
	if perr != nil {
		return RefundOutcome{}, perr
	}
	in := s.refundRequestFor(dep)
	body, merr := json.Marshal(in)
	if merr != nil {
		return RefundOutcome{}, billing.ErrInternal("encode the provider refund request", merr)
	}

	res, err := s.refunds.ReserveRefund(ctx, billing.ReserveRefundCommand{
		RefundOrderID:              in.RefundOrderID,
		DepositID:                  dep.DepositID,
		Actor:                      req.Actor,
		OnBehalfOf:                 req.OnBehalfOf,
		Reason:                     req.Reason,
		RequestedAmount:            principal,
		RequestedAmountMinor:       dep.Quote.PrincipalMinor,
		Currency:                   dep.Quote.Currency,
		ProviderRequest:            body,
		ProviderIdempotencyKeySent: sentKeyFor(provider, in.IdempotencyKey),
		Now:                        s.now(),
	})
	if err != nil {
		s.metrics.Refunds.WithLabelValues("refused").Inc()
		return RefundOutcome{}, err
	}
	out := RefundOutcome{Order: res.Order, Created: res.Created}
	if res.Created {
		s.metrics.Refunds.WithLabelValues("reserved").Inc()
		log.Warn().
			Str("refund_order_id", res.Order.RefundOrderID).
			Str("deposit_id", dep.DepositID).
			Str("billing_subject_id", dep.SubjectID).
			Str("amount", res.Order.Amount.String()).
			Str("actor", req.Actor).
			Str("reason", req.Reason).
			Msg("reserved a credit lot for a customer refund")
	}

	driven, settled, derr := s.driveRefundOrder(ctx, res.Order, "ops:refund")
	out.Order, out.Settled = driven, settled
	if derr != nil {
		return out, derr
	}
	return out, nil
}

func (s *Service) auditRefundAttempt(ctx context.Context, req RefundDepositRequest) error {
	amount := "full_refundable_principal"
	if raw := strings.TrimSpace(req.RequestedAmount); raw != "" {
		amount = raw
	}
	return s.refunds.RecordRefundOpsAction(ctx, billing.RefundOpsAuditCommand{
		Action:     "deposit_refund",
		TargetID:   req.DepositID,
		Actor:      req.Actor,
		OnBehalfOf: req.OnBehalfOf,
		Reason:     req.Reason,
		Detail: map[string]any{
			"deposit_id":       req.DepositID,
			"requested_amount": amount,
			"source":           "ops:refund",
		},
		Now: s.now(),
	})
}

func (s *Service) refundRequestFor(dep billing.Deposit) billing.RefundPaymentInput {
	orderID := uuid.NewString()
	return billing.RefundPaymentInput{
		RefundOrderID:   orderID,
		DepositID:       dep.DepositID,
		ChargeID:        dep.ProviderChargeID,
		PaymentIntentID: dep.ProviderPaymentID,
		AmountMinor:     dep.Quote.PrincipalMinor,
		Currency:        dep.Quote.Currency,
		Reason:          billing.RefundReasonRequestedByCustomer,
		IdempotencyKey:  billing.RefundIdempotencyKey(orderID),
	}
}

func (s *Service) driveRefundOrder(
	ctx context.Context, order billing.RefundOrder, source string,
) (billing.RefundOrder, bool, error) {
	if order.State.Terminal() {
		return order, false, nil
	}
	in, err := persistedRefundInput(order)
	if err != nil {
		return order, false, err
	}
	if order.ProviderRefundID != "" {
		return s.settleFromProviderRefund(ctx, order, in, source)
	}
	if order.State == billing.RefundOrderProviderRequested {
		return s.recoverUnboundOrder(ctx, order, in, source)
	}

	requested, merr := s.refunds.MarkRefundRequested(ctx, billing.RefundOrderStepCommand{
		RefundOrderID: order.RefundOrderID, Now: s.now(),
	})
	if merr != nil {
		return order, false, merr
	}
	return s.askProvider(ctx, requested, in, source)
}

func (s *Service) askProvider(
	ctx context.Context, order billing.RefundOrder, in billing.RefundPaymentInput, source string,
) (billing.RefundOrder, bool, error) {
	provider, perr := s.providerNamed(order.Provider)
	if perr != nil {
		return order, false, perr
	}
	res, err := provider.RefundPayment(ctx, in)
	if err != nil {
		pe := billing.AsProtocolError(err)
		if pe != nil && pe.Terminal {
			cancelled, cerr := s.failRefundOrder(ctx, order,
				"the payment provider refused the refund: "+pe.Message, source)
			if cerr != nil {
				return order, false, cerr
			}
			return cancelled, false, err
		}
		s.metrics.Refunds.WithLabelValues("provider_unavailable").Inc()
		return order, false, err
	}
	if res.AlreadyRefunded {
		return s.convergeOnExistingRefund(ctx, order, in, source,
			"the provider reports this charge as already refunded")
	}
	if err := providerIdentity(provider, &res.Refund.Provider, "a refund"); err != nil {
		return order, false, err
	}
	if verr := verifyRefundAnswer(order, in, res, provider.Livemode()); verr != nil {
		return order, false, verr
	}
	bound, berr := s.refunds.BindProviderRefund(ctx, billing.BindProviderRefundCommand{
		RefundOrderID:    order.RefundOrderID,
		ProviderRefundID: res.Refund.Key(),
		Status:           res.Refund.Status,
		State:            res.Refund.State,
		Now:              s.now(),
	})
	if berr != nil {
		return order, false, berr
	}
	return s.applyRefundStatus(ctx, bound, res.Refund, source)
}

func verifyRefundAnswer(
	order billing.RefundOrder, in billing.RefundPaymentInput,
	res billing.ProviderRefundResult, livemode bool,
) error {
	refuse := func(detail string) error {
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "refund order " + order.RefundOrderID + ": " + detail,
			Rule:    "B4b-verify", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if res.Refund.RefundID == "" {
		return refuse("the provider created a refund with no id, which no ledger effect could be keyed on")
	}
	if res.Refund.AmountMinor != in.AmountMinor {
		return refuse("we asked to refund " + strconv.FormatInt(in.AmountMinor, 10) +
			" and the provider refunded " + strconv.FormatInt(res.Refund.AmountMinor, 10))
	}
	if !strings.EqualFold(res.Refund.Currency, in.Currency) {
		return refuse("we asked to refund " + in.Currency + " and the provider refunded " +
			res.Refund.Currency)
	}
	if in.ChargeID == "" {
		return refuse("the persisted request names no charge, so nothing ties this refund to " +
			"the payment it is supposed to reverse")
	}
	if res.ChargeID == "" {
		return refuse("the provider's answer names no charge, so nothing ties this refund object " +
			"to charge " + in.ChargeID)
	}
	if res.ChargeID != in.ChargeID {
		return refuse("the refund is against charge " + res.ChargeID + ", not " + in.ChargeID)
	}
	if res.Livemode != livemode {
		return refuse("the refund's charge is livemode=" + boolStr(res.Livemode) +
			" but this process is livemode=" + boolStr(livemode))
	}
	return nil
}

func (s *Service) settleFromProviderRefund(
	ctx context.Context, order billing.RefundOrder, in billing.RefundPaymentInput, source string,
) (billing.RefundOrder, bool, error) {
	provider, perr := s.providerNamed(order.Provider)
	if perr != nil {
		return order, false, perr
	}
	_, bareRefundID := billing.SplitProviderKey(order.ProviderRefundID)
	facts, err := provider.ReadRefund(ctx, bareRefundID)
	if err != nil {
		return order, false, err
	}
	if err := providerIdentity(provider, &facts.Refund.Provider, "a refund"); err != nil {
		return order, false, err
	}
	if facts.Refund.Key() != order.ProviderRefundID {
		return order, false, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "a read of refund " + order.ProviderRefundID + " returned refund " +
				facts.Refund.Key(),
			Rule: "B4b-provenance", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if verr := verifyRefundAnswer(order, in, billing.ProviderRefundResult{
		Refund:   facts.Refund,
		ChargeID: facts.ChargeID,
		IntentID: facts.IntentID,
		Livemode: facts.Livemode,
	}, provider.Livemode()); verr != nil {
		return order, false, verr
	}
	rebound, berr := s.refunds.BindProviderRefund(ctx, billing.BindProviderRefundCommand{
		RefundOrderID:    order.RefundOrderID,
		ProviderRefundID: facts.Refund.Key(),
		Status:           facts.Refund.Status,
		State:            facts.Refund.State,
		Now:              s.now(),
	})
	if berr != nil {
		return order, false, berr
	}
	return s.applyRefundStatus(ctx, rebound, facts.Refund, source)
}

func (s *Service) applyRefundStatus(
	ctx context.Context, order billing.RefundOrder, refund billing.ProviderRefund, source string,
) (billing.RefundOrder, bool, error) {
	switch refund.State {
	case billing.RefundSucceeded:
		res, err := s.refunds.SettleRefund(ctx, billing.SettleRefundCommand{
			RefundOrderID:    order.RefundOrderID,
			ProviderRefundID: refund.Key(),
			ProviderStatus:   refund.Status,
			ProviderState:    refund.State,
			Audit:            s.machineRefundAudit(order, source, auditRefundSweepSettled),
			Now:              s.now(),
		})
		if err != nil {
			return order, false, err
		}
		if res.Applied {
			s.metrics.Refunds.WithLabelValues("settled").Inc()
			log.Warn().
				Str("refund_order_id", res.Order.RefundOrderID).
				Str("deposit_id", res.Order.DepositID).
				Str("billing_subject_id", res.Order.SubjectID).
				Str("provider_refund_id", refund.RefundID).
				Str("amount", res.Order.Amount.String()).
				Str("actor", res.Order.Actor).
				Str("source", source).
				Msg("refunded a customer's unused credit and consumed the lot")
		} else {
			s.metrics.Refunds.WithLabelValues("settle_replayed").Inc()
		}
		return res.Order, res.Applied, nil

	case billing.RefundPending:
		s.metrics.Refunds.WithLabelValues("provider_pending").Inc()
		log.Info().
			Str("refund_order_id", order.RefundOrderID).
			Str("provider_refund_id", refund.RefundID).
			Str("provider_status", refund.Status).
			Msg("a refund is with the provider and has not settled; the lot stays reserved")
		return order, false, nil

	case billing.RefundFailed, billing.RefundCanceled:
		cancelled, err := s.failRefundOrder(ctx, order,
			"the provider reports refund "+refund.RefundID+" as "+refund.Status, source)
		if err != nil {
			return order, false, err
		}
		return cancelled, false, nil
	}
	return order, false, &billing.ProtocolError{
		Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
		Message: "the provider reports refund " + refund.RefundID + " with status " + refund.Status +
			", which this binary does not know how to interpret; neither settling nor releasing " +
			"the reservation is safe on a guess",
		Rule: "B4b-status", Alert: billingcontract.AlertPage, Terminal: true,
	}
}

func (s *Service) failRefundOrder(
	ctx context.Context, order billing.RefundOrder, reason, source string,
) (billing.RefundOrder, error) {
	res, err := s.refunds.CancelRefundReservation(ctx, billing.CancelRefundCommand{
		RefundOrderID: order.RefundOrderID,
		Reason:        reason,
		Audit:         s.machineRefundAudit(order, source, auditRefundSweepFailed),
		Now:           s.now(),
	})
	if err != nil {
		return order, err
	}
	if res.Applied {
		s.metrics.Refunds.WithLabelValues("failed").Inc()
		log.Warn().
			Str("refund_order_id", res.Order.RefundOrderID).
			Str("deposit_id", res.Order.DepositID).
			Str("billing_subject_id", res.Order.SubjectID).
			Str("released", res.Reserved.String()).
			Str("reason", reason).
			Str("source", source).
			Msg("a refund order failed; the reservation is released and the credit is the customer's")
	}
	return res.Order, nil
}

const (
	auditRefundSweepSettled = "refund_sweep_settled"
	auditRefundSweepFailed  = "refund_sweep_failed"
)

func (s *Service) machineRefundAudit(
	order billing.RefundOrder, source, action string,
) *billing.RefundOpsAuditCommand {
	if strings.HasPrefix(source, "ops:") {
		return nil
	}
	outcome := "settled it from the provider's current state"
	if action == auditRefundSweepFailed {
		outcome = "released its reservation because the provider will not settle it"
	}
	return &billing.RefundOpsAuditCommand{
		Action:   action,
		TargetID: order.RefundOrderID,
		Actor:    "system:" + strings.TrimPrefix(source, "webhook:"),
		Reason:   "a machine " + outcome + " (" + source + ")",
		Detail:   map[string]any{"source": source, "deposit_id": order.DepositID},
		Now:      s.now(),
	}
}

func persistedRefundInput(order billing.RefundOrder) (billing.RefundPaymentInput, error) {
	return billing.DecodeRefundRequest(order.ProviderRequest, billing.RefundRequestBinding{
		RefundOrderID:  order.RefundOrderID,
		DepositID:      order.DepositID,
		AmountMinor:    order.AmountMinor,
		Currency:       order.Currency,
		Reason:         billing.RefundReasonRequestedByCustomer,
		IdempotencyKey: order.ProviderIdempotencyKey,
	})
}

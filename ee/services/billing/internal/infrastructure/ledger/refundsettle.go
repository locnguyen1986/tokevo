package ledger

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func (s *Store) SettleRefund(
	ctx context.Context, cmd billing.SettleRefundCommand,
) (billing.RefundOrderResult, error) {
	head, err := s.ReadRefundOrder(ctx, cmd.RefundOrderID)
	if err != nil {
		return billing.RefundOrderResult{}, err
	}
	if strings.TrimSpace(cmd.ProviderRefundID) == "" {
		return billing.RefundOrderResult{}, billing.ErrInvalidRequest(
			"settling a refund needs the provider refund object's id: the ledger effect carries it " +
				"and B4a reads it to decide the refund was ours")
	}
	state := cmd.ProviderState
	if state == "" {
		if head.Provider != billing.ProviderStripe {
			return billing.RefundOrderResult{}, billing.ErrConflict(billing.CodeRefundOrderConflict,
				"refund order "+cmd.RefundOrderID+" at provider "+string(head.Provider)+
					" cannot be settled from an unmapped provider status "+strconv.Quote(cmd.ProviderStatus),
				"B4b-settle", billingcontract.AlertPage)
		}
		state = stripeRefundState(cmd.ProviderStatus)
	}
	if state != billing.RefundSucceeded {
		return billing.RefundOrderResult{}, billing.ErrConflict(billing.CodeRefundOrderConflict,
			"refund order "+cmd.RefundOrderID+" cannot be settled on provider status "+
				strconv.Quote(cmd.ProviderStatus)+" (mapped state "+strconv.Quote(string(state))+
				"): only a succeeded refund has moved money, and a refund_debit for a "+
				"refund still in flight cannot be taken back if it fails",
			"B4b-settle", billingcontract.AlertPage)
	}

	var out billing.RefundOrderResult
	wallet, err := s.withWallet(ctx, head.SubjectID, func(ctx context.Context, t *txn) error {
		order, found, lerr := t.lockRefundOrder(ctx, cmd.RefundOrderID)
		if lerr != nil {
			return lerr
		}
		if !found {
			return billing.ErrRefundOrderNotFound(cmd.RefundOrderID)
		}
		if order.ProviderRefundID != "" && order.ProviderRefundID != cmd.ProviderRefundID {
			return billing.ErrConflict(billing.CodeRefundOrderConflict,
				"refund order "+order.RefundOrderID+" owns provider refund "+order.ProviderRefundID+
					" and cannot be settled for "+cmd.ProviderRefundID,
				"B4b-settle", billingcontract.AlertPage)
		}
		if order.State == billing.RefundOrderSucceeded {
			out.Order, out.Reserved = order, 0
			return nil
		}
		if order.State == billing.RefundOrderFailed {
			return billing.ErrConflict(billing.CodeRefundOrderConflict,
				"refund order "+order.RefundOrderID+" failed at "+order.FailedAt.Format(time.RFC3339)+
					" ("+order.FailureReason+") and its reservation was released; a provider refund that "+
					"landed afterwards is reversed as an external refund, never by re-settling this order",
				"B4b-saga", billingcontract.AlertPage)
		}
		if order.State != billing.RefundOrderProviderRequested {
			return billing.ErrConflict(billing.CodeRefundOrderConflict,
				"refund order "+order.RefundOrderID+" is "+string(order.State)+
					" and has not been requested from the provider",
				"B4b-saga", billingcontract.AlertWarn)
		}

		lot, hasLot, gerr := t.lockGrant(ctx, order.GrantID)
		if gerr != nil {
			return gerr
		}
		if !hasLot {
			return billing.ErrInvariant("LG-25",
				"refund order "+order.RefundOrderID+" names lot "+order.GrantID+", which does not exist")
		}
		if verr := verifyRefundStillSettleable(order, lot); verr != nil {
			return verr
		}

		neg, nerr := order.Amount.Neg()
		if nerr != nil {
			return billing.ErrInternal("negate refund amount", nerr)
		}
		eff, eerr := t.appendEffect(ctx, effect{
			Type:   billingcontract.EffectRefundDebit,
			Source: billing.RefundDebitSource(order.RefundOrderID),
			Amount: neg,
			Payload: map[string]any{
				"provider_refund_id": cmd.ProviderRefundID,
				"deposit_id":         order.DepositID,
				"grant_id":           order.GrantID,
				"refund_order_id":    order.RefundOrderID,
				"actor":              order.Actor,
				"reason":             order.Reason,
			},
		})
		if eerr != nil {
			return eerr
		}
		if eff.Duplicate {
			return billing.ErrInvariant("LG-20a",
				"a refund_debit effect already exists for order "+order.RefundOrderID+
					" but the order is "+string(order.State)+"; its balancing lot mutation is unverifiable")
		}
		out.Effect = eff

		if aerr := t.applyAllocation(ctx, "refund", order.RefundOrderID,
			billing.Allocation{GrantID: lot.GrantID, Amount: order.Amount}); aerr != nil {
			return aerr
		}
		if rerr := t.releaseLot(ctx, lot, billing.RefundReservationDone); rerr != nil {
			return rerr
		}
		if uerr := t.addDepositRefunded(ctx, order.DepositID, order.Amount); uerr != nil {
			return uerr
		}

		settled, serr := scanRefundOrder(t.tx.QueryRow(ctx, `
UPDATE refund_orders SET
  state                  = 'SUCCEEDED',
  settled_at             = $2,
  effect_id              = $3::uuid,
  provider_refund_id     = coalesce(provider_refund_id, $4),
  provider_refund_status = coalesce(nullif($5,''), provider_refund_status),
  refund_state           = coalesce(nullif($6,''), refund_state),
  last_attempt_at        = $2
WHERE refund_order_id = $1::uuid AND state = 'PROVIDER_REQUESTED'
RETURNING `+refundOrderColumns,
			order.RefundOrderID, cmd.Now, eff.EffectID, cmd.ProviderRefundID, cmd.ProviderStatus, string(state)))
		if errors.Is(serr, pgx.ErrNoRows) {
			return billing.ErrInvariant("B4b-settle-once",
				"refund order "+order.RefundOrderID+" was settled concurrently; this transaction's "+
					"refund_debit is unaccounted for")
		}
		if serr != nil {
			return translateCommitError(serr)
		}
		out.Order, out.Applied, out.Reserved = settled, true, order.Amount

		if werr := t.wakeDeferredWithdrawals(ctx, order.DepositID); werr != nil {
			return werr
		}
		if cmd.Audit != nil {
			if aerr := t.recordRefundAudit(ctx, *cmd.Audit, settled); aerr != nil {
				return aerr
			}
		}
		return nil
	})
	if err != nil {
		return billing.RefundOrderResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func verifyRefundStillSettleable(order billing.RefundOrder, lot billing.Grant) error {
	if lot.RefundReservation != billing.RefundReservationPending {
		return billing.ErrConflict(billing.CodeRefundOrderConflict,
			"lot "+lot.GrantID+" is no longer holding order "+order.RefundOrderID+
				"'s reservation (it is "+string(lot.RefundReservation)+")",
			"LG-26", billingcontract.AlertPage)
	}
	if lot.Remaining != order.Amount {
		return billing.ErrConflict(billing.CodeRefundOrderConflict,
			"lot "+lot.GrantID+" holds "+lot.Remaining.String()+" but order "+order.RefundOrderID+
				" reserved "+order.Amount.String()+
				"; a truncated refund_debit would fix the wrong figure forever",
			"LG-26", billingcontract.AlertPage)
	}
	if lot.SpendAllocations.IsPositive() {
		return billing.ErrConflict(billing.CodeRefundOrderConflict,
			"lot "+lot.GrantID+" has settled spend of "+lot.SpendAllocations.String()+
				" against it; a refund of its full principal would return money that was consumed",
			"LG-22", billingcontract.AlertPage)
	}
	return nil
}

func (s *Store) CancelRefundReservation(
	ctx context.Context, cmd billing.CancelRefundCommand,
) (billing.RefundOrderResult, error) {
	if strings.TrimSpace(cmd.Reason) == "" {
		return billing.RefundOrderResult{}, billing.ErrInvalidRequest(
			"cancelling a refund reservation needs a reason: it is why the customer still has the credit")
	}
	head, err := s.ReadRefundOrder(ctx, cmd.RefundOrderID)
	if err != nil {
		return billing.RefundOrderResult{}, err
	}

	var out billing.RefundOrderResult
	wallet, err := s.withWallet(ctx, head.SubjectID, func(ctx context.Context, t *txn) error {
		order, found, lerr := t.lockRefundOrder(ctx, cmd.RefundOrderID)
		if lerr != nil {
			return lerr
		}
		if !found {
			return billing.ErrRefundOrderNotFound(cmd.RefundOrderID)
		}
		if order.State == billing.RefundOrderFailed {
			out.Order = order
			return nil
		}
		if order.State == billing.RefundOrderSucceeded {
			return billing.ErrConflict(billing.CodeRefundOrderConflict,
				"refund order "+order.RefundOrderID+" already refunded "+order.Amount.String()+
					" through provider refund "+order.ProviderRefundID+" and cannot be cancelled",
				"B4b-saga", billingcontract.AlertPage)
		}

		lot, hasLot, gerr := t.lockGrant(ctx, order.GrantID)
		if gerr != nil {
			return gerr
		}
		if !hasLot {
			return billing.ErrInvariant("LG-25",
				"refund order "+order.RefundOrderID+" names lot "+order.GrantID+", which does not exist")
		}
		if lot.RefundReservation == billing.RefundReservationPending {
			if rerr := t.releaseLot(ctx, lot, billing.RefundReservationNone); rerr != nil {
				return rerr
			}
			out.Reserved = lot.Remaining
		}

		failed, ferr := scanRefundOrder(t.tx.QueryRow(ctx, `
UPDATE refund_orders SET
  state           = 'FAILED',
  failed_at       = $2,
  failure_reason  = $3,
  last_attempt_at = $2
WHERE refund_order_id = $1::uuid AND state IN ('PENDING','PROVIDER_REQUESTED')
RETURNING `+refundOrderColumns, order.RefundOrderID, cmd.Now, cmd.Reason))
		if errors.Is(ferr, pgx.ErrNoRows) {
			return billing.ErrInvariant("B4b-cancel-once",
				"refund order "+order.RefundOrderID+" left its in-flight state under this transaction")
		}
		if ferr != nil {
			return translateCommitError(ferr)
		}
		out.Order, out.Applied = failed, true

		if werr := t.wakeDeferredWithdrawals(ctx, order.DepositID); werr != nil {
			return werr
		}
		if cmd.Audit != nil {
			if aerr := t.recordRefundAudit(ctx, *cmd.Audit, failed); aerr != nil {
				return aerr
			}
		}
		return nil
	})
	if err != nil {
		return billing.RefundOrderResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

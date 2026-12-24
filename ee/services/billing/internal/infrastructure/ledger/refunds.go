package ledger

import (
	"github.com/google/uuid"

	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

const refundOrderColumns = `refund_order_id::text, deposit_id::text, wallet_id::text, org_public_id,
	grant_id::text, state, state_at, amount::text, amount_minor, currency,
	provider_idempotency_key, provider_request,
	coalesce(provider_refund_id,''), coalesce(provider_refund_status,''),
	requested_at, last_attempt_at, attempts,
	settled_at, coalesce(effect_id::text,''), failed_at, coalesce(failure_reason,''),
	actor, reason, coalesce(on_behalf_of,''), created_at, updated_at,
	provider, coalesce(refund_state,''), coalesce(provider_idempotency_key_sent,'')`

func scanRefundOrder(row pgx.Row) (billing.RefundOrder, error) {
	var (
		o                   billing.RefundOrder
		state, provider     string
		amount, refundState string
		req                 []byte
	)
	if err := row.Scan(
		&o.RefundOrderID, &o.DepositID, &o.WalletID, &o.SubjectID,
		&o.GrantID, &state, &o.StateAt, &amount, &o.AmountMinor, &o.Currency,
		&o.ProviderIdempotencyKey, &req,
		&o.ProviderRefundID, &o.ProviderRefundStatus,
		&o.RequestedAt, &o.LastAttemptAt, &o.Attempts,
		&o.SettledAt, &o.EffectID, &o.FailedAt, &o.FailureReason,
		&o.Actor, &o.Reason, &o.OnBehalfOf, &o.CreatedAt, &o.UpdatedAt,
		&provider, &refundState, &o.ProviderIdempotencyKeySent,
	); err != nil {
		return billing.RefundOrder{}, err
	}
	pname, ok := billing.ParseProviderName(provider)
	if !ok {
		return billing.RefundOrder{}, billing.ErrInternal(
			"refund order "+o.RefundOrderID+" carries unknown provider "+provider, nil)
	}
	o.Provider = pname
	o.ProviderRefundState = billing.RefundState(refundState)
	o.State = billing.RefundOrderState(state)
	if !o.State.Valid() {
		return billing.RefundOrder{}, billing.ErrInternal(
			"refund order "+o.RefundOrderID+" carries unknown state "+state, nil)
	}
	v, err := money.Parse(amount)
	if err != nil {
		return billing.RefundOrder{}, billing.ErrInternal(
			"refund order "+o.RefundOrderID+".amount = "+amount+" is not an exact decimal", err)
	}
	o.Amount = v
	o.ProviderRequest = json.RawMessage(req)
	return o, nil
}

func (s *Store) ReserveRefund(
	ctx context.Context, cmd billing.ReserveRefundCommand,
) (billing.RefundOrderResult, error) {
	if err := validateReserveRefund(cmd); err != nil {
		return billing.RefundOrderResult{}, err
	}
	head, err := s.ReadDeposit(ctx, cmd.DepositID)
	if err != nil {
		return billing.RefundOrderResult{}, err
	}

	var out billing.RefundOrderResult
	wallet, err := s.withWallet(ctx, head.SubjectID, func(ctx context.Context, t *txn) error {
		dep, derr := t.lockDeposit(ctx, cmd.DepositID)
		if derr != nil {
			return derr
		}
		existing, found, lerr := t.lockActiveRefundOrder(ctx, cmd.DepositID)
		if lerr != nil {
			return lerr
		}
		if found {
			out.Order, out.Reserved = existing, existing.Amount
			if !existing.State.HoldsReservation() {
				out.Reserved = 0
			}
			return nil
		}

		lot, hasLot, gerr := t.lockDepositPurchasedLot(ctx, cmd.DepositID)
		if gerr != nil {
			return gerr
		}
		if !hasLot {
			conditions := billing.CheckRefundWalletConditions(
				t.wallet.Frozen(), t.wallet.OutstandingDebt, dep.DebtRepaidAmount)
			conditions = append(conditions, billing.CheckRefundDepositConditions(
				dep, cmd.RequestedAmount, cmd.RequestedAmountMinor)...)
			return billing.ErrRefundNotEligible(cmd.DepositID,
				append(conditions, billing.RefundB4bGrantBelongsDeposit))
		}
		holds, herr := t.activeHolds(ctx)
		if herr != nil {
			return herr
		}
		var reserved money.Amount
		if lot.RefundReservation == billing.RefundReservationPending {
			reserved = lot.Remaining
		}
		if conditions := billing.CheckRefundAdmission(billing.RefundAdmission{
			Deposit:                  dep,
			Lot:                      lot,
			ActiveAuthorizationHolds: holds[lot.GrantID],
			ActiveRefundReservations: reserved,
			RequestedAmount:          cmd.RequestedAmount,
			RequestedAmountMinor:     cmd.RequestedAmountMinor,
			WalletFrozen:             t.wallet.Frozen(),
			OutstandingDebt:          t.wallet.OutstandingDebt,
			Now:                      t.now,
		}); len(conditions) > 0 {
			return billing.ErrRefundNotEligible(cmd.DepositID, conditions)
		}

		in, verr := billing.DecodeRefundRequest(cmd.ProviderRequest, billing.RefundRequestBinding{
			RefundOrderID:  cmd.RefundOrderID,
			DepositID:      dep.DepositID,
			AmountMinor:    dep.Quote.PrincipalMinor,
			Currency:       dep.Quote.Currency,
			Reason:         billing.RefundReasonRequestedByCustomer,
			IdempotencyKey: billing.RefundIdempotencyKey(cmd.RefundOrderID),
		})
		if verr != nil {
			return verr
		}
		if aerr := in.AgreesWithDeposit(dep); aerr != nil {
			return aerr
		}
		if !strings.EqualFold(cmd.Currency, dep.Quote.Currency) {
			return billing.ErrInvariant("B4b-request-binding",
				"refund order "+cmd.RefundOrderID+" was requested in "+cmd.Currency+
					" while deposit "+dep.DepositID+" is quoted in "+dep.Quote.Currency)
		}

		if rerr := t.reserveLot(ctx, lot); rerr != nil {
			return rerr
		}
		order, ierr := t.insertRefundOrder(ctx, dep, lot, cmd)
		if ierr != nil {
			return ierr
		}
		out.Order, out.Created, out.Reserved = order, true, lot.Remaining
		return nil
	})
	if err != nil {
		return billing.RefundOrderResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func validateReserveRefund(cmd billing.ReserveRefundCommand) error {
	switch {
	case strings.TrimSpace(cmd.RefundOrderID) == "":
		return billing.ErrInvalidRequest(
			"a refund order needs an id: it is the idempotency key of both the reservation and the provider call")
	case strings.TrimSpace(cmd.DepositID) == "":
		return billing.ErrInvalidRequest("a refund order must name the deposit it refunds")
	case strings.TrimSpace(cmd.Actor) == "" || strings.TrimSpace(cmd.Reason) == "":
		return billing.ErrInvalidRequest(
			"a refund order needs an actor and a reason: a refund is a discretionary movement of a " +
				"customer's money and an unattributed one is indistinguishable from a bug")
	case len(cmd.ProviderRequest) == 0:
		return billing.ErrInvalidRequest(
			"a refund order needs its provider request body: a re-drive must present the " +
				"provider byte-identical parameters under the same idempotency key")
	case !json.Valid(cmd.ProviderRequest):
		return billing.ErrInvalidRequest("a refund order's provider request must be valid JSON")
	case !cmd.RequestedAmount.IsPositive() || cmd.RequestedAmountMinor <= 0:
		return billing.ErrInvalidRequest("a refund amount must be positive")
	case len(cmd.Currency) != 3:
		return billing.ErrInvalidRequest("a refund order needs a three-letter currency")
	}
	return nil
}

func (t *txn) reserveLot(ctx context.Context, lot billing.Grant) error {
	tag, err := t.tx.Exec(ctx, `
UPDATE credit_grants SET refund_reservation_state = 'REFUND_PENDING', updated_at = now()
WHERE grant_id = $1::uuid AND wallet_id = $2::uuid AND refund_reservation_state = 'NONE'`,
		lot.GrantID, t.wallet.WalletID)
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() != 1 {
		return billing.ErrConflict("refund_reservation_conflict",
			"lot "+lot.GrantID+" could not be reserved: its reservation state moved under this transaction",
			"LG-25", billingcontract.AlertWarn)
	}
	var aerr error
	if t.dResRefund, aerr = money.Add(t.dResRefund, lot.Remaining); aerr != nil {
		return billing.ErrInternal("refund reservation delta overflowed", aerr)
	}
	return nil
}

func (t *txn) releaseLot(ctx context.Context, lot billing.Grant, to billing.RefundReservationState) error {
	tag, err := t.tx.Exec(ctx, `
UPDATE credit_grants SET refund_reservation_state = $3, updated_at = now()
WHERE grant_id = $1::uuid AND wallet_id = $2::uuid AND refund_reservation_state = 'REFUND_PENDING'`,
		lot.GrantID, t.wallet.WalletID, string(to))
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() != 1 {
		return billing.ErrInvariant("LG-25",
			"lot "+lot.GrantID+" was not holding a refund reservation when one was released")
	}
	var serr error
	if t.dResRefund, serr = money.Sub(t.dResRefund, lot.Remaining); serr != nil {
		return billing.ErrInternal("refund reservation delta underflowed", serr)
	}
	return nil
}

func (t *txn) insertRefundOrder(
	ctx context.Context, dep billing.Deposit, lot billing.Grant, cmd billing.ReserveRefundCommand,
) (billing.RefundOrder, error) {
	o, err := scanRefundOrder(t.tx.QueryRow(ctx, `
INSERT INTO refund_orders
  (refund_order_id, deposit_id, wallet_id, org_public_id, grant_id,
   state, state_at, amount, amount_minor, currency,
   provider_idempotency_key, provider_request, actor, reason, on_behalf_of,
   provider, provider_idempotency_key_sent)
VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5::uuid,
        'PENDING', $6, $7::numeric, $8, $9, $10, $11, $12, $13, $14, $15, nullif($16,''))
RETURNING `+refundOrderColumns,
		cmd.RefundOrderID, dep.DepositID, t.wallet.WalletID, t.wallet.OrgPublicID, lot.GrantID,
		t.now, lot.Remaining.String(), cmd.RequestedAmountMinor, strings.ToUpper(dep.Quote.Currency),
		billing.RefundIdempotencyKey(cmd.RefundOrderID), cmd.ProviderRequest,
		cmd.Actor, cmd.Reason, nullIfEmpty(strings.TrimSpace(cmd.OnBehalfOf)),
		string(dep.Provider), cmd.ProviderIdempotencyKeySent))
	if err != nil {
		return billing.RefundOrder{}, translateCommitError(err)
	}
	return o, nil
}

func (s *Store) MarkRefundRequested(
	ctx context.Context, cmd billing.RefundOrderStepCommand,
) (billing.RefundOrder, error) {
	return s.stepRefundOrder(ctx, cmd.RefundOrderID, func(ctx context.Context, t *txn, o billing.RefundOrder) (billing.RefundOrder, error) {
		if o.State == billing.RefundOrderProviderRequested {
			return t.stampRefundAttempt(ctx, o)
		}
		if o.State != billing.RefundOrderPending {
			return billing.RefundOrder{}, billing.ErrConflict(billing.CodeRefundOrderConflict,
				"refund order "+o.RefundOrderID+" is "+string(o.State)+
					" and cannot be moved to PROVIDER_REQUESTED",
				"B4b-saga", billingcontract.AlertWarn)
		}
		out, err := scanRefundOrder(t.tx.QueryRow(ctx, `
UPDATE refund_orders SET
  state           = 'PROVIDER_REQUESTED',
  requested_at    = coalesce(requested_at, $2),
  last_attempt_at = $2,
  attempts        = attempts + 1
WHERE refund_order_id = $1::uuid AND state = 'PENDING'
RETURNING `+refundOrderColumns, o.RefundOrderID, cmd.Now))
		if errors.Is(err, pgx.ErrNoRows) {
			return billing.RefundOrder{}, billing.ErrConflict(billing.CodeRefundOrderConflict,
				"refund order "+o.RefundOrderID+" left PENDING under this transaction",
				"B4b-saga", billingcontract.AlertWarn)
		}
		if err != nil {
			return billing.RefundOrder{}, translateCommitError(err)
		}
		return out, nil
	})
}

func (s *Store) BindProviderRefund(
	ctx context.Context, cmd billing.BindProviderRefundCommand,
) (billing.RefundOrder, error) {
	if strings.TrimSpace(cmd.ProviderRefundID) == "" {
		return billing.RefundOrder{}, billing.ErrInvalidRequest(
			"binding a provider refund needs the refund object's id: it is what B4a reads to " +
				"decide the refund was ours")
	}
	return s.stepRefundOrder(ctx, cmd.RefundOrderID, func(ctx context.Context, t *txn, o billing.RefundOrder) (billing.RefundOrder, error) {
		if o.ProviderRefundID != "" && o.ProviderRefundID != cmd.ProviderRefundID {
			return billing.RefundOrder{}, billing.ErrConflict(billing.CodeRefundOrderConflict,
				"refund order "+o.RefundOrderID+" is bound to provider refund "+o.ProviderRefundID+
					", now asserting "+cmd.ProviderRefundID+
					"; two refund objects under one order is two movements of money under one key",
				"B4b-bind", billingcontract.AlertPage)
		}
		if o.State.Terminal() {
			return o, nil
		}
		out, err := scanRefundOrder(t.tx.QueryRow(ctx, `
UPDATE refund_orders SET
  provider_refund_id     = coalesce(provider_refund_id, $2),
  provider_refund_status = $3,
  -- The MAPPED state beside the raw word (MP-7). NULL when the adapter mapped
  -- nothing, which every reader treats as in flight; the table's trigger fills
  -- it for a Stripe row written by a binary that maps nothing.
  refund_state           = nullif($5,''),
  last_attempt_at        = $4
WHERE refund_order_id = $1::uuid
RETURNING `+refundOrderColumns,
			o.RefundOrderID, cmd.ProviderRefundID, nullIfEmpty(cmd.Status), cmd.Now, string(cmd.State)))
		if err != nil {
			return billing.RefundOrder{}, translateCommitError(err)
		}
		return out, nil
	})
}

func (s *Store) stepRefundOrder(
	ctx context.Context, refundOrderID string,
	fn func(context.Context, *txn, billing.RefundOrder) (billing.RefundOrder, error),
) (billing.RefundOrder, error) {
	head, err := s.ReadRefundOrder(ctx, refundOrderID)
	if err != nil {
		return billing.RefundOrder{}, err
	}
	var out billing.RefundOrder
	if _, err := s.withWallet(ctx, head.SubjectID, func(ctx context.Context, t *txn) error {
		locked, found, lerr := t.lockRefundOrder(ctx, refundOrderID)
		if lerr != nil {
			return lerr
		}
		if !found {
			return billing.ErrRefundOrderNotFound(refundOrderID)
		}
		out, lerr = fn(ctx, t, locked)
		return lerr
	}); err != nil {
		return billing.RefundOrder{}, err
	}
	return out, nil
}

func (t *txn) stampRefundAttempt(ctx context.Context, o billing.RefundOrder) (billing.RefundOrder, error) {
	out, err := scanRefundOrder(t.tx.QueryRow(ctx, `
UPDATE refund_orders SET last_attempt_at = $2, attempts = attempts + 1
WHERE refund_order_id = $1::uuid
RETURNING `+refundOrderColumns, o.RefundOrderID, t.now))
	if err != nil {
		return billing.RefundOrder{}, translateCommitError(err)
	}
	return out, nil
}

func (t *txn) lockRefundOrder(ctx context.Context, refundOrderID string) (billing.RefundOrder, bool, error) {
	o, err := scanRefundOrder(t.tx.QueryRow(ctx,
		`SELECT `+refundOrderColumns+` FROM refund_orders WHERE refund_order_id = $1::uuid FOR UPDATE`,
		refundOrderID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.RefundOrder{}, false, nil
	}
	if err != nil {
		if pe := billing.AsProtocolError(err); pe != nil && pe.Code == billing.CodeInternal {
			return billing.RefundOrder{}, false, err
		}
		return billing.RefundOrder{}, false, billing.ErrInternal("lock refund order", err)
	}
	if o.WalletID != t.wallet.WalletID {
		return billing.RefundOrder{}, false, billing.ErrInvariant("BS-8",
			"refund order "+o.RefundOrderID+" names a different wallet than the locked one")
	}
	return o, true, nil
}

func (t *txn) lockActiveRefundOrder(ctx context.Context, depositID string) (billing.RefundOrder, bool, error) {
	o, err := scanRefundOrder(t.tx.QueryRow(ctx,
		`SELECT `+refundOrderColumns+` FROM refund_orders
		 WHERE deposit_id = $1::uuid AND state <> 'FAILED' FOR UPDATE`, depositID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.RefundOrder{}, false, nil
	}
	if err != nil {
		if pe := billing.AsProtocolError(err); pe != nil && pe.Code == billing.CodeInternal {
			return billing.RefundOrder{}, false, err
		}
		return billing.RefundOrder{}, false, billing.ErrInternal("lock the deposit's refund order", err)
	}
	return o, true, nil
}

func (t *txn) lockDepositPurchasedLot(ctx context.Context, depositID string) (billing.Grant, bool, error) {
	g, err := scanGrant(t.tx.QueryRow(ctx,
		`SELECT `+grantColumns+` FROM credit_grants
		 WHERE wallet_id = $1::uuid AND source_key = $2 AND kind = 'purchased' FOR UPDATE`,
		t.wallet.WalletID, depositID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.Grant{}, false, nil
	}
	if err != nil {
		return billing.Grant{}, false, billing.ErrInvariant("LG-I2", err.Error())
	}
	return g, true, nil
}

func (t *txn) lockGrant(ctx context.Context, grantID string) (billing.Grant, bool, error) {
	g, err := scanGrant(t.tx.QueryRow(ctx,
		`SELECT `+grantColumns+` FROM credit_grants
		 WHERE grant_id = $1::uuid AND wallet_id = $2::uuid FOR UPDATE`, grantID, t.wallet.WalletID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.Grant{}, false, nil
	}
	if err != nil {
		return billing.Grant{}, false, billing.ErrInvariant("LG-I2", err.Error())
	}
	return g, true, nil
}

func (t *txn) refundReservationHeld(ctx context.Context, depositID string) (billing.RefundOrder, bool, error) {
	if uuid.Validate(depositID) != nil {
		return billing.RefundOrder{}, false, nil
	}
	o, err := scanRefundOrder(t.tx.QueryRow(ctx,
		`SELECT `+refundOrderColumns+` FROM refund_orders
		 WHERE deposit_id = $1::uuid AND state IN ('PENDING','PROVIDER_REQUESTED')
		 FOR UPDATE`, depositID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.RefundOrder{}, false, nil
	}
	if err != nil {
		if pe := billing.AsProtocolError(err); pe != nil && pe.Code == billing.CodeInternal {
			return billing.RefundOrder{}, false, err
		}
		return billing.RefundOrder{}, false, billing.ErrInternal("read the deposit's refund reservation", err)
	}
	return o, true, nil
}

func stripeRefundState(raw string) billing.RefundState {
	switch strings.ToLower(strings.TrimSpace(raw)) {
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

func (t *txn) refundOrderClaiming(ctx context.Context, providerRefundID string) (billing.RefundOrder, bool, error) {
	if strings.TrimSpace(providerRefundID) == "" {
		return billing.RefundOrder{}, false, nil
	}
	o, err := scanRefundOrder(t.tx.QueryRow(ctx,
		`SELECT `+refundOrderColumns+` FROM refund_orders WHERE provider_refund_id = $1`,
		providerRefundID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.RefundOrder{}, false, nil
	}
	if err != nil {
		if pe := billing.AsProtocolError(err); pe != nil && pe.Code == billing.CodeInternal {
			return billing.RefundOrder{}, false, err
		}
		return billing.RefundOrder{}, false, billing.ErrInternal("read the order claiming a provider refund", err)
	}
	return o, true, nil
}

func (t *txn) recordRefundAudit(
	ctx context.Context, cmd billing.RefundOpsAuditCommand, o billing.RefundOrder,
) error {
	if cmd.Action == "" || cmd.TargetID == "" {
		return billing.ErrInvalidRequest("a refund audit row needs an action and a target")
	}
	if strings.TrimSpace(cmd.Actor) == "" || strings.TrimSpace(cmd.Reason) == "" {
		return billing.ErrInvalidRequest("a refund audit row needs an actor and a reason")
	}
	detail := map[string]any{}
	for k, v := range cmd.Detail {
		detail[k] = v
	}
	detail["refund_order_id"] = o.RefundOrderID
	detail["state"] = string(o.State)
	detail["amount"] = o.Amount.String()
	detail["provider_refund_id"] = o.ProviderRefundID
	detail["failure_reason"] = o.FailureReason
	if _, err := t.tx.Exec(ctx, `
INSERT INTO billing_ops_audit (action, target_id, actor, reason, detail, created_at, on_behalf_of)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		cmd.Action, cmd.TargetID, cmd.Actor, cmd.Reason, mustJSON(detail), t.now,
		nullIfEmpty(strings.TrimSpace(cmd.OnBehalfOf))); err != nil {
		return translateCommitError(err)
	}
	return nil
}

package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func (s *Store) ApplyReversal(ctx context.Context, cmd billing.ReversalCommand) (billing.ReversalResult, error) {
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return billing.ReversalResult{}, err
	}
	var res billing.ReversalResult
	wallet, err := s.withWallet(ctx, cmd.SubjectID, func(ctx context.Context, t *txn) error {
		var err error
		res, err = t.applyReversal(ctx, cmd)
		return err
	})
	if err != nil {
		return billing.ReversalResult{}, err
	}
	res.Wallet = wallet
	return res, nil
}

func (t *txn) applyReversal(ctx context.Context, cmd billing.ReversalCommand) (billing.ReversalResult, error) {
	var res billing.ReversalResult
	if cmd.DisputeID == "" || cmd.DepositID == "" {
		return res, billing.ErrInvalidRequest("a reversal must name both its dispute and the deposit it reverses (LG-12)")
	}
	if !cmd.Amount.IsPositive() {
		return res, billing.ErrInvalidRequest("a reversal amount must be positive")
	}
	if !cmd.Origin.Valid() {
		return res, billing.ErrInvalidRequest(
			"unknown reversal origin " + string(cmd.Origin) + ": the freezing branch is the default, " +
				"so an origin nobody recognises must not fall into it")
	}
	neg, nerr := cmd.Amount.Neg()
	if nerr != nil {
		return res, billing.ErrInternal("negate reversal amount", nerr)
	}
	effRes, eerr := t.appendEffect(ctx, effect{
		Type:    billingcontract.EffectReversal,
		Source:  cmd.DisputeID,
		Amount:  neg,
		Payload: map[string]any{"deposit_id": cmd.DepositID},
	})
	if eerr != nil {
		return res, eerr
	}
	res.EffectID = effRes.EffectID
	if effRes.Duplicate {
		if derr := t.assertObligationIncurredAt(ctx, cmd.DisputeID, cmd.IncurredAt); derr != nil {
			return res, derr
		}
		res.Duplicate = true
		compensated, cerr := t.reversalCompensated(ctx, cmd.DisputeID)
		if cerr != nil {
			return res, cerr
		}
		if compensated {
			return res, nil
		}
		if err := t.freezeForReversal(ctx, cmd, 0); err != nil {
			return res, err
		}
		return res, nil
	}

	if held, ok, herr := t.refundReservationHeld(ctx, cmd.DepositID); herr != nil {
		return res, herr
	} else if ok {
		return res, billing.ErrRefundAwaitsOrder(cmd.DepositID, held)
	}

	lots, lerr := t.loadDepositLots(ctx, cmd.DepositID)
	if lerr != nil {
		return res, lerr
	}
	plan, perr := billing.PlanRevocation(lots, cmd.Amount)
	if perr != nil {
		return res, perr
	}
	for _, alloc := range plan.PerLot {
		if err := t.applyAllocation(ctx, "revocation", cmd.DisputeID, alloc); err != nil {
			return res, err
		}
		var err error
		if res.Revoked, err = money.Add(res.Revoked, alloc.Amount); err != nil {
			return res, billing.ErrInternal("revoked total overflowed", err)
		}
	}
	res.DebtCreated = plan.DebtResidue
	if plan.DebtResidue.IsPositive() {
		if err := t.raiseDebt(ctx, debtRaise{
			DebtSourceID: cmd.DisputeID,
			OriginKind:   "reversal",
			Amount:       plan.DebtResidue,
			SourceID:     cmd.DisputeID,
			IncurredAt:   cmd.IncurredAt,
		}); err != nil {
			return res, err
		}
	}
	if err := t.freezeForReversal(ctx, cmd, t.wallet.Version); err != nil {
		return res, err
	}
	return res, nil
}

func (t *txn) freezeForReversal(
	ctx context.Context, cmd billing.ReversalCommand, overrideFloorVersion int64,
) error {
	if cmd.Origin == billing.ReversalOriginExternalRefund {
		return nil
	}
	_, err := t.acquireFreezeHold(ctx,
		freezeHoldForDispute(t.wallet.OrgPublicID, cmd.DisputeID, overrideFloorVersion, t.now))
	return err
}

func (t *txn) reversalCompensated(ctx context.Context, sourceID string) (bool, error) {
	var exists bool
	if err := t.tx.QueryRow(ctx, `
SELECT EXISTS (
  SELECT 1 FROM ledger_effects
  WHERE effect_type = 'reversal_compensation' AND source_id = $1 AND wallet_id = $2)`,
		sourceID, t.wallet.WalletID).Scan(&exists); err != nil {
		return false, billing.ErrInternal("check whether the reversal was compensated", err)
	}
	return exists, nil
}

func (t *txn) loadDepositLots(ctx context.Context, depositID string) ([]billing.Grant, error) {
	rows, err := t.tx.Query(ctx, `
SELECT `+grantColumns+`
FROM credit_grants
WHERE wallet_id = $1
  AND (source_key = $2
       OR (provenance ->> 'origin' = 'deposit' AND provenance ->> 'deposit_id' = $2))
ORDER BY created_at DESC, grant_id DESC
FOR UPDATE`, t.wallet.WalletID, depositID)
	if err != nil {
		return nil, billing.ErrInternal("load deposit lots", err)
	}
	defer rows.Close()
	var out []billing.Grant
	for rows.Next() {
		g, serr := scanGrant(rows)
		if serr != nil {
			return nil, billing.ErrInvariant("LG-I2", serr.Error())
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

type debtRaise struct {
	DebtSourceID string
	OriginKind   string
	Amount       money.Amount
	SourceID     string
	IncurredAt   time.Time
}

func (t *txn) raiseDebt(ctx context.Context, r debtRaise) error {
	mv := billing.DebtMovement{
		WalletID:     t.wallet.WalletID,
		OrgPublicID:  t.wallet.OrgPublicID,
		DebtSourceID: r.DebtSourceID,
		Kind:         billing.DebtIncrease,
		Amount:       r.Amount,
		SourceID:     r.SourceID,
	}
	if err := mv.Validate(); err != nil {
		return err
	}
	tag, err := t.tx.Exec(ctx, `
INSERT INTO debt_sources (debt_source_id, wallet_id, org_public_id, origin_kind, outstanding, incurred_at)
VALUES ($1, $2, $3, $4, $5::numeric, $6)
ON CONFLICT (debt_source_id) DO UPDATE
SET outstanding = debt_sources.outstanding + $5::numeric, updated_at = now()
WHERE debt_sources.wallet_id = $2`,
		r.DebtSourceID, t.wallet.WalletID, t.wallet.OrgPublicID, r.OriginKind,
		r.Amount.String(), r.IncurredAt)
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() != 1 {
		return billing.ErrConflict("debt_source_foreign_wallet",
			"obligation "+r.DebtSourceID+" already exists on a different wallet",
			"LG-6", billingcontract.AlertPage)
	}
	if _, err := t.tx.Exec(ctx, `
INSERT INTO debt_movements (wallet_id, org_public_id, debt_source_id, kind, amount, source_id)
VALUES ($1, $2, $3, 'increase', $4::numeric, $5)
ON CONFLICT (kind, source_id, debt_source_id) DO NOTHING`,
		t.wallet.WalletID, t.wallet.OrgPublicID, r.DebtSourceID,
		r.Amount.String(), r.SourceID); err != nil {
		return translateCommitError(err)
	}
	if t.dDebt, err = money.Add(t.dDebt, r.Amount); err != nil {
		return billing.ErrInternal("debt delta overflowed", err)
	}
	return nil
}

func (t *txn) assertObligationIncurredAt(ctx context.Context, disputeID string, incurredAt time.Time) error {
	var stored time.Time
	err := t.tx.QueryRow(ctx,
		`SELECT incurred_at FROM debt_sources WHERE debt_source_id = $1 AND wallet_id = $2`,
		disputeID, t.wallet.WalletID).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return billing.ErrInternal("read obligation incurred_at", err)
	}
	if !stored.Equal(incurredAt) {
		return billing.ErrConflict("reversal_semantics_conflict",
			"dispute "+disputeID+" was already applied with incurred_at "+stored.String()+
				", now asserting "+incurredAt.String(),
			"LG-11a", billingcontract.AlertPage)
	}
	return nil
}

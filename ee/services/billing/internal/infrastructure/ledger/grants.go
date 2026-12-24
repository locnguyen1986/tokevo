package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func (s *Store) CreateGrant(ctx context.Context, cmd billing.CreateGrantCommand) (billing.Grant, error) {
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return billing.Grant{}, err
	}
	if cmd.SourceKey == "" {
		return billing.Grant{}, billing.ErrInvalidRequest("a grant needs a source_key: it is the idempotency key of grant creation")
	}
	if !cmd.Amount.IsPositive() {
		return billing.Grant{}, billing.ErrInvalidRequest("a grant amount must be positive")
	}
	if !cmd.Kind.RefundEligibleKind() && cmd.RefundableUntil != nil {
		return billing.Grant{}, billing.ErrInvalidRequest(
			"a " + string(cmd.Kind) + " lot is never refundable (LG-13/LG-14/LG-28d)")
	}

	priority := billing.DefaultSpendPriority(cmd.Kind)
	if cmd.SpendPriority != nil {
		priority = *cmd.SpendPriority
	}
	provenance, err := json.Marshal(orEmptyMap(cmd.Provenance))
	if err != nil {
		return billing.Grant{}, billing.ErrInternal("marshal grant provenance", err)
	}

	var out billing.Grant
	if _, err := s.withWallet(ctx, cmd.SubjectID, func(ctx context.Context, t *txn) error {
		existing, lerr := scanGrant(t.tx.QueryRow(ctx,
			`SELECT `+grantColumns+` FROM credit_grants WHERE source_key = $1`, cmd.SourceKey))
		switch {
		case lerr == nil:
			return replayGrant(ctx, t, existing, cmd, priority, provenance, &out)
		case !errors.Is(lerr, pgx.ErrNoRows):
			return billing.ErrInternal("read grant by source_key", lerr)
		}

		grantID := uuid.NewString()
		var originalLot any
		if cmd.OriginalLotID != "" {
			originalLot = cmd.OriginalLotID
		}
		created, ierr := scanGrant(t.tx.QueryRow(ctx, `
INSERT INTO credit_grants
  (grant_id, wallet_id, org_public_id, kind, source_key, original, remaining,
   spend_priority, expires_at, refundable_until, provenance, original_lot_id, expiry_extended,
   counts_as_purchased_principal)
VALUES ($1, $2, $3, $4, $5, $6::numeric, $6::numeric, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (source_key) DO NOTHING
RETURNING `+grantColumns,
			grantID, t.wallet.WalletID, t.wallet.OrgPublicID, string(cmd.Kind), cmd.SourceKey,
			cmd.Amount.String(), priority, cmd.ExpiresAt, cmd.RefundableUntil,
			provenance, originalLot, cmd.ExpiryExtended, cmd.CountsAsPurchasedPrincipal))
		if errors.Is(ierr, pgx.ErrNoRows) {
			raced, rerr := scanGrant(t.tx.QueryRow(ctx,
				`SELECT `+grantColumns+` FROM credit_grants WHERE source_key = $1`, cmd.SourceKey))
			if rerr != nil {
				return billing.ErrInternal("re-read grant after source_key conflict", rerr)
			}
			return replayGrant(ctx, t, raced, cmd, priority, provenance, &out)
		}
		if ierr != nil {
			return translateCommitError(ierr)
		}

		effectType := billingcontract.EffectDepositCredit
		switch cmd.Kind {
		case billing.GrantCorrectionCredit:
			effectType = billingcontract.EffectChargeCorrectionCred
		case billing.GrantManualCredit:
			effectType = billingcontract.EffectManualAdjustment
		case billing.GrantDebtRepaymentRestoration:
			effectType = billingcontract.EffectReversalCompensation
		case billing.GrantMergeTransfer:
			effectType = billingcontract.EffectMergeValueIn
		case billing.GrantPurchased, billing.GrantPromotional:
		}
		effRes, eerr := t.appendEffect(ctx, effect{
			Type:    effectType,
			Source:  cmd.SourceKey,
			Amount:  cmd.Amount,
			Payload: map[string]any{"grant_id": grantID, "kind": string(cmd.Kind)},
		})
		if eerr != nil {
			return eerr
		}
		if effRes.Duplicate {
			return billing.ErrInvariant("LG-20a",
				"a "+string(effectType)+" effect already exists for source_key "+cmd.SourceKey+
					" but no grant lot does; the effect has no balancing mutation")
		}
		if t.dGrantRem, err = money.Add(t.dGrantRem, cmd.Amount); err != nil {
			return billing.ErrInternal("grant remaining delta overflowed", err)
		}
		if cmd.CountsAsPurchasedPrincipal {
			if t.dPurchased, err = money.Add(t.dPurchased, cmd.Amount); err != nil {
				return billing.ErrInternal("purchased principal delta overflowed", err)
			}
		}
		out = created
		return nil
	}); err != nil {
		return billing.Grant{}, err
	}
	return out, nil
}

func replayGrant(
	ctx context.Context,
	t *txn,
	existing billing.Grant,
	cmd billing.CreateGrantCommand,
	priority int,
	provenance []byte,
	out *billing.Grant,
) error {
	walletID := t.wallet.WalletID
	conflict := func(field, stored, asserted string) error {
		return billing.ErrConflict("grant_semantics_conflict",
			"source_key "+cmd.SourceKey+" already names a lot with "+field+" "+stored+
				"; this request asserts "+asserted, "LG-7", billingcontract.AlertPage)
	}
	if existing.WalletID != walletID {
		return conflict("wallet", existing.WalletID, walletID)
	}
	if existing.Kind != cmd.Kind {
		return conflict("kind", string(existing.Kind), string(cmd.Kind))
	}
	if existing.Original != cmd.Amount {
		return conflict("original", existing.Original.String(), cmd.Amount.String())
	}
	if existing.SpendPriority != priority {
		return conflict("spend_priority", strconv.Itoa(existing.SpendPriority), strconv.Itoa(priority))
	}
	if existing.OriginalLotID != cmd.OriginalLotID {
		return conflict("original_lot_id", orNone(existing.OriginalLotID), orNone(cmd.OriginalLotID))
	}
	if existing.ExpiryExtended != cmd.ExpiryExtended {
		return conflict("expiry_extended",
			strconv.FormatBool(existing.ExpiryExtended), strconv.FormatBool(cmd.ExpiryExtended))
	}
	if existing.CountsAsPurchasedPrincipal != cmd.CountsAsPurchasedPrincipal {
		return conflict("counts_as_purchased_principal",
			strconv.FormatBool(existing.CountsAsPurchasedPrincipal),
			strconv.FormatBool(cmd.CountsAsPurchasedPrincipal))
	}
	var expiresEqual, refundableEqual, provenanceEqual bool
	if err := t.tx.QueryRow(ctx, `
SELECT expires_at       IS NOT DISTINCT FROM $2::timestamptz,
       refundable_until IS NOT DISTINCT FROM $3::timestamptz,
       provenance       =  $4::jsonb
FROM credit_grants WHERE grant_id = $1`,
		existing.GrantID, cmd.ExpiresAt, cmd.RefundableUntil, string(provenance),
	).Scan(&expiresEqual, &refundableEqual, &provenanceEqual); err != nil {
		return billing.ErrInternal("compare grant terms", err)
	}
	if !expiresEqual {
		return conflict("expires_at", renderTerm(existing.ExpiresAt), renderTerm(cmd.ExpiresAt))
	}
	if !refundableEqual {
		return conflict("refundable_until",
			renderTerm(existing.RefundableUntil), renderTerm(cmd.RefundableUntil))
	}
	if !provenanceEqual {
		return conflict("provenance", renderProvenance(existing.Provenance), string(provenance))
	}
	*out = existing
	return nil
}

func renderProvenance(p map[string]any) string {
	raw, err := json.Marshal(orEmptyMap(p))
	if err != nil {
		return "<unrenderable>"
	}
	return string(raw)
}

func renderTerm(t *time.Time) string {
	if t == nil {
		return "none"
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func (s *Store) ExpireGrant(ctx context.Context, cmd billing.ExpireGrantCommand) (billing.EffectResult, error) {
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return billing.EffectResult{}, err
	}
	var res billing.EffectResult
	wallet, err := s.withWallet(ctx, cmd.SubjectID, func(ctx context.Context, t *txn) error {
		lot, lerr := scanGrant(t.tx.QueryRow(ctx,
			`SELECT `+grantColumns+` FROM credit_grants WHERE grant_id = $1 AND wallet_id = $2 FOR UPDATE`,
			cmd.GrantID, t.wallet.WalletID))
		if errors.Is(lerr, pgx.ErrNoRows) {
			return billing.ErrInvalidRequest("no such grant on this wallet")
		}
		if lerr != nil {
			return billing.ErrInternal("lock grant for expiry", lerr)
		}
		if !lot.Remaining.IsPositive() {
			res = billing.EffectResult{Duplicate: true}
			return nil
		}
		holds, herr := t.activeHolds(ctx)
		if herr != nil {
			return herr
		}
		if h := holds[lot.GrantID]; h.IsPositive() {
			return billing.ErrConflict(billing.CodeGrantHasActiveHolds,
				"lot "+lot.GrantID+" still holds "+h.String()+" against active authorizations",
				"LG-3", billingcontract.AlertWarn)
		}
		if lot.RefundReservation == billing.RefundReservationPending {
			return billing.ErrConflict(billing.CodeGrantHasRefundReservation,
				"lot "+lot.GrantID+" is REFUND_PENDING; reserved value is neither revocable nor expirable",
				"LG-25", billingcontract.AlertWarn)
		}

		if !lot.Expired(t.now) {
			return billing.ErrConflict(billing.CodeGrantNotLapsed,
				"lot "+lot.GrantID+" expires at "+renderTerm(lot.ExpiresAt)+" and has not lapsed",
				"LG-20", billingcontract.AlertWarn)
		}
		if cmd.DeferIfFrozen && t.wallet.Frozen() {
			return billing.ErrConflict(billing.CodeGrantWalletFrozen,
				"lot "+lot.GrantID+" is on a frozen wallet; its expiry waits for the freeze to be lifted",
				"LG-12", billingcontract.AlertWarn)
		}

		amount := lot.Remaining
		neg, nerr := amount.Neg()
		if nerr != nil {
			return billing.ErrInternal("negate expiry amount", nerr)
		}
		effRes, eerr := t.appendEffect(ctx, effect{
			Type:    billingcontract.EffectExpiryDebit,
			Source:  lot.GrantID,
			Amount:  neg,
			Payload: map[string]any{"kind": string(lot.Kind)},
		})
		if eerr != nil {
			return eerr
		}
		res = effRes
		if effRes.Duplicate {
			return nil
		}
		return t.applyAllocation(ctx, "expiry", lot.GrantID,
			billing.Allocation{GrantID: lot.GrantID, Amount: amount})
	})
	if err != nil {
		return billing.EffectResult{}, err
	}
	res.Wallet = wallet
	return res, nil
}

func (s *Store) ListGrants(ctx context.Context, subjectID string) ([]billing.Grant, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
SELECT `+grantColumns+`
FROM credit_grants
WHERE wallet_id = (SELECT wallet_id FROM wallets WHERE org_public_id = $1)
ORDER BY spend_priority ASC, expires_at ASC NULLS LAST, created_at ASC, grant_id ASC`, subjectID)
	if err != nil {
		return nil, billing.ErrInternal("list grants", err)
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

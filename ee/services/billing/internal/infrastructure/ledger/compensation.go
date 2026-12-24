package ledger

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

const restitutionLifetime = 365 * 24 * time.Hour

type CompensateReversalCommand struct {
	SubjectID string
	DisputeID string
	Now       time.Time
}

type CompensateReversalResult struct {
	Duplicate               bool
	RestoredInPlace         money.Amount
	RedirectedToReplacement money.Amount
	DebtReduced             money.Amount
	Restitutions            []string
	Wallet                  billing.Wallet
}

func (s *Store) CompensateReversal(ctx context.Context, cmd CompensateReversalCommand) (CompensateReversalResult, error) {
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return CompensateReversalResult{}, err
	}
	var out CompensateReversalResult
	wallet, err := s.withWallet(ctx, cmd.SubjectID, func(ctx context.Context, t *txn) error {
		var err error
		out, err = t.compensateReversal(ctx, cmd)
		return err
	})
	if err != nil {
		return CompensateReversalResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func (t *txn) compensateReversal(ctx context.Context, cmd CompensateReversalCommand) (CompensateReversalResult, error) {
	var out CompensateReversalResult
	if cmd.DisputeID == "" {
		return out, billing.ErrInvalidRequest("a compensation must name its dispute")
	}
	err := func() error {
		if err := t.assertCompensable(ctx, cmd.DisputeID); err != nil {
			return err
		}
		prov, err := t.loadReversalProvenance(ctx, cmd.DisputeID)
		if err != nil {
			return err
		}
		if verr := prov.contract.Validate(); verr != nil {
			return billing.ErrConflict("reversal_provenance_inconsistent",
				"the reversal provenance for "+cmd.DisputeID+" is internally inconsistent: "+verr.Error(),
				"LG-13b", billingcontract.AlertPage)
		}

		effRes, eerr := t.appendEffect(ctx, effect{
			Type:    billingcontract.EffectReversalCompensation,
			Source:  cmd.DisputeID,
			Amount:  prov.total,
			Payload: map[string]any{"deposit_id": prov.depositID},
		})
		if eerr != nil {
			return eerr
		}
		if effRes.Duplicate {
			out.Duplicate = true
			return t.releaseCompensatedFreeze(ctx, cmd.DisputeID)
		}

		for _, alloc := range prov.perLot {
			lot, lerr := scanGrant(t.tx.QueryRow(ctx,
				`SELECT `+grantColumns+`
FROM credit_grants WHERE grant_id = $1 AND wallet_id = $2 FOR UPDATE`,
				alloc.GrantID, t.wallet.WalletID))
			if lerr != nil && !errors.Is(lerr, pgx.ErrNoRows) {
				return billing.ErrInternal("read lot for compensation", lerr)
			}
			if lerr == nil && lot.Available(t.now) {
				if err := t.applyAllocation(ctx, "restoration", cmd.DisputeID, alloc); err != nil {
					return err
				}
				if out.RestoredInPlace, err = money.Add(out.RestoredInPlace, alloc.Amount); err != nil {
					return billing.ErrInternal("restored total overflowed", err)
				}
				continue
			}
			replacementExpiry, aerr := addLifetime(t.now, standardCreditLifetime)
			if aerr != nil {
				return aerr
			}
			if err := t.createReplacementLot(ctx, replacementLot{
				SourceKey:   "compensation:" + cmd.DisputeID + ":" + alloc.GrantID,
				Amount:      alloc.Amount,
				OriginalLot: alloc.GrantID,
				ExpiresAt:   replacementExpiry,
				Provenance: map[string]any{
					"reason":       "LG-14 replacement: the revoked lot is no longer available",
					"dispute_id":   cmd.DisputeID,
					"original_lot": alloc.GrantID,
				},
			}); err != nil {
				return err
			}
			if out.RedirectedToReplacement, err = money.Add(out.RedirectedToReplacement, alloc.Amount); err != nil {
				return billing.ErrInternal("redirected total overflowed", err)
			}
		}

		stillOutstanding, err := money.Sub(prov.debtCreated, prov.repaidTotal)
		if err != nil {
			return billing.ErrInternal("outstanding debt arithmetic overflowed", err)
		}
		if stillOutstanding.IsPositive() {
			if err := t.compensateDebt(ctx, cmd.DisputeID, stillOutstanding); err != nil {
				return err
			}
			out.DebtReduced = stillOutstanding
		}

		for _, rec := range prov.repayments {
			grantID, rerr := t.createRestitution(ctx, cmd, rec)
			if rerr != nil {
				return rerr
			}
			out.Restitutions = append(out.Restitutions, grantID)
		}

		return t.releaseCompensatedFreeze(ctx, cmd.DisputeID)
	}()
	if err != nil {
		return CompensateReversalResult{}, err
	}
	return out, nil
}

func (t *txn) assertCompensable(ctx context.Context, disputeID string) error {
	if strings.HasPrefix(disputeID, billing.ExternalRefundSourcePrefix) {
		return billing.ErrConflict("refund_not_compensable",
			"reversal "+disputeID+" is an external refund; a refund is not compensated by a won "+
				"verdict, and restoring the credit would pay for one purchase twice",
			"LG-13", billingcontract.AlertPage)
	}
	var state string
	err := t.tx.QueryRow(ctx,
		`SELECT state FROM deposit_disputes WHERE dispute_id = $1 AND wallet_id = $2 FOR UPDATE`,
		disputeID, t.wallet.WalletID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return billing.ErrInternal("read the dispute a compensation names", err)
	}
	if !billing.DisputeState(state).CompensationDue() {
		return billing.ErrConflict("dispute_not_compensable",
			"dispute "+disputeID+" is in state "+state+
				"; a compensation is owed only when the provider has given the money back",
			"LG-13", billingcontract.AlertPage)
	}
	return nil
}

func (t *txn) releaseCompensatedFreeze(ctx context.Context, disputeID string) error {
	_, err := t.releaseFreezeHold(ctx, billing.ReleaseFreezeHoldCommand{
		SubjectID: t.wallet.OrgPublicID,
		Kind:      billing.FreezeHoldDispute,
		Key:       disputeID,
		Reason:    "dispute " + disputeID + " was compensated (LG-13)",
		Now:       t.now,
	})
	return err
}

type reversalProvenance struct {
	depositID   string
	total       money.Amount
	perLot      []billing.Allocation
	debtCreated money.Amount
	repaidTotal money.Amount
	repayments  []repaymentRecord
	contract    billingcontract.ReversalProvenance
}

type repaymentRecord struct {
	DepositID    string
	Amount       money.Amount
	ExpiresAt    *time.Time
	NeverExpires bool
}

func (t *txn) loadReversalProvenance(ctx context.Context, disputeID string) (reversalProvenance, error) {
	var out reversalProvenance
	var totalRaw, depositID string
	if err := t.tx.QueryRow(ctx, `
SELECT abs(amount)::text, coalesce(payload ->> 'deposit_id','')
FROM ledger_effects
WHERE effect_type = 'reversal' AND source_id = $1 AND wallet_id = $2`,
		disputeID, t.wallet.WalletID).Scan(&totalRaw, &depositID); err != nil {
		return out, billing.ErrConflict("unknown_reversal",
			"no reversal effect exists for dispute "+disputeID+" on this wallet",
			"LG-13", billingcontract.AlertWarn)
	}
	total, perr := money.Parse(totalRaw)
	if perr != nil {
		return out, billing.ErrInvariant("LG-I2", "reversal amount does not parse: "+totalRaw)
	}
	out.total, out.depositID = total, depositID

	rows, err := t.tx.Query(ctx, `
SELECT grant_id, ordinal, amount::text
FROM grant_allocations
WHERE kind = 'revocation' AND source_id = $1 AND wallet_id = $2
ORDER BY ordinal`, disputeID, t.wallet.WalletID)
	if err != nil {
		return out, billing.ErrInternal("load revocation allocations", err)
	}
	revoked := map[string]billingcontract.Amount{}
	for rows.Next() {
		var a billing.Allocation
		var amt string
		if err := rows.Scan(&a.GrantID, &a.Ordinal, &amt); err != nil {
			rows.Close()
			return out, billing.ErrInternal("scan revocation allocation", err)
		}
		v, perr := money.Parse(amt)
		if perr != nil {
			rows.Close()
			return out, billing.ErrInvariant("LG-I2", "revocation amount does not parse: "+amt)
		}
		a.Amount = v
		out.perLot = append(out.perLot, a)
		revoked[a.GrantID] = v.Protocol()
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, billing.ErrInternal("iterate revocation allocations", err)
	}

	mrows, err := t.tx.Query(ctx, `
SELECT kind, amount::text, coalesce(deposit_id,''),
       deposit_terms_expires_at, deposit_terms_never_expires
FROM debt_movements
WHERE debt_source_id = $1 AND wallet_id = $2 AND kind IN ('increase','repayment')
ORDER BY movement_id`, disputeID, t.wallet.WalletID)
	if err != nil {
		return out, billing.ErrInternal("load debt movements", err)
	}
	defer mrows.Close()
	for mrows.Next() {
		var kind, amt, deposit string
		var expiresAt *time.Time
		var neverExpires bool
		if err := mrows.Scan(&kind, &amt, &deposit, &expiresAt, &neverExpires); err != nil {
			return out, billing.ErrInternal("scan debt movement", err)
		}
		v, perr := money.Parse(amt)
		if perr != nil {
			return out, billing.ErrInvariant("LG-I2", "debt movement amount does not parse: "+amt)
		}
		switch billing.DebtMovementKind(kind) {
		case billing.DebtIncrease:
			if out.debtCreated, err = money.Add(out.debtCreated, v); err != nil {
				return out, billing.ErrInternal("debt increase total overflowed", err)
			}
		case billing.DebtRepayment:
			out.repayments = append(out.repayments, repaymentRecord{
				DepositID: deposit, Amount: v, ExpiresAt: expiresAt, NeverExpires: neverExpires,
			})
			if out.repaidTotal, err = money.Add(out.repaidTotal, v); err != nil {
				return out, billing.ErrInternal("repayment total overflowed", err)
			}
		case billing.DebtCompensation, billing.DebtMergeOut, billing.DebtMergeIn:
		}
	}
	if err := mrows.Err(); err != nil {
		return out, billing.ErrInternal("iterate debt movements", err)
	}

	repaid := make([]billingcontract.DebtRepaymentRecord, 0, len(out.repayments))
	for _, r := range out.repayments {
		rec := billingcontract.DebtRepaymentRecord{DepositID: r.DepositID, Amount: r.Amount.Protocol()}
		if r.ExpiresAt != nil {
			rec.ExpiresAtUnix = r.ExpiresAt.Unix()
		}
		repaid = append(repaid, rec)
	}
	out.contract = billingcontract.ReversalProvenance{
		DisputeID:   disputeID,
		DepositID:   depositID,
		Amount:      total.Protocol(),
		Revoked:     revoked,
		DebtCreated: out.debtCreated.Protocol(),
		Repayments:  repaid,
	}
	return out, nil
}

func (t *txn) compensateDebt(ctx context.Context, disputeID string, amount money.Amount) error {
	mv := billing.DebtMovement{
		WalletID:     t.wallet.WalletID,
		OrgPublicID:  t.wallet.OrgPublicID,
		DebtSourceID: disputeID,
		Kind:         billing.DebtCompensation,
		Amount:       amount,
		SourceID:     disputeID,
	}
	if err := mv.Validate(); err != nil {
		return err
	}
	if _, err := t.tx.Exec(ctx, `
INSERT INTO debt_movements (wallet_id, org_public_id, debt_source_id, kind, amount, source_id)
VALUES ($1,$2,$3,'compensation',$4::numeric,$5)
ON CONFLICT (kind, source_id, debt_source_id) DO NOTHING`,
		t.wallet.WalletID, t.wallet.OrgPublicID, disputeID, amount.String(), disputeID); err != nil {
		return translateCommitError(err)
	}
	tag, err := t.tx.Exec(ctx, `
UPDATE debt_sources SET outstanding = outstanding - $3::numeric, updated_at = now()
WHERE debt_source_id = $1 AND wallet_id = $2 AND outstanding >= $3::numeric`,
		disputeID, t.wallet.WalletID, amount.String())
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() != 1 {
		return billing.ErrInvariant("LG-5",
			"obligation "+disputeID+" cannot absorb a compensation of "+amount.String()+
				" on this wallet without going negative")
	}
	if t.dDebt, err = money.Sub(t.dDebt, amount); err != nil {
		return billing.ErrInternal("debt delta underflowed", err)
	}
	return nil
}

func (t *txn) createRestitution(ctx context.Context, cmd CompensateReversalCommand, rec repaymentRecord) (string, error) {
	now := t.now
	var expires *time.Time
	extended := false
	switch {
	case rec.NeverExpires:
	case rec.ExpiresAt == nil:
		return "", billing.ErrInvariant("LG-13a",
			"repayment record for deposit "+rec.DepositID+" carries no terms snapshot; "+
				"a restitution term cannot be derived")
	case rec.ExpiresAt.After(now):
		at := *rec.ExpiresAt
		expires = &at
	default:
		at, aerr := addLifetime(now, restitutionLifetime)
		if aerr != nil {
			return "", aerr
		}
		expires, extended = &at, true
	}

	grantID := uuid.NewString()
	var inserted string
	ierr := t.tx.QueryRow(ctx, `
INSERT INTO credit_grants
  (grant_id, wallet_id, org_public_id, kind, source_key, original, remaining,
   spend_priority, expires_at, refundable_until, provenance, expiry_extended)
VALUES ($1, $2, $3, 'debt_repayment_restoration', $4, $5::numeric, $5::numeric,
        $6, $7, NULL, $8, $9)
RETURNING grant_id`,
		grantID, t.wallet.WalletID, t.wallet.OrgPublicID,
		"restitution:"+cmd.DisputeID+":"+rec.DepositID,
		rec.Amount.String(),
		billing.DefaultSpendPriority(billing.GrantDebtRepaymentRestoration),
		expires,
		mustJSON(map[string]any{
			"dispute_id":     cmd.DisputeID,
			"obligation_id":  cmd.DisputeID,
			"deposit_id":     rec.DepositID,
			"non_refundable": true,
		}), extended).Scan(&inserted)
	if ierr != nil {
		return "", translateCommitError(ierr)
	}
	var aerr error
	if t.dGrantRem, aerr = money.Add(t.dGrantRem, rec.Amount); aerr != nil {
		return "", billing.ErrInternal("restitution delta overflowed", aerr)
	}
	return inserted, nil
}

func addLifetime(now time.Time, lifetime time.Duration) (time.Time, error) {
	if lifetime <= 0 {
		return time.Time{}, billing.ErrInvariant("LG-13d",
			"a restitution or replacement lifetime must be positive")
	}
	at := now.Add(lifetime)
	if !at.After(now) {
		return time.Time{}, billing.ErrInvariant("LG-13d",
			"the term addition overflowed: "+now.String()+" + "+lifetime.String())
	}
	return at, nil
}

type replacementLot struct {
	SourceKey   string
	Amount      money.Amount
	OriginalLot string
	ExpiresAt   time.Time
	Provenance  map[string]any
}

func (t *txn) createReplacementLot(ctx context.Context, r replacementLot) error {
	var inserted string
	err := t.tx.QueryRow(ctx, `
INSERT INTO credit_grants
  (grant_id, wallet_id, org_public_id, kind, source_key, original, remaining,
   spend_priority, expires_at, refundable_until, provenance, original_lot_id)
VALUES ($1, $2, $3, 'correction_credit', $4, $5::numeric, $5::numeric, $6, $7, NULL, $8, $9)
RETURNING grant_id`,
		uuid.NewString(), t.wallet.WalletID, t.wallet.OrgPublicID, r.SourceKey,
		r.Amount.String(), billing.DefaultSpendPriority(billing.GrantCorrectionCredit),
		r.ExpiresAt, mustJSON(r.Provenance), r.OriginalLot).Scan(&inserted)
	if err != nil {
		return translateCommitError(err)
	}
	if t.dGrantRem, err = money.Add(t.dGrantRem, r.Amount); err != nil {
		return billing.ErrInternal("replacement lot delta overflowed", err)
	}
	return nil
}

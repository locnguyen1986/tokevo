package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type CreditDepositCommand struct {
	SubjectID       string
	DepositID       string
	Principal       money.Amount
	ExpiresAt       *time.Time
	RefundableUntil *time.Time
	Now             time.Time
}

type CreditDepositResult struct {
	DebtRepaid money.Amount
	Spendable  money.Amount
	GrantID    string
	Duplicate  bool
	Wallet     billing.Wallet
}

func (s *Store) CreditDeposit(ctx context.Context, cmd CreditDepositCommand) (CreditDepositResult, error) {
	if err := cmd.validate(); err != nil {
		return CreditDepositResult{}, err
	}
	var out CreditDepositResult
	wallet, err := s.withWallet(ctx, cmd.SubjectID, func(ctx context.Context, t *txn) error {
		var err error
		out, err = t.applyDepositCredit(ctx, cmd)
		return err
	})
	if err != nil {
		return CreditDepositResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func (cmd CreditDepositCommand) validate() error {
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return err
	}
	if cmd.DepositID == "" {
		return billing.ErrInvalidRequest("a deposit needs a deposit_id: it is the idempotency key of both its effects (LG-9)")
	}
	if !cmd.Principal.IsPositive() {
		return billing.ErrInvalidRequest("a deposit principal must be positive")
	}
	return nil
}

func (t *txn) applyDepositCredit(ctx context.Context, cmd CreditDepositCommand) (CreditDepositResult, error) {
	var out CreditDepositResult
	err := func() error {
		applied, err := t.loadDepositLegs(ctx, cmd.DepositID)
		if err != nil {
			return err
		}
		if applied.seen {
			out.Duplicate = true
			out.DebtRepaid, out.Spendable = applied.repaid, applied.spendable
			out.GrantID = applied.grantID
			return nil
		}

		sources, err := t.loadDebtSources(ctx)
		if err != nil {
			return err
		}
		split, err := billing.SplitDeposit(cmd.Principal, sources)
		if err != nil {
			return err
		}
		out.DebtRepaid, out.Spendable = split.DebtRepaid, split.Spendable

		if split.DebtRepaid.IsPositive() {
			if _, eerr := t.appendEffect(ctx, effect{
				Type:    billingcontract.EffectDebtRepayment,
				Source:  cmd.DepositID,
				Amount:  split.DebtRepaid,
				Payload: map[string]any{"obligations": len(split.PerSource)},
			}); eerr != nil {
				return eerr
			}
			for _, alloc := range split.PerSource {
				if err := t.repayDebt(ctx, alloc, cmd); err != nil {
					return err
				}
			}
		}

		if split.Spendable.IsPositive() {
			if _, eerr := t.appendEffect(ctx, effect{
				Type:   billingcontract.EffectDepositCredit,
				Source: cmd.DepositID,
				Amount: split.Spendable,
			}); eerr != nil {
				return eerr
			}
			grantID := uuid.NewString()
			var inserted string
			ierr := t.tx.QueryRow(ctx, `
INSERT INTO credit_grants
  (grant_id, wallet_id, org_public_id, kind, source_key, original, remaining,
   spend_priority, expires_at, refundable_until, provenance)
VALUES ($1, $2, $3, 'purchased', $4, $5::numeric, $5::numeric, $6, $7, $8, $9)
RETURNING grant_id`,
				grantID, t.wallet.WalletID, t.wallet.OrgPublicID, cmd.DepositID,
				split.Spendable.String(),
				billing.DefaultSpendPriority(billing.GrantPurchased),
				cmd.ExpiresAt, cmd.RefundableUntil,
				mustJSON(map[string]any{
					"origin":             "deposit",
					"deposit_id":         cmd.DepositID,
					"debt_repaid_amount": split.DebtRepaid.String(),
				})).Scan(&inserted)
			if ierr != nil {
				return translateCommitError(ierr)
			}
			out.GrantID = inserted
			if t.dGrantRem, err = money.Add(t.dGrantRem, split.Spendable); err != nil {
				return billing.ErrInternal("grant remaining delta overflowed", err)
			}
		}

		if t.dPurchased, err = money.Add(t.dPurchased, cmd.Principal); err != nil {
			return billing.ErrInternal("purchased principal delta overflowed", err)
		}
		return nil
	}()
	if err != nil {
		return CreditDepositResult{}, err
	}
	return out, nil
}

type depositLegs struct {
	seen      bool
	repaid    money.Amount
	spendable money.Amount
	grantID   string
}

func (t *txn) loadDepositLegs(ctx context.Context, depositID string) (depositLegs, error) {
	var out depositLegs
	rows, err := t.tx.Query(ctx, `
SELECT effect_type, amount::text
FROM ledger_effects
WHERE wallet_id = $1 AND source_id = $2
  AND effect_type IN ('debt_repayment', 'deposit_credit')`,
		t.wallet.WalletID, depositID)
	if err != nil {
		return out, billing.ErrInternal("read deposit legs", err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind, amt string
		if err := rows.Scan(&kind, &amt); err != nil {
			return out, billing.ErrInternal("scan deposit leg", err)
		}
		v, perr := money.Parse(amt)
		if perr != nil {
			return out, billing.ErrInvariant("LG-I2", "deposit leg amount "+amt+" does not parse")
		}
		out.seen = true
		switch billingcontract.EffectType(kind) {
		case billingcontract.EffectDebtRepayment:
			out.repaid = v
		case billingcontract.EffectDepositCredit:
			out.spendable = v
		default:
		}
	}
	if err := rows.Err(); err != nil {
		return out, billing.ErrInternal("iterate deposit legs", err)
	}
	if !out.seen {
		return out, nil
	}
	if err := t.tx.QueryRow(ctx,
		`SELECT grant_id::text FROM credit_grants WHERE wallet_id = $1 AND source_key = $2`,
		t.wallet.WalletID, depositID).Scan(&out.grantID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, billing.ErrInternal("read deposit lot", err)
	}
	return out, nil
}

func (t *txn) loadDebtSources(ctx context.Context) ([]billing.DebtSource, error) {
	rows, err := t.tx.Query(ctx, `
SELECT debt_source_id, outstanding::text, incurred_at, origin_kind
FROM debt_sources
WHERE wallet_id = $1 AND outstanding > 0
ORDER BY incurred_at ASC, debt_source_id ASC
FOR UPDATE`, t.wallet.WalletID)
	if err != nil {
		return nil, billing.ErrInternal("load debt sources", err)
	}
	defer rows.Close()
	var out []billing.DebtSource
	for rows.Next() {
		var d billing.DebtSource
		var amt string
		if err := rows.Scan(&d.DebtSourceID, &amt, &d.IncurredAt, &d.OriginKind); err != nil {
			return nil, billing.ErrInternal("scan debt source", err)
		}
		v, perr := money.Parse(amt)
		if perr != nil {
			return nil, billing.ErrInvariant("LG-I2", "debt source "+d.DebtSourceID+" does not parse: "+amt)
		}
		d.Outstanding = v
		d.WalletID = t.wallet.WalletID
		d.OrgPublicID = t.wallet.OrgPublicID
		out = append(out, d)
	}
	return out, rows.Err()
}

func (t *txn) repayDebt(ctx context.Context, alloc billing.RepaymentAllocation, cmd CreditDepositCommand) error {
	mv := billing.DebtMovement{
		WalletID:     t.wallet.WalletID,
		OrgPublicID:  t.wallet.OrgPublicID,
		DebtSourceID: alloc.DebtSourceID,
		Kind:         billing.DebtRepayment,
		Amount:       alloc.Amount,
		SourceID:     cmd.DepositID,
		DepositID:    cmd.DepositID,
	}
	if err := mv.Validate(); err != nil {
		return err
	}
	if _, err := t.tx.Exec(ctx, `
INSERT INTO debt_movements
  (wallet_id, org_public_id, debt_source_id, kind, amount, source_id, deposit_id,
   deposit_terms_expires_at, deposit_terms_never_expires)
VALUES ($1,$2,$3,'repayment',$4::numeric,$5,$5,$6,$7)
ON CONFLICT (kind, source_id, debt_source_id) DO NOTHING`,
		t.wallet.WalletID, t.wallet.OrgPublicID, alloc.DebtSourceID,
		alloc.Amount.String(), cmd.DepositID,
		cmd.ExpiresAt, cmd.ExpiresAt == nil); err != nil {
		return translateCommitError(err)
	}
	tag, err := t.tx.Exec(ctx, `
UPDATE debt_sources SET outstanding = outstanding - $3::numeric, updated_at = now()
WHERE debt_source_id = $1 AND wallet_id = $2 AND outstanding >= $3::numeric`,
		alloc.DebtSourceID, t.wallet.WalletID, alloc.Amount.String())
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() != 1 {
		return billing.ErrInvariant("LG-5",
			"obligation "+alloc.DebtSourceID+" cannot absorb a repayment of "+
				alloc.Amount.String()+" on this wallet without going negative")
	}
	if t.dDebt, err = money.Sub(t.dDebt, alloc.Amount); err != nil {
		return billing.ErrInternal("debt delta underflowed", err)
	}
	return nil
}

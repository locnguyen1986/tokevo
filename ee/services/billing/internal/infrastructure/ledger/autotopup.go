package ledger

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

func policyOf(w billing.Wallet, card *billing.PaymentMethod) billing.AutoTopupPolicy {
	return billing.AutoTopupPolicy{
		Enabled:        w.AutoTopupEnabled,
		Threshold:      w.AutoTopupThreshold,
		Amount:         w.AutoTopupAmount,
		Failures:       w.AutoTopupFailures,
		DisabledReason: w.AutoTopupDisabledReason,
		LastAttemptAt:  w.AutoTopupLastAt,
		LastDepositID:  w.AutoTopupLastDepositID,
		DefaultCard:    card,
	}
}

func (s *Store) defaultCard(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, walletID string) (*billing.PaymentMethod, error) {
	pm, err := scanPaymentMethod(q.QueryRow(ctx, `
SELECT `+paymentMethodColumns+` FROM payment_methods
WHERE wallet_id = $1::uuid AND is_default AND detached_at IS NULL`, walletID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, billing.ErrInternal("read default card", err)
	}
	return &pm, nil
}

func (s *Store) ReadAutoTopup(ctx context.Context, subjectID string) (billing.AutoTopupPolicy, error) {
	w, err := s.ReadWallet(ctx, subjectID)
	if err != nil {
		return billing.AutoTopupPolicy{}, err
	}
	card, err := s.defaultCard(ctx, s.pool, w.WalletID)
	if err != nil {
		return billing.AutoTopupPolicy{}, err
	}
	return policyOf(w, card), nil
}

func (s *Store) SetAutoTopup(ctx context.Context, cmd billing.SetAutoTopupCommand) (billing.AutoTopupPolicy, error) {
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return billing.AutoTopupPolicy{}, err
	}
	if cmd.Enabled {
		if !cmd.Amount.IsPositive() {
			return billing.AutoTopupPolicy{}, billing.ErrInvalidRequest("auto top-up amount must be positive")
		}
		if cmd.Threshold.IsNegative() {
			return billing.AutoTopupPolicy{}, billing.ErrInvalidRequest("auto top-up threshold must not be negative")
		}
	}
	var out billing.AutoTopupPolicy
	set := func(ctx context.Context, t *txn) error {
		card, err := s.defaultCard(ctx, t.tx, t.wallet.WalletID)
		if err != nil {
			return err
		}
		if cmd.Enabled && card == nil {
			return billing.ErrInvalidRequest(
				"auto top-up needs a default saved card; add a card before enabling it")
		}
		var threshold, amount any
		if cmd.Enabled || !cmd.Threshold.IsZero() {
			threshold = cmd.Threshold.String()
		}
		if cmd.Enabled || !cmd.Amount.IsZero() {
			amount = cmd.Amount.String()
		}
		w, err := scanWallet(t.tx.QueryRow(ctx, `
UPDATE wallets SET
  auto_topup_enabled = $2,
  auto_topup_threshold = coalesce($3::numeric, auto_topup_threshold),
  auto_topup_amount = coalesce($4::numeric, auto_topup_amount),
  -- Re-enabling is a fresh start; disabling keeps the count and the reason so
  -- the customer can still be told why the machine switched it off.
  auto_topup_failures = CASE WHEN $2 THEN 0 ELSE auto_topup_failures END,
  auto_topup_disabled_reason = CASE WHEN $2 THEN NULL ELSE auto_topup_disabled_reason END,
  updated_at = now()
WHERE org_public_id = $1
RETURNING `+walletRowColumns, cmd.SubjectID, cmd.Enabled, threshold, amount))
		if err != nil {
			return translateCommitError(err)
		}
		*t.wallet = w
		out = policyOf(w, card)
		return nil
	}
	var err error
	if cmd.Enabled {
		err = s.withCardLockedWallet(ctx, cmd.SubjectID, set)
	} else {
		_, err = s.withWallet(ctx, cmd.SubjectID, set)
	}
	if err != nil {
		return billing.AutoTopupPolicy{}, err
	}
	return out, nil
}

func (s *Store) ListAutoTopupCandidates(ctx context.Context, now time.Time, limit int) ([]billing.AutoTopupCandidate, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
SELECT w.org_public_id, w.wallet_id::text, w.auto_topup_amount::text, `+qualifyPaymentMethodColumns("pm")+`
FROM wallets w
JOIN payment_methods pm ON pm.wallet_id = w.wallet_id AND pm.is_default AND pm.detached_at IS NULL
JOIN billing_subjects bs ON bs.billing_subject_id = w.org_public_id
WHERE w.auto_topup_enabled
  AND w.frozen_at IS NULL
  AND w.tombstoned_at IS NULL
  AND w.outstanding_debt = 0
  AND bs.state IN ('ACTIVE')
  AND `+availableSQL("w", "$2")+` < w.auto_topup_threshold
  AND NOT EXISTS (
    SELECT 1 FROM deposits d
    WHERE d.wallet_id = w.wallet_id AND d.deposit_kind = 'auto_topup'
      AND d.payment_status NOT IN ('SUCCEEDED','FAILED','CANCELLED')
      AND d.manually_closed_at IS NULL)
ORDER BY w.auto_topup_last_at ASC NULLS FIRST, w.wallet_id ASC
LIMIT $1`, limit, now)
	if err != nil {
		return nil, billing.ErrInternal("list auto top-up candidates", err)
	}
	defer rows.Close()
	var out []billing.AutoTopupCandidate
	for rows.Next() {
		var c billing.AutoTopupCandidate
		var amount, provider string
		var pm billing.PaymentMethod
		if err := rows.Scan(&c.SubjectID, &c.WalletID, &amount,
			&pm.PaymentMethodID, &pm.WalletID, &pm.SubjectID,
			&pm.ProviderPaymentMethodID, &pm.Brand, &pm.Last4, &pm.ExpMonth, &pm.ExpYear,
			&pm.IsDefault, &pm.AttachedAt, &pm.DetachedAt, &provider); err != nil {
			return nil, billing.ErrInternal("scan auto top-up candidate", err)
		}
		pname, ok := billing.ParseProviderName(provider)
		if !ok {
			return nil, billing.ErrInternal("auto top-up candidate card "+pm.PaymentMethodID+
				" carries unknown provider "+provider, nil)
		}
		pm.Provider = pname
		v, perr := money.Parse(amount)
		if perr != nil {
			return nil, billing.ErrInternal("auto top-up amount "+amount+" does not parse", perr)
		}
		c.Amount = v
		c.DefaultCard = pm
		out = append(out, c)
	}
	return out, rows.Err()
}

func qualifyPaymentMethodColumns(alias string) string {
	cols := strings.Split(paymentMethodColumns, ",")
	for i, c := range cols {
		cols[i] = alias + "." + strings.TrimSpace(c)
	}
	return strings.Join(cols, ", ")
}

func (s *Store) RecordAutoTopupOutcome(ctx context.Context, cmd billing.AutoTopupOutcomeCommand) (billing.AutoTopupPolicy, error) {
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return billing.AutoTopupPolicy{}, err
	}
	if cmd.MaxFailures <= 0 {
		cmd.MaxFailures = 2
	}
	var depositArg any
	if strings.TrimSpace(cmd.DepositID) != "" {
		depositArg = cmd.DepositID
	}
	reason := strings.TrimSpace(cmd.Reason)
	if reason == "" {
		reason = "card_declined"
	}
	var out billing.AutoTopupPolicy
	_, err := s.withWallet(ctx, cmd.SubjectID, func(ctx context.Context, t *txn) error {
		w, err := scanWallet(t.tx.QueryRow(ctx, `
UPDATE wallets SET
  auto_topup_last_at = $2,
  auto_topup_last_deposit_id = coalesce($3::uuid, auto_topup_last_deposit_id),
  auto_topup_failures = CASE WHEN $4 THEN auto_topup_failures + 1 ELSE 0 END,
  auto_topup_enabled = CASE WHEN $4 AND ($7 OR auto_topup_failures + 1 >= $5) THEN false ELSE auto_topup_enabled END,
  auto_topup_disabled_reason = CASE WHEN $4 AND ($7 OR auto_topup_failures + 1 >= $5) THEN $6 ELSE auto_topup_disabled_reason END,
  updated_at = now()
WHERE org_public_id = $1
RETURNING `+walletRowColumns,
			cmd.SubjectID, cmd.Now, depositArg, cmd.Failed, cmd.MaxFailures, reason, cmd.Permanent))
		if err != nil {
			return translateCommitError(err)
		}
		*t.wallet = w
		card, cerr := s.defaultCard(ctx, t.tx, w.WalletID)
		if cerr != nil {
			return cerr
		}
		out = policyOf(w, card)
		return nil
	})
	if err != nil {
		return billing.AutoTopupPolicy{}, err
	}
	return out, nil
}

func (s *Store) CountAutoTopupDisabled(ctx context.Context) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM wallets WHERE NOT auto_topup_enabled AND auto_topup_disabled_reason IS NOT NULL`).Scan(&n); err != nil {
		return 0, billing.ErrInternal("count disabled auto top-ups", err)
	}
	return n, nil
}

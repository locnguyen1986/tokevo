package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/dbutil"
)

type Store struct {
	pool      *pgxpool.Pool
	retention billing.RetentionPolicy
	now       func() time.Time
}

type Config struct {
	DSN       string
	Schema    string
	Retention billing.RetentionPolicy
	MaxConns  int32
	Now       func() time.Time
}

func Open(ctx context.Context, cfg Config) (*Store, error) {
	if cfg.Schema == "" {
		return nil, errors.New("ledger: schema is required")
	}
	if !dbutil.PgIdentRE.MatchString(cfg.Schema) {
		return nil, fmt.Errorf("ledger: invalid postgres identifier %q", cfg.Schema)
	}
	if err := cfg.Retention.Validate(); err != nil {
		return nil, err
	}
	bound, berr := dbutil.WithSearchPath(cfg.DSN, cfg.Schema)
	if berr != nil {
		return nil, fmt.Errorf("ledger: %w", berr)
	}
	poolCfg, err := pgxpool.ParseConfig(bound)
	if err != nil {
		return nil, fmt.Errorf("ledger: parse dsn: %w", err)
	}
	if cfg.MaxConns > 0 {
		poolCfg.MaxConns = cfg.MaxConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("ledger: open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ledger: ping: %w", err)
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Store{pool: pool, retention: cfg.Retention, now: nowFn}, nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Retention() billing.RetentionPolicy { return s.retention }

func (s *Store) Now() time.Time { return s.now() }

func (s *Store) CoordinationPool() *pgxpool.Pool { return s.pool }

func (s *Store) LiveDelegationRevocations(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT jti FROM delegation_revocations WHERE expires_at > now()`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var jti string
		if err := rows.Scan(&jti); err != nil {
			return nil, err
		}
		out = append(out, jti)
	}
	return out, rows.Err()
}

type txn struct {
	tx     pgx.Tx
	wallet *billing.Wallet
	now    time.Time

	dLedger           money.Amount
	dGrantRem         money.Amount
	dDebt             money.Amount
	dResAuth          money.Amount
	dResRefund        money.Amount
	dPurchased        money.Amount
	dSpend            money.Amount
	bumpFreeze        bool
	freezeReasonMoved bool
}

func (t *txn) dirty() bool {
	return t.bumpFreeze || t.freezeReasonMoved ||
		!t.dLedger.IsZero() || !t.dGrantRem.IsZero() || !t.dDebt.IsZero() ||
		!t.dResAuth.IsZero() || !t.dResRefund.IsZero() ||
		!t.dPurchased.IsZero() || !t.dSpend.IsZero()
}

const walletColumnTemplate = `%[1]swallet_id, %[1]sorg_public_id, coalesce(%[1]sstripe_customer_id,''),
	%[1]sactivation_state, %[1]sactivation_epoch, %[1]sactivation_effective_at,
	%[1]sfrozen_at, coalesce(%[1]sfrozen_reason,''), %[1]sfreeze_epoch, %[1]sversion,
	%[1]sledger_balance::text, %[1]sgrant_remaining_total::text, %[1]soutstanding_debt::text,
	%[1]sreserved_authorizations::text, %[1]sreserved_refunds::text,
	%[1]spurchased_principal::text, %[1]slifetime_settled_spend::text,
	%[1]stombstoned_at, coalesce(%[1]stombstone_reason,''),
	%[1]sauto_topup_enabled, coalesce(%[1]sauto_topup_threshold::text,'0'),
	coalesce(%[1]sauto_topup_amount::text,'0'), %[1]sauto_topup_failures,
	coalesce(%[1]sauto_topup_disabled_reason,''), %[1]sauto_topup_last_at,
	coalesce(%[1]sauto_topup_last_deposit_id::text,''), %[1]supdated_at`

var walletRowColumns = fmt.Sprintf(walletColumnTemplate, "")

func qualifyWalletColumns(alias string) string {
	return fmt.Sprintf(walletColumnTemplate, alias+".")
}

func scanWallet(row pgx.Row) (billing.Wallet, error) { return scanWalletWithExtra(row) }

func scanWalletWithExtra(row pgx.Row, extra ...any) (billing.Wallet, error) {
	var (
		w                                                        billing.Wallet
		ledger, grantRem, debt, resAuth, resRefund, purch, spend string
		topupThreshold, topupAmount                              string
	)
	dst := []any{
		&w.WalletID, &w.OrgPublicID, &w.StripeCustomerID,
		&w.ActivationState, &w.ActivationEpoch, &w.ActivationEffectiveAt,
		&w.FrozenAt, &w.FrozenReason, &w.FreezeEpoch, &w.Version,
		&ledger, &grantRem, &debt, &resAuth, &resRefund, &purch, &spend,
		&w.TombstonedAt, &w.TombstoneReason,
		&w.AutoTopupEnabled, &topupThreshold, &topupAmount, &w.AutoTopupFailures,
		&w.AutoTopupDisabledReason, &w.AutoTopupLastAt, &w.AutoTopupLastDepositID,
		&w.UpdatedAt,
	}
	err := row.Scan(append(dst, extra...)...)
	if err != nil {
		return billing.Wallet{}, err
	}
	w.PurchasedPrincipal = purch
	w.LifetimeSettledSpend = spend
	for _, f := range []struct {
		dst *money.Amount
		src string
		col string
	}{
		{&w.LedgerBalance, ledger, "ledger_balance"},
		{&w.GrantRemainingTotal, grantRem, "grant_remaining_total"},
		{&w.OutstandingDebt, debt, "outstanding_debt"},
		{&w.ReservedAuthorizations, resAuth, "reserved_authorizations"},
		{&w.ReservedRefunds, resRefund, "reserved_refunds"},
		{&w.AutoTopupThreshold, topupThreshold, "auto_topup_threshold"},
		{&w.AutoTopupAmount, topupAmount, "auto_topup_amount"},
	} {
		v, perr := money.Parse(f.src)
		if perr != nil {
			return billing.Wallet{}, fmt.Errorf("ledger: wallet %s.%s = %q: %w", w.OrgPublicID, f.col, f.src, perr)
		}
		*f.dst = v
	}
	return w, nil
}

func (s *Store) ProvisionWallet(ctx context.Context, subjectID string) (billing.Wallet, bool, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return billing.Wallet{}, false, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return billing.Wallet{}, false, billing.ErrInternal("begin provision", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
INSERT INTO billing_subjects (billing_subject_id, state, subject_version)
VALUES ($1, 'ACTIVE', 0)
ON CONFLICT (billing_subject_id) DO NOTHING`, subjectID); err != nil {
		return billing.Wallet{}, false, billing.ErrInternal("provision subject", err)
	}

	tag, err := tx.Exec(ctx, `
INSERT INTO wallets (wallet_id, org_public_id)
VALUES ($1, $2)
ON CONFLICT (org_public_id) DO NOTHING`, uuid.NewString(), subjectID)
	if err != nil {
		return billing.Wallet{}, false, billing.ErrInternal("provision wallet", err)
	}
	created := tag.RowsAffected() == 1

	w, err := scanWalletWithLapsed(tx.QueryRow(ctx, readWalletSQL, subjectID, s.now()))
	if err != nil {
		return billing.Wallet{}, false, billing.ErrInternal("read provisioned wallet", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return billing.Wallet{}, false, billing.ErrInternal("commit provision", err)
	}
	return w, created, nil
}

var readWalletSQL = `SELECT ` + walletRowColumns + `, ` + lapsedCreditSQL("wallets.wallet_id", "$2") + `::text
FROM wallets WHERE org_public_id = $1`

func (s *Store) ReadWallet(ctx context.Context, subjectID string) (billing.Wallet, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return billing.Wallet{}, err
	}
	return readWallet(ctx, s.pool, subjectID, s.now())
}

func readWallet(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, subjectID string, now time.Time) (billing.Wallet, error) {
	w, err := scanWalletWithLapsed(q.QueryRow(ctx, readWalletSQL, subjectID, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.Wallet{}, &billing.ProtocolError{
			Code: billing.CodeWalletNotFound, Status: 404,
			Message: "no wallet exists for this billing subject",
		}
	}
	if err != nil {
		return billing.Wallet{}, billing.ErrInternal("read wallet", err)
	}
	return w, nil
}

func (s *Store) withWallet(ctx context.Context, subjectID string, fn func(context.Context, *txn) error) (billing.Wallet, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return billing.Wallet{}, billing.ErrInternal("begin transaction", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()

	out, err := s.walletIn(ctx, tx, subjectID, fn)
	if err != nil {
		return billing.Wallet{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return billing.Wallet{}, translateCommitError(err)
	}
	committed = true
	return out, nil
}

func (s *Store) walletIn(ctx context.Context, tx pgx.Tx, subjectID string, fn func(context.Context, *txn) error) (billing.Wallet, error) {
	t := &txn{tx: tx}
	if subjectID != "" {
		w, lerr := scanWallet(tx.QueryRow(ctx,
			`SELECT `+walletRowColumns+` FROM wallets WHERE org_public_id = $1 FOR UPDATE`, subjectID))
		if errors.Is(lerr, pgx.ErrNoRows) {
			return billing.Wallet{}, &billing.ProtocolError{
				Code: billing.CodeWalletNotFound, Status: 404,
				Message: "no wallet exists for billing subject " + subjectID,
			}
		}
		if lerr != nil {
			return billing.Wallet{}, billing.ErrInternal("lock wallet", lerr)
		}
		t.wallet = &w
	}
	t.now = s.now()

	if err := fn(ctx, t); err != nil {
		return billing.Wallet{}, err
	}

	var out billing.Wallet
	if t.wallet != nil {
		var err error
		if out, err = s.flushWallet(ctx, t); err != nil {
			return billing.Wallet{}, err
		}
	}
	return out, nil
}

func (t *txn) crossesDebtBoundary() (bool, error) {
	if t.wallet == nil {
		return false, nil
	}
	if t.dDebt.IsZero() && t.dLedger.IsZero() {
		return false, nil
	}
	postDebt, err := money.Add(t.wallet.OutstandingDebt, t.dDebt)
	if err != nil {
		return false, billing.ErrInternal("project outstanding_debt for the AZ-34 epoch bump", err)
	}
	postLedger, err := money.Add(t.wallet.LedgerBalance, t.dLedger)
	if err != nil {
		return false, billing.ErrInternal("project ledger_balance for the AZ-34 epoch bump", err)
	}
	after := billing.Wallet{LedgerBalance: postLedger, OutstandingDebt: postDebt}
	return t.wallet.InDebt() != after.InDebt(), nil
}

func (s *Store) flushWallet(ctx context.Context, t *txn) (billing.Wallet, error) {
	if !t.dirty() {
		if failures := t.wallet.CheckInvariants(); len(failures) > 0 {
			return billing.Wallet{}, billing.ErrInvariant(failures[0].Rule,
				"wallet invariant violated: "+failures[0].Error())
		}
		if err := t.loadLapsed(ctx, t.now); err != nil {
			return billing.Wallet{}, err
		}
		return *t.wallet, nil
	}
	crossed, err := t.crossesDebtBoundary()
	if err != nil {
		return billing.Wallet{}, err
	}
	freezeBump := 0
	if t.bumpFreeze || crossed {
		freezeBump = 1
	}
	w, err := scanWalletWithLapsed(t.tx.QueryRow(ctx, `
UPDATE wallets SET
  ledger_balance          = ledger_balance          + $2::numeric,
  grant_remaining_total   = grant_remaining_total   + $3::numeric,
  outstanding_debt        = outstanding_debt        + $4::numeric,
  reserved_authorizations = reserved_authorizations + $5::numeric,
  reserved_refunds        = reserved_refunds        + $6::numeric,
  purchased_principal     = purchased_principal     + $7::numeric,
  lifetime_settled_spend  = lifetime_settled_spend  + $8::numeric,
  freeze_epoch            = freeze_epoch            + $9,
  version                 = version + 1,
  updated_at              = now()
WHERE org_public_id = $1
RETURNING `+walletRowColumns+`, `+lapsedCreditSQL("wallets.wallet_id", "$10")+`::text`,
		t.wallet.OrgPublicID,
		t.dLedger.String(), t.dGrantRem.String(), t.dDebt.String(),
		t.dResAuth.String(), t.dResRefund.String(),
		t.dPurchased.String(), t.dSpend.String(), freezeBump, t.now,
	))
	if err != nil {
		return billing.Wallet{}, translateCommitError(err)
	}
	if failures := w.CheckInvariants(); len(failures) > 0 {
		return billing.Wallet{}, billing.ErrInvariant(failures[0].Rule,
			"wallet invariant violated: "+failures[0].Error())
	}
	*t.wallet = w
	return w, nil
}

func translateCommitError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return billing.ErrInternal("commit", err)
	}
	rule, ok := constraintRules[pgErr.ConstraintName]
	if !ok {
		return billing.ErrInternal("commit ("+pgErr.ConstraintName+")", err)
	}
	return billing.ErrInvariant(rule.rule, rule.msg)
}

var constraintRules = map[string]struct{ rule, msg string }{
	"wallets_ledger_identity":                      {"LG-1", "the ledger identity would not hold after this transaction"},
	"wallets_reserved_within_grants":               {"LG-I3", "reserved would exceed the sum of grant remaining"},
	"credit_grants_remaining_equation":             {"LG-2", "a grant lot's remaining would not equal its allocation columns"},
	"credit_grants_remaining_nonneg":               {"LG-2", "a grant lot would be driven negative"},
	"ledger_effects_sign_matches_type":             {"LG-7a", "an effect's sign disagrees with its type"},
	"uq_ledger_effects_source":                     {"LG-7", "a duplicate ledger effect for this (effect_type, source_id)"},
	"credit_authorizations_capture_within_ceiling": {"AZ-I5", "customer_charge would exceed authorized_amount"},
	"credit_authorizations_release_shape":          {"AZ-I3", "a RELEASE must carry no charge, a reason and an evidence kind"},
	"uq_credit_authorizations_execution":           {"AT-35", "a second resolution for this execution_id"},
	"grant_allocations_corrected_capped":           {"LG-19", "a cumulative correction would exceed the lot's allocation for this charge"},
	"charge_correction_states_baseline_capped":     {"AT-37f", "the baseline settlement violated AT-28d"},
	"uq_refund_orders_active_per_deposit":          {"B4b-one-order", "this deposit already has a refund order that has not failed"},
	"uq_refund_orders_active_per_grant":            {"LG-22", "this credit lot already has a refund reservation against it"},
	"uq_refund_orders_provider_refund":             {"B4b-bind", "this provider refund object is already claimed by another refund order"},
	"refund_orders_succeeded_iff_effect":           {"B4b-settle", "a SUCCEEDED refund order must name the ledger effect it wrote"},
	"billing_ops_audit_on_behalf_of_check":         {"OPS-on-behalf-of", "on_behalf_of must be between 1 and 255 characters"},
	"refund_orders_on_behalf_of_check":             {"OPS-on-behalf-of", "on_behalf_of must be between 1 and 255 characters"},
}

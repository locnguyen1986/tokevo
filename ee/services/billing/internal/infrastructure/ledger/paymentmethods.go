package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

const paymentMethodColumns = `payment_method_id::text, wallet_id::text, org_public_id,
	stripe_payment_method_id, brand, last4, exp_month, exp_year, is_default, attached_at, detached_at,
	provider`

func scanPaymentMethod(row pgx.Row) (billing.PaymentMethod, error) {
	var (
		p        billing.PaymentMethod
		provider string
	)
	if err := row.Scan(&p.PaymentMethodID, &p.WalletID, &p.SubjectID,
		&p.ProviderPaymentMethodID, &p.Brand, &p.Last4, &p.ExpMonth, &p.ExpYear,
		&p.IsDefault, &p.AttachedAt, &p.DetachedAt, &provider); err != nil {
		return billing.PaymentMethod{}, err
	}
	pname, ok := billing.ParseProviderName(provider)
	if !ok {
		return billing.PaymentMethod{}, billing.ErrInternal(
			"payment method "+p.PaymentMethodID+" carries unknown provider "+provider, nil)
	}
	p.Provider = pname
	return p, nil
}

func requireProvider(provider billing.ProviderName, what string) error {
	if provider.Valid() {
		return nil
	}
	return billing.ErrInvalidRequest("a provider is required to address " + what + " (MP-2); got " +
		strconv.Quote(string(provider)))
}

func (s *Store) ReadSubjectByProviderCustomer(ctx context.Context, provider billing.ProviderName, customerID string) (string, error) {
	if strings.TrimSpace(customerID) == "" {
		return "", billing.ErrInvalidRequest("a customer id is required")
	}
	if err := requireProvider(provider, "a customer"); err != nil {
		return "", err
	}
	var subject string
	err := s.pool.QueryRow(ctx, `
SELECT w.org_public_id
FROM wallets w
WHERE EXISTS (SELECT 1 FROM wallet_provider_customers c
              WHERE c.wallet_id = w.wallet_id AND c.provider = $1 AND c.provider_customer_id = $2)
   OR ($1 = 'stripe' AND w.stripe_customer_id = $2)
LIMIT 1`, string(provider), customerID).Scan(&subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", walletNotFound("customer " + customerID)
	}
	if err != nil {
		return "", billing.ErrInternal("read wallet by customer", err)
	}
	return subject, nil
}

func (s *Store) UpsertPaymentMethod(ctx context.Context, cmd billing.UpsertPaymentMethodCommand) (billing.PaymentMethod, bool, error) {
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return billing.PaymentMethod{}, false, err
	}
	if strings.TrimSpace(cmd.Card.ID) == "" {
		return billing.PaymentMethod{}, false, billing.ErrInvalidRequest("a provider payment method id is required")
	}
	if err := requireProvider(cmd.Card.Provider, "a payment method"); err != nil {
		return billing.PaymentMethod{}, false, err
	}
	var (
		out     billing.PaymentMethod
		created bool
	)
	_, err := s.withWallet(ctx, cmd.SubjectID, func(ctx context.Context, t *txn) error {
		var err error
		out, created, err = t.upsertPaymentMethod(ctx, cmd)
		return err
	})
	if err != nil {
		return billing.PaymentMethod{}, false, err
	}
	return out, created, nil
}

func (t *txn) upsertPaymentMethod(ctx context.Context, cmd billing.UpsertPaymentMethodCommand) (billing.PaymentMethod, bool, error) {
	makeDefault := false
	if cmd.MakeDefaultIfFirst {
		var hasDefault bool
		if err := t.tx.QueryRow(ctx, `
SELECT EXISTS (SELECT 1 FROM payment_methods
               WHERE wallet_id = $1::uuid AND is_default AND detached_at IS NULL)`,
			t.wallet.WalletID).Scan(&hasDefault); err != nil {
			return billing.PaymentMethod{}, false, billing.ErrInternal("read default card", err)
		}
		makeDefault = !hasDefault
	}
	var inserted bool
	err := t.tx.QueryRow(ctx, `
INSERT INTO payment_methods
  (payment_method_id, wallet_id, org_public_id, stripe_payment_method_id,
   brand, last4, exp_month, exp_year, is_default, attached_at, created_at, updated_at, provider)
VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $10, $10, $11)
ON CONFLICT (provider, stripe_payment_method_id) DO UPDATE SET
  brand = excluded.brand, last4 = excluded.last4,
  exp_month = excluded.exp_month, exp_year = excluded.exp_year
WHERE payment_methods.wallet_id = excluded.wallet_id
RETURNING (xmax = 0)`,
		newUUID(), t.wallet.WalletID, t.wallet.OrgPublicID, cmd.Card.ID,
		cmd.Card.Brand, cmd.Card.Last4, cmd.Card.ExpMonth, cmd.Card.ExpYear,
		makeDefault, attachedAt(cmd), string(cmd.Card.Provider)).Scan(&inserted)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return billing.PaymentMethod{}, false, translateCommitError(err)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.PaymentMethod{}, false, billing.ErrSelfServeConflict(
			"payment method " + cmd.Card.ID + " is recorded on a different wallet")
	}
	pm, err := scanPaymentMethod(t.tx.QueryRow(ctx,
		`SELECT `+paymentMethodColumns+` FROM payment_methods WHERE provider = $1 AND stripe_payment_method_id = $2`,
		string(cmd.Card.Provider), cmd.Card.ID))
	if err != nil {
		return billing.PaymentMethod{}, false, billing.ErrInternal("read upserted payment method", err)
	}
	return pm, inserted, nil
}

func attachedAt(cmd billing.UpsertPaymentMethodCommand) time.Time {
	if !cmd.Card.Created.IsZero() {
		return cmd.Card.Created.UTC()
	}
	return cmd.Now
}

func (s *Store) ListPaymentMethods(ctx context.Context, subjectID string) ([]billing.PaymentMethod, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
SELECT `+paymentMethodColumns+` FROM payment_methods
WHERE org_public_id = $1 AND detached_at IS NULL
ORDER BY attached_at ASC, payment_method_id ASC`, subjectID)
	if err != nil {
		return nil, billing.ErrInternal("list payment methods", err)
	}
	defer rows.Close()
	out := []billing.PaymentMethod{}
	for rows.Next() {
		pm, serr := scanPaymentMethod(rows)
		if serr != nil {
			return nil, billing.ErrInternal("scan payment method", serr)
		}
		out = append(out, pm)
	}
	return out, rows.Err()
}

func (s *Store) ReadPaymentMethod(ctx context.Context, subjectID, paymentMethodID string) (billing.PaymentMethod, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return billing.PaymentMethod{}, err
	}
	pm, err := scanPaymentMethod(s.pool.QueryRow(ctx, `
SELECT `+paymentMethodColumns+` FROM payment_methods
WHERE org_public_id = $1 AND payment_method_id = $2::uuid`, subjectID, paymentMethodID))
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return billing.PaymentMethod{}, billing.ErrPaymentMethodNotFound(paymentMethodID)
	}
	if err != nil {
		return billing.PaymentMethod{}, billing.ErrInternal("read payment method", err)
	}
	return pm, nil
}

func (s *Store) SetDefaultPaymentMethod(ctx context.Context, subjectID, paymentMethodID string, now time.Time) (billing.PaymentMethod, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return billing.PaymentMethod{}, err
	}
	var out billing.PaymentMethod
	_, err := s.withWallet(ctx, subjectID, func(ctx context.Context, t *txn) error {
		pm, err := scanPaymentMethod(t.tx.QueryRow(ctx, `
SELECT `+paymentMethodColumns+` FROM payment_methods
WHERE wallet_id = $1::uuid AND payment_method_id = $2::uuid FOR UPDATE`, t.wallet.WalletID, paymentMethodID))
		if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
			return billing.ErrPaymentMethodNotFound(paymentMethodID)
		}
		if err != nil {
			return billing.ErrInternal("lock payment method", err)
		}
		if !pm.Attached() {
			return billing.ErrSelfServeConflict("payment method " + paymentMethodID + " is detached")
		}
		if _, err := t.tx.Exec(ctx, `
UPDATE payment_methods SET is_default = false
WHERE wallet_id = $1::uuid AND is_default AND payment_method_id <> $2::uuid`,
			t.wallet.WalletID, paymentMethodID); err != nil {
			return translateCommitError(err)
		}
		if _, err := t.tx.Exec(ctx, `
UPDATE payment_methods SET is_default = true WHERE payment_method_id = $1::uuid`, paymentMethodID); err != nil {
			return translateCommitError(err)
		}
		out, err = scanPaymentMethod(t.tx.QueryRow(ctx,
			`SELECT `+paymentMethodColumns+` FROM payment_methods WHERE payment_method_id = $1::uuid`, paymentMethodID))
		if err != nil {
			return billing.ErrInternal("re-read payment method", err)
		}
		return nil
	})
	if err != nil {
		return billing.PaymentMethod{}, err
	}
	return out, nil
}

const cardLockNamespace = "tokevo_billing:wallet_card_config"

func takeCardLock(ctx context.Context, tx pgx.Tx, subjectID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`,
		cardLockNamespace, subjectID); err != nil {
		return billing.ErrInternal("take card configuration lock", err)
	}
	return nil
}

func (s *Store) withCardLockedWallet(ctx context.Context, subjectID string, fn func(context.Context, *txn) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return billing.ErrInternal("begin transaction", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	if err := takeCardLock(ctx, tx, subjectID); err != nil {
		return err
	}
	if _, err := s.walletIn(ctx, tx, subjectID, fn); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return translateCommitError(err)
	}
	committed = true
	return nil
}

func (s *Store) DetachPaymentMethod(ctx context.Context, subjectID, paymentMethodID string, now time.Time,
	detach func(ctx context.Context, stripePaymentMethodID string) error) (billing.DetachResult, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return billing.DetachResult{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return billing.DetachResult{}, billing.ErrInternal("begin detach", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	if err := takeCardLock(ctx, tx, subjectID); err != nil {
		return billing.DetachResult{}, err
	}

	var out billing.DetachResult
	pm, err := scanPaymentMethod(tx.QueryRow(ctx, `
SELECT `+paymentMethodColumns+` FROM payment_methods
WHERE org_public_id = $1 AND payment_method_id = $2::uuid`, subjectID, paymentMethodID))
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return billing.DetachResult{}, billing.ErrPaymentMethodNotFound(paymentMethodID)
	}
	if err != nil {
		return billing.DetachResult{}, billing.ErrInternal("read payment method", err)
	}
	if !pm.Attached() {
		out.Detached = pm
		return out, nil
	}
	var (
		autoTopup bool
		attached  int
	)
	if err := tx.QueryRow(ctx, `
SELECT w.auto_topup_enabled,
       (SELECT count(*) FROM payment_methods p WHERE p.wallet_id = w.wallet_id AND p.detached_at IS NULL)
FROM wallets w WHERE w.org_public_id = $1`, subjectID).Scan(&autoTopup, &attached); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return billing.DetachResult{}, walletNotFound(subjectID)
		}
		return billing.DetachResult{}, billing.ErrInternal("count attached cards", err)
	}
	if autoTopup && attached <= 1 {
		return billing.DetachResult{}, billing.ErrSelfServeConflict(
			"this is the only saved card and auto top-up is enabled; disable auto top-up " +
				"or add another card before removing it")
	}

	if detach != nil {
		if err := detach(ctx, pm.ProviderPaymentMethodID); err != nil {
			return billing.DetachResult{}, err
		}
	}

	if _, err := s.walletIn(ctx, tx, subjectID, func(ctx context.Context, t *txn) error {
		cur, err := scanPaymentMethod(t.tx.QueryRow(ctx, `
SELECT `+paymentMethodColumns+` FROM payment_methods
WHERE wallet_id = $1::uuid AND payment_method_id = $2::uuid FOR UPDATE`, t.wallet.WalletID, paymentMethodID))
		if err != nil {
			return billing.ErrInternal("lock payment method", err)
		}
		if !cur.Attached() {
			out.Detached = cur
			promoted, err := promoteDefaultIfNone(ctx, t)
			out.PromotedDefault = promoted
			return err
		}
		if _, err := t.tx.Exec(ctx, `
UPDATE payment_methods SET detached_at = $2, is_default = false WHERE payment_method_id = $1::uuid`,
			paymentMethodID, now); err != nil {
			return translateCommitError(err)
		}
		out.Detached, err = scanPaymentMethod(t.tx.QueryRow(ctx,
			`SELECT `+paymentMethodColumns+` FROM payment_methods WHERE payment_method_id = $1::uuid`, paymentMethodID))
		if err != nil {
			return billing.ErrInternal("re-read detached payment method", err)
		}
		if !cur.IsDefault {
			return nil
		}
		next, err := scanPaymentMethod(t.tx.QueryRow(ctx, `
UPDATE payment_methods SET is_default = true
WHERE payment_method_id = (
  SELECT payment_method_id FROM payment_methods
  WHERE wallet_id = $1::uuid AND detached_at IS NULL
  ORDER BY attached_at ASC, payment_method_id ASC LIMIT 1)
RETURNING `+paymentMethodColumns, t.wallet.WalletID))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return translateCommitError(err)
		}
		out.PromotedDefault = &next
		return nil
	}); err != nil {
		return billing.DetachResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return billing.DetachResult{}, translateCommitError(err)
	}
	committed = true
	return out, nil
}

func promoteDefaultIfNone(ctx context.Context, t *txn) (*billing.PaymentMethod, error) {
	next, err := scanPaymentMethod(t.tx.QueryRow(ctx, `
UPDATE payment_methods SET is_default = true
WHERE payment_method_id = (
  SELECT payment_method_id FROM payment_methods
  WHERE wallet_id = $1::uuid AND detached_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM payment_methods d WHERE d.wallet_id = $1::uuid AND d.is_default AND d.detached_at IS NULL)
  ORDER BY attached_at ASC, payment_method_id ASC LIMIT 1)
RETURNING `+paymentMethodColumns, t.wallet.WalletID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, translateCommitError(err)
	}
	return &next, nil
}

func (s *Store) MarkPaymentMethodDetached(ctx context.Context, provider billing.ProviderName, providerPaymentMethodID string, now time.Time) (billing.PaymentMethod, bool, error) {
	if err := requireProvider(provider, "a payment method"); err != nil {
		return billing.PaymentMethod{}, false, err
	}
	var subject, id string
	err := s.pool.QueryRow(ctx,
		`SELECT org_public_id, payment_method_id::text FROM payment_methods WHERE provider = $1 AND stripe_payment_method_id = $2`,
		string(provider), providerPaymentMethodID).Scan(&subject, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.PaymentMethod{}, false, nil
	}
	if err != nil {
		return billing.PaymentMethod{}, false, billing.ErrInternal("read payment method by provider id", err)
	}
	var out billing.PaymentMethod
	_, werr := s.withWallet(ctx, subject, func(ctx context.Context, t *txn) error {
		pm, err := scanPaymentMethod(t.tx.QueryRow(ctx, `
UPDATE payment_methods SET detached_at = coalesce(detached_at, $2), is_default = false
WHERE payment_method_id = $1::uuid RETURNING `+paymentMethodColumns, id, now))
		if err != nil {
			return translateCommitError(err)
		}
		out = pm
		_, err = promoteDefaultIfNone(ctx, t)
		return err
	})
	if werr != nil {
		return billing.PaymentMethod{}, false, werr
	}
	return out, true, nil
}

func (s *Store) ReconcilePaymentMethods(ctx context.Context, subjectID string, provider billing.ProviderName,
	cards []billing.ProviderPaymentMethod, knownBefore []string, now time.Time) ([]billing.PaymentMethod, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return nil, err
	}
	if err := requireProvider(provider, "a payment method listing"); err != nil {
		return nil, err
	}
	if knownBefore == nil {
		knownBefore = []string{}
	}
	_, err := s.withWallet(ctx, subjectID, func(ctx context.Context, t *txn) error {
		present := make([]string, 0, len(cards))
		for _, c := range cards {
			if c.Provider == "" {
				c.Provider = provider
			}
			if c.Provider != provider {
				return billing.ErrInvalidRequest("card " + c.ID + " belongs to provider " + string(c.Provider) +
					" and was offered to a " + string(provider) + " reconciliation")
			}
			if _, _, err := t.upsertPaymentMethod(ctx, billing.UpsertPaymentMethodCommand{
				SubjectID: subjectID, Card: c, MakeDefaultIfFirst: true, Now: now,
			}); err != nil {
				return err
			}
			present = append(present, c.ID)
		}
		if _, err := t.tx.Exec(ctx, `
UPDATE payment_methods SET detached_at = $2, is_default = false
WHERE wallet_id = $1::uuid AND detached_at IS NULL
  AND provider = $5
  AND stripe_payment_method_id = ANY($4::text[])
  AND NOT (stripe_payment_method_id = ANY($3::text[]))`,
			t.wallet.WalletID, now, present, knownBefore, string(provider)); err != nil {
			return translateCommitError(err)
		}
		_, err := promoteDefaultIfNone(ctx, t)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.ListPaymentMethods(ctx, subjectID)
}

func (s *Store) ClaimSetupIntent(ctx context.Context, subjectID, clientOpKey string, provider billing.ProviderName,
	stripeIdempotencyKey string, now time.Time) (billing.SetupIntentClaim, bool, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return billing.SetupIntentClaim{}, false, err
	}
	if err := requireProvider(provider, "a setup operation"); err != nil {
		return billing.SetupIntentClaim{}, false, err
	}
	var walletID string
	if err := s.pool.QueryRow(ctx,
		`SELECT wallet_id::text FROM wallets WHERE org_public_id = $1`, subjectID).Scan(&walletID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return billing.SetupIntentClaim{}, false, walletNotFound(subjectID)
		}
		return billing.SetupIntentClaim{}, false, billing.ErrInternal("read wallet for setup intent", err)
	}
	tag, err := s.pool.Exec(ctx, `
INSERT INTO setup_intent_operations
  (org_public_id, wallet_id, client_op_key, stripe_idempotency_key, created_at, updated_at, provider)
VALUES ($1, $2::uuid, $3, $4, $5, $5, $6)
ON CONFLICT (org_public_id, client_op_key) DO NOTHING`,
		subjectID, walletID, clientOpKey, stripeIdempotencyKey, now, string(provider))
	if err != nil {
		return billing.SetupIntentClaim{}, false, translateCommitError(err)
	}
	claim := billing.SetupIntentClaim{SubjectID: subjectID, WalletID: walletID, ClientOpKey: clientOpKey}
	var (
		setupIntentID *string
		request       []byte
		rowProvider   string
	)
	if err := s.pool.QueryRow(ctx, `
SELECT stripe_idempotency_key, stripe_setup_intent_id, provider, provider_request,
       coalesce(provider_idempotency_key_sent,''), attempts, created_at
FROM setup_intent_operations
WHERE org_public_id = $1 AND client_op_key = $2`, subjectID, clientOpKey).Scan(
		&claim.ProviderIdempotencyKey, &setupIntentID, &rowProvider, &request,
		&claim.ProviderIdempotencyKeySent, &claim.Attempts, &claim.CreatedAt); err != nil {
		return billing.SetupIntentClaim{}, false, billing.ErrInternal("read setup intent claim", err)
	}
	pname, ok := billing.ParseProviderName(rowProvider)
	if !ok {
		return billing.SetupIntentClaim{}, false, billing.ErrInternal(
			"setup operation "+clientOpKey+" carries unknown provider "+rowProvider, nil)
	}
	claim.Provider = pname
	claim.ProviderRequest = request
	if setupIntentID != nil {
		claim.SetupIntentID = *setupIntentID
	}
	return claim, tag.RowsAffected() == 0, nil
}

func (s *Store) PersistSetupRequest(ctx context.Context, subjectID, clientOpKey string, request []byte, keySent string) error {
	if !json.Valid(request) {
		return billing.ErrInternal("a setup request must be valid JSON", nil)
	}
	tag, err := s.pool.Exec(ctx, `
UPDATE setup_intent_operations SET
  provider_request              = $3::jsonb,
  provider_idempotency_key_sent = nullif($4,'')
WHERE org_public_id = $1 AND client_op_key = $2
  AND (provider_request IS NULL OR provider_request = $3::jsonb)
  AND (provider_idempotency_key_sent IS NULL OR provider_idempotency_key_sent = nullif($4,''))`,
		subjectID, clientOpKey, string(request), keySent)
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() == 0 {
		return &billing.ProtocolError{
			Code: billing.CodeOperatorReview, Status: http.StatusConflict,
			Message: "setup " + clientOpKey + " already persisted a different provider request, or does not exist; " +
				"a retry must present the persisted bytes",
			Rule: "MP-10", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	return nil
}

func (s *Store) RecordSetupAttempt(ctx context.Context, subjectID, clientOpKey string) (int, error) {
	var attempts int
	if err := s.pool.QueryRow(ctx, `
UPDATE setup_intent_operations SET attempts = attempts + 1
WHERE org_public_id = $1 AND client_op_key = $2
RETURNING attempts`, subjectID, clientOpKey).Scan(&attempts); err != nil {
		return 0, translateCommitError(err)
	}
	return attempts, nil
}

func (s *Store) StampSetupIntent(ctx context.Context, subjectID, clientOpKey, setupIntentID string) error {
	if _, err := s.pool.Exec(ctx, `
UPDATE setup_intent_operations SET stripe_setup_intent_id = $3
WHERE org_public_id = $1 AND client_op_key = $2 AND stripe_setup_intent_id IS NULL`,
		subjectID, clientOpKey, setupIntentID); err != nil {
		return translateCommitError(err)
	}
	return nil
}

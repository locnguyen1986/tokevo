package ledger

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"tokevo/contract/billingcontract"

	"tokevo/billing/internal/domain/billing"
)

func (s *Store) EnsureProviderCustomer(
	ctx context.Context, subjectID string, provider billing.ProviderName,
	bind billing.CustomerBinding,
) (string, bool, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return "", false, err
	}
	if !provider.Valid() {
		return "", false, billing.ErrInvalidRequest("a provider is required to bind a customer (MP-2)")
	}
	if bind.Create == nil {
		return "", false, billing.ErrInternal("EnsureProviderCustomer requires a create function", nil)
	}

	var walletID, existing string
	err := s.pool.QueryRow(ctx, `
SELECT w.wallet_id::text,
       coalesce((SELECT c.provider_customer_id FROM wallet_provider_customers c
                 WHERE c.wallet_id = w.wallet_id AND c.provider = $2 AND c.state = 'bound'),
                CASE WHEN $2 = 'stripe' THEN w.stripe_customer_id END, '')
FROM wallets w WHERE w.org_public_id = $1`, subjectID, string(provider)).Scan(&walletID, &existing)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, walletNotFound(subjectID)
	}
	if err != nil {
		return "", false, billing.ErrInternal("read wallet customer", err)
	}
	if existing != "" {
		return existing, false, nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", false, billing.ErrInternal("begin customer binding", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()

	if _, err := tx.Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`,
		customerLockNamespace, customerLockKey(walletID, provider)); err != nil {
		return "", false, billing.ErrInternal("take customer advisory lock", err)
	}

	var (
		state, customerID, mirrored string
		attempts                    int
		found                       bool
	)
	row := tx.QueryRow(ctx, `
SELECT c.state, coalesce(c.provider_customer_id,''), c.attempts,
       coalesce(CASE WHEN $2 = 'stripe' THEN w.stripe_customer_id END, ''),
       coalesce(c.provider_request::text, '')
FROM wallets w
LEFT JOIN wallet_provider_customers c ON c.wallet_id = w.wallet_id AND c.provider = $2
WHERE w.wallet_id = $1::uuid`, walletID, string(provider))
	var nullableState, nullableCustomer *string
	var nullableAttempts *int
	var storedRequest string
	if err := row.Scan(&nullableState, &nullableCustomer, &nullableAttempts, &mirrored, &storedRequest); err != nil {
		return "", false, billing.ErrInternal("re-read wallet customer under lock", err)
	}
	if nullableState != nil {
		found, state = true, *nullableState
		attempts = *nullableAttempts
		if nullableCustomer != nil {
			customerID = *nullableCustomer
		}
	}
	if customerID != "" {
		return s.commitBinding(ctx, tx, &committed, customerID, false)
	}
	if found && state == "parked" {
		return "", false, billing.ErrProviderCustomerParked(provider, walletID)
	}
	if mirrored != "" {
		if err := upsertBoundCustomer(ctx, tx, walletID, provider, mirrored, bind); err != nil {
			return "", false, err
		}
		return s.commitBinding(ctx, tx, &committed, mirrored, false)
	}

	if !found {
		if _, err := tx.Exec(ctx, `
INSERT INTO wallet_provider_customers
  (wallet_id, provider, state, provider_request, provider_idempotency_key,
   provider_idempotency_key_sent, attempts, created_at, updated_at)
VALUES ($1::uuid, $2, 'creating', $3::jsonb, nullif($4,''), nullif($5,''), 0, $6, $6)`,
			walletID, string(provider), nullIfEmptyJSON(bind.Request), bind.IdempotencyKey,
			bind.IdempotencyKeySent, s.Now()); err != nil {
			return "", false, translateCommitError(err)
		}
	} else if attempts > 0 && bind.Lookup != nil {
		id, ok, lerr := bind.Lookup(ctx)
		if lerr != nil {
			return "", false, lerr
		}
		if ok && strings.TrimSpace(id) != "" {
			if err := bindCustomerRow(ctx, tx, walletID, provider, id); err != nil {
				return "", false, err
			}
			return s.commitBinding(ctx, tx, &committed, id, true)
		}
	}

	var createdAtAge = s.Now()
	if found {
		var createdAt = createdAtAge
		if err := tx.QueryRow(ctx, `SELECT created_at FROM wallet_provider_customers
WHERE wallet_id = $1::uuid AND provider = $2`, walletID, string(provider)).Scan(&createdAt); err != nil {
			return "", false, billing.ErrInternal("read customer binding age", err)
		}
		createdAtAge = createdAt
	}
	if attempts >= billing.CustomerBindAttempts && !bind.Policy.ReDriveAllowed(s.Now().Sub(createdAtAge)) {
		if _, err := tx.Exec(ctx, `
UPDATE wallet_provider_customers SET state = 'parked',
  park_reason = 'the provider customer create ended ambiguously ' || attempts || ' times and the provider''s idempotency retention does not make a further attempt a replay'
WHERE wallet_id = $1::uuid AND provider = $2 AND state = 'creating'`, walletID, string(provider)); err != nil {
			return "", false, translateCommitError(err)
		}
		if err := tx.Commit(ctx); err != nil {
			return "", false, translateCommitError(err)
		}
		committed = true
		return "", false, billing.ErrProviderCustomerParked(provider, walletID)
	}

	if _, err := tx.Exec(ctx, `
UPDATE wallet_provider_customers SET attempts = attempts + 1
WHERE wallet_id = $1::uuid AND provider = $2`, walletID, string(provider)); err != nil {
		return "", false, translateCommitError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", false, translateCommitError(err)
	}
	committed = true

	request := []byte(storedRequest)
	if len(request) == 0 {
		request = bind.Request
	}
	created, cerr := bind.Create(ctx, request)
	if cerr != nil {
		return "", false, cerr
	}
	if strings.TrimSpace(created) == "" {
		return "", false, billing.ErrInternal("provider returned an empty customer id", nil)
	}

	tx2, err := s.pool.Begin(ctx)
	if err != nil {
		return "", false, billing.ErrInternal("begin customer bind", err)
	}
	committed2 := false
	defer func() {
		if !committed2 {
			_ = tx2.Rollback(ctx)
		}
	}()
	if _, err := tx2.Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`,
		customerLockNamespace, customerLockKey(walletID, provider)); err != nil {
		return "", false, billing.ErrInternal("take customer advisory lock", err)
	}
	var already string
	if err := tx2.QueryRow(ctx, `SELECT coalesce(provider_customer_id,'') FROM wallet_provider_customers
WHERE wallet_id = $1::uuid AND provider = $2 FOR UPDATE`, walletID, string(provider)).Scan(&already); err != nil {
		return "", false, billing.ErrInternal("re-read customer binding", err)
	}
	if already != "" && already != created {
		return "", false, billing.ErrInternal(
			"wallet "+walletID+" was bound to "+string(provider)+" customer "+already+
				" concurrently; refusing to overwrite it with "+created, nil)
	}
	if already == "" {
		if err := bindCustomerRow(ctx, tx2, walletID, provider, created); err != nil {
			return "", false, err
		}
	}
	return s.commitBinding(ctx, tx2, &committed2, created, already == "")
}

func bindCustomerRow(ctx context.Context, tx pgx.Tx, walletID string, provider billing.ProviderName, customerID string) error {
	tag, err := tx.Exec(ctx, `
UPDATE wallet_provider_customers SET provider_customer_id = $3, state = 'bound', bound_at = now(), park_reason = NULL
WHERE wallet_id = $1::uuid AND provider = $2 AND provider_customer_id IS NULL`,
		walletID, string(provider), customerID)
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() != 1 {
		return billing.ErrInternal("wallet "+walletID+" customer binding at "+string(provider)+
			" was completed concurrently; refusing to overwrite", nil)
	}
	if provider == billing.ProviderStripe {
		if _, err := tx.Exec(ctx, `
UPDATE wallets SET stripe_customer_id = $2, updated_at = now()
WHERE wallet_id = $1::uuid AND stripe_customer_id IS NULL`, walletID, customerID); err != nil {
			return translateCommitError(err)
		}
	}
	return nil
}

func upsertBoundCustomer(ctx context.Context, tx pgx.Tx, walletID string, provider billing.ProviderName,
	customerID string, bind billing.CustomerBinding) error {
	if _, err := tx.Exec(ctx, `
INSERT INTO wallet_provider_customers
  (wallet_id, provider, provider_customer_id, state, provider_request, provider_idempotency_key,
   attempts, created_at, bound_at, updated_at)
VALUES ($1::uuid, $2, $3, 'bound', $4::jsonb, nullif($5,''), 0, now(), now(), now())
ON CONFLICT (wallet_id, provider) DO UPDATE SET
  provider_customer_id = excluded.provider_customer_id, state = 'bound', bound_at = now(), park_reason = NULL
WHERE wallet_provider_customers.provider_customer_id IS NULL`,
		walletID, string(provider), customerID, nullIfEmptyJSON(bind.Request), bind.IdempotencyKey); err != nil {
		return translateCommitError(err)
	}
	return nil
}

func (s *Store) commitBinding(ctx context.Context, tx pgx.Tx, committed *bool, customerID string, created bool) (string, bool, error) {
	if err := tx.Commit(ctx); err != nil {
		return "", false, translateCommitError(err)
	}
	*committed = true
	return customerID, created, nil
}

func nullIfEmptyJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

func (s *Store) ReadProviderCustomers(ctx context.Context, subjectID string) (map[billing.ProviderName]string, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return nil, err
	}
	var walletID, mirrored string
	if err := s.pool.QueryRow(ctx,
		`SELECT wallet_id::text, coalesce(stripe_customer_id,'') FROM wallets WHERE org_public_id = $1`,
		subjectID).Scan(&walletID, &mirrored); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, walletNotFound(subjectID)
		}
		return nil, billing.ErrInternal("read wallet", err)
	}
	rows, err := s.pool.Query(ctx, `
SELECT provider, provider_customer_id FROM wallet_provider_customers
WHERE wallet_id = $1::uuid AND state = 'bound'`, walletID)
	if err != nil {
		return nil, billing.ErrInternal("list wallet provider customers", err)
	}
	defer rows.Close()
	out := map[billing.ProviderName]string{}
	for rows.Next() {
		var provider, id string
		if err := rows.Scan(&provider, &id); err != nil {
			return nil, billing.ErrInternal("scan wallet provider customer", err)
		}
		if p, ok := billing.ParseProviderName(provider); ok && id != "" {
			out[p] = id
		}
	}
	if err := rows.Err(); err != nil {
		return nil, billing.ErrInternal("list wallet provider customers", err)
	}
	if mirrored != "" && out[billing.ProviderStripe] == "" {
		out[billing.ProviderStripe] = mirrored
	}
	return out, nil
}

const customerLockNamespace = "tokevo_billing:wallet_customer"

func customerLockKey(walletID string, provider billing.ProviderName) string {
	if provider == billing.ProviderStripe {
		return walletID
	}
	return walletID + ":" + string(provider)
}

func walletNotFound(subjectID string) error {
	return &billing.ProtocolError{
		Code: billing.CodeWalletNotFound, Status: http.StatusNotFound,
		Message: "no wallet exists for billing subject " + subjectID,
	}
}

func (s *Store) BindParkedProviderCustomer(ctx context.Context, cmd billing.BindProviderCustomerCommand) error {
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return err
	}
	if !cmd.Provider.Valid() {
		return billing.ErrInvalidRequest("a provider is required to bind a customer (MP-2)")
	}
	customerID := strings.TrimSpace(cmd.CustomerID)
	if customerID == "" || len(customerID) > 255 {
		return billing.ErrInvalidRequest("provider_customer_id is required and at most 255 characters")
	}
	if strings.TrimSpace(cmd.Actor) == "" || strings.TrimSpace(cmd.Reason) == "" {
		return billing.ErrInvalidRequest("binding a provider customer by hand requires an actor and a reason")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return billing.ErrInternal("begin provider customer bind", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	var walletID string
	if err := tx.QueryRow(ctx, `SELECT wallet_id::text FROM wallets WHERE org_public_id = $1 FOR UPDATE`,
		cmd.SubjectID).Scan(&walletID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return walletNotFound(cmd.SubjectID)
		}
		return billing.ErrInternal("read wallet for provider customer bind", err)
	}
	var state, reason string
	err = tx.QueryRow(ctx, `
SELECT state, coalesce(park_reason,'') FROM wallet_provider_customers
WHERE wallet_id = $1::uuid AND provider = $2 FOR UPDATE`, walletID, string(cmd.Provider)).Scan(&state, &reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return &billing.ProtocolError{
			Code: billing.CodeOperatorReview, Status: http.StatusConflict,
			Message: "wallet " + walletID + " has no " + string(cmd.Provider) + " customer binding to repair; " +
				"a binding is created by the first purchase and only a PARKED one is bound by hand",
			Rule: "MP-10", Alert: billingcontract.AlertNone,
		}
	}
	if err != nil {
		return billing.ErrInternal("read provider customer binding", err)
	}
	if state != "parked" {
		return &billing.ProtocolError{
			Code: billing.CodeOperatorReview, Status: http.StatusConflict,
			Message: "wallet " + walletID + "'s " + string(cmd.Provider) + " customer binding is " + state +
				", not parked; only a parked binding is bound by hand (a creating one recovers on the next " +
				"purchase and a bound one is write-once)",
			Rule: "MP-10", Alert: billingcontract.AlertNone,
		}
	}
	if err := bindCustomerRow(ctx, tx, walletID, cmd.Provider, customerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO billing_ops_audit (action, target_id, actor, reason, detail, on_behalf_of)
VALUES ('provider_customer_bind', $1, $2, $3, $4::jsonb, $5)`,
		walletID, strings.TrimSpace(cmd.Actor), strings.TrimSpace(cmd.Reason),
		mustJSON(map[string]any{
			"billing_subject_id":   cmd.SubjectID,
			"provider":             string(cmd.Provider),
			"provider_customer_id": customerID,
			"park_reason":          reason,
		}), nullIfEmpty(strings.TrimSpace(cmd.OnBehalfOf))); err != nil {
		return translateCommitError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return translateCommitError(err)
	}
	committed = true
	return nil
}

package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func (s *Store) CreatePurchase(ctx context.Context, cmd billing.CreatePurchaseCommand) (billing.PurchaseResult, error) {
	provider := cmd.Provider
	if err := requireProvider(provider, "a purchase"); err != nil {
		return billing.PurchaseResult{}, err
	}
	cmd.Provider = provider
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return billing.PurchaseResult{}, err
	}
	switch {
	case strings.TrimSpace(cmd.ClientOpKey) == "":
		return billing.PurchaseResult{}, billing.ErrInvalidRequest("a client idempotency key is required")
	case len(cmd.RequestHash) != 64:
		return billing.PurchaseResult{}, billing.ErrInternal("purchase request hash is malformed", nil)
	case cmd.DepositID == "":
		return billing.PurchaseResult{}, billing.ErrInternal("a deposit id must be generated before the claim", nil)
	}

	res, err := s.tryCreatePurchase(ctx, cmd)
	if err == nil {
		return res, nil
	}
	if !errors.Is(err, errPurchaseKeyTaken) {
		return billing.PurchaseResult{}, err
	}
	return s.replayPurchase(ctx, cmd)
}

var errPurchaseKeyTaken = errors.New("ledger: purchase client key already claimed")

func (s *Store) tryCreatePurchase(ctx context.Context, cmd billing.CreatePurchaseCommand) (billing.PurchaseResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return billing.PurchaseResult{}, billing.ErrInternal("begin purchase", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()

	kind := cmd.Kind
	if kind == "" {
		kind = billing.DepositKindCheckout
	}
	if !kind.Valid() {
		return billing.PurchaseResult{}, billing.ErrInternal("unknown deposit kind "+string(kind), nil)
	}

	var (
		walletID       string
		autoEnabled    bool
		frozen         bool
		inDebt         bool
		belowThreshold bool
	)
	lock := ""
	if kind == billing.DepositKindAutoTopup {
		lock = " FOR UPDATE"
	}
	if err := tx.QueryRow(ctx, `
SELECT wallet_id::text, auto_topup_enabled, frozen_at IS NOT NULL, outstanding_debt > 0
  FROM wallets WHERE org_public_id = $1`+lock, cmd.SubjectID).Scan(
		&walletID, &autoEnabled, &frozen, &inDebt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return billing.PurchaseResult{}, walletNotFound(cmd.SubjectID)
		}
		return billing.PurchaseResult{}, billing.ErrInternal("read wallet for purchase", err)
	}
	if kind == billing.DepositKindAutoTopup {
		if err := tx.QueryRow(ctx, `
SELECT coalesce(`+availableSQL("w", "$2")+` < w.auto_topup_threshold, false)
  FROM wallets w WHERE w.wallet_id = $1::uuid`, walletID, s.now()).Scan(&belowThreshold); err != nil {
			return billing.PurchaseResult{}, billing.ErrInternal("read available balance for auto top-up", err)
		}
		var inFlight bool
		if err := tx.QueryRow(ctx, `
SELECT EXISTS (
  SELECT 1 FROM deposits d
  WHERE d.wallet_id = $1::uuid AND d.deposit_kind = 'auto_topup'
    AND d.payment_status NOT IN ('SUCCEEDED','FAILED','CANCELLED')
    AND d.manually_closed_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM purchase_operations po
                    WHERE po.deposit_id = d.deposit_id AND po.org_public_id = $2 AND po.client_op_key = $3))`,
			walletID, cmd.SubjectID, cmd.ClientOpKey).Scan(&inFlight); err != nil {
			return billing.PurchaseResult{}, billing.ErrInternal("read in-flight auto top-up", err)
		}
		var why string
		switch {
		case inFlight:
			why = "another auto top-up for this wallet is already in flight"
		case !autoEnabled:
			why = "auto top-up is switched off"
		case frozen:
			why = "the wallet is frozen"
		case inDebt:
			why = "the wallet carries outstanding debt"
		case !belowThreshold:
			why = "the available balance is no longer below the top-up threshold"
		}
		if why != "" {
			return billing.PurchaseResult{}, &billing.ProtocolError{
				Code: billing.CodeAutoTopupNotEligible, Status: http.StatusConflict,
				Message: "auto top-up for " + cmd.SubjectID + " is not eligible at the moment of the " +
					"charge: " + why + "; the wallet changed after the job selected it",
				Rule: "P3-eligibility",
			}
		}
	}
	q := cmd.Quote
	if _, err := tx.Exec(ctx, `
INSERT INTO deposits
  (deposit_id, wallet_id, org_public_id, payment_status,
   fee_schedule_id, quote_currency, principal_minor, fee_minor, tax_minor, gross_minor,
   principal_amount, quoted_at, credit_expires_at, credit_refundable_until,
   livemode, callback_token_hash, callback_token_expires_at,
   -- next_reconcile_at is set EXPLICITLY from the store's injected clock rather
   -- than left to the column's DEFAULT now().
   --
   -- The whole reason this service injects a clock is that every time decision
   -- should come from one source. This column is the sweep's eligibility
   -- predicate, so leaving it on the DATABASE clock made the one column the sweep
   -- reads the one column the injected clock could not reach — which is also why
   -- the short scan's positive case was silently untestable.
   next_reconcile_at, created_at, updated_at, deposit_kind, provider)
VALUES ($1::uuid, $2::uuid, $3, 'CREATED',
        $4, $5, $6, $7, $8, $9,
        $10::numeric, $11, $12, $13,
        $14, nullif($15,''), $16, $17, $17, $17, $18, $19)`,
		cmd.DepositID, walletID, cmd.SubjectID,
		q.ScheduleID, q.Currency, q.PrincipalMinor, q.FeeMinor, q.TaxMinor, q.GrossMinor,
		q.PrincipalAmount.String(), q.QuotedAt, cmd.CreditExpiresAt, cmd.CreditRefundableUntil,
		cmd.Livemode, cmd.CallbackTokenHash, cmd.CallbackTokenExpires, cmd.Now,
		string(kind), string(cmd.Provider),
	); err != nil {
		return billing.PurchaseResult{}, translateCommitError(err)
	}

	if !json.Valid(cmd.ProviderRequest) {
		return billing.PurchaseResult{}, billing.ErrInternal(
			"a purchase must persist the provider request material before the provider is called", nil)
	}
	opID := newUUID()
	tag, err := tx.Exec(ctx, `
INSERT INTO purchase_operations
  (purchase_operation_id, org_public_id, wallet_id, client_op_key, request_hash,
   deposit_id, stripe_idempotency_key, provider_request, created_at, updated_at,
   provider, provider_idempotency_key_sent)
VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6::uuid, $7, $8::jsonb, $9, $9, $10, nullif($11,''))
ON CONFLICT (org_public_id, client_op_key) DO NOTHING`,
		opID, cmd.SubjectID, walletID, cmd.ClientOpKey, cmd.RequestHash,
		cmd.DepositID, cmd.ProviderIdempotencyKey, string(cmd.ProviderRequest), cmd.Now,
		string(cmd.Provider), cmd.ProviderIdempotencyKeySent)
	if err != nil {
		return billing.PurchaseResult{}, translateCommitError(err)
	}
	if tag.RowsAffected() == 0 {
		return billing.PurchaseResult{}, errPurchaseKeyTaken
	}
	if err := billing.ValidateQuoteReview(cmd.SubjectID, cmd.Quote, cmd.ReviewedQuoteID); err != nil {
		return billing.PurchaseResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return billing.PurchaseResult{}, translateCommitError(err)
	}
	committed = true

	dep, err := s.ReadDeposit(ctx, cmd.DepositID)
	if err != nil {
		return billing.PurchaseResult{}, err
	}
	return billing.PurchaseResult{
		Operation: billing.PurchaseOperation{
			ID: opID, SubjectID: cmd.SubjectID, WalletID: walletID,
			ClientOpKey: cmd.ClientOpKey, RequestHash: cmd.RequestHash,
			DepositID: cmd.DepositID, ProviderIdempotencyKey: cmd.ProviderIdempotencyKey,
			ProviderRequest: cmd.ProviderRequest,
			Provider:        cmd.Provider,
			CreatedAt:       cmd.Now, UpdatedAt: cmd.Now,
		},
		Deposit: dep,
	}, nil
}

func (s *Store) replayPurchase(ctx context.Context, cmd billing.CreatePurchaseCommand) (billing.PurchaseResult, error) {
	op, err := scanPurchaseOperation(s.pool.QueryRow(ctx, `
SELECT `+purchaseOperationColumns+`
FROM purchase_operations
WHERE org_public_id = $1 AND client_op_key = $2`, cmd.SubjectID, cmd.ClientOpKey))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.PurchaseResult{}, &billing.ProtocolError{
			Code: billing.CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
			Message:   "the purchase claim was contended; retry with the same idempotency key",
			Retryable: true,
		}
	}
	if err != nil {
		return billing.PurchaseResult{}, billing.ErrInternal("read purchase operation", err)
	}
	if op.RequestHash != cmd.RequestHash {
		return billing.PurchaseResult{}, billing.ErrPurchaseKeyConflict(cmd.ClientOpKey)
	}
	dep, err := s.ReadDeposit(ctx, op.DepositID)
	if err != nil {
		return billing.PurchaseResult{}, err
	}
	return billing.PurchaseResult{Operation: op, Deposit: dep, Replayed: true}, nil
}

func (s *Store) ReadPurchaseOperationByDeposit(ctx context.Context, depositID string) (billing.PurchaseOperation, error) {
	op, err := scanPurchaseOperation(s.pool.QueryRow(ctx, `
SELECT `+purchaseOperationColumns+`
FROM purchase_operations WHERE deposit_id = $1::uuid`, depositID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.PurchaseOperation{}, billing.ErrInvariant("B3-purchase",
			"deposit "+depositID+" has no purchase operation, so its provider idempotency key is unknown")
	}
	if err != nil {
		return billing.PurchaseOperation{}, billing.ErrInternal("read purchase operation by deposit", err)
	}
	return op, nil
}

func (s *Store) StampPurchaseResponse(ctx context.Context, purchaseOperationID string, response []byte) error {
	if !json.Valid(response) {
		return billing.ErrInternal("purchase response is not valid JSON", nil)
	}
	if _, err := s.pool.Exec(ctx, `
UPDATE purchase_operations SET response = $2::jsonb
WHERE purchase_operation_id = $1::uuid AND response IS NULL`,
		purchaseOperationID, string(response)); err != nil {
		return translateCommitError(err)
	}
	return nil
}

const purchaseOperationColumns = `purchase_operation_id::text, org_public_id, wallet_id::text, client_op_key,
       request_hash, deposit_id::text, stripe_idempotency_key, provider_request, response,
       created_at, updated_at, provider, coalesce(provider_idempotency_key_sent,''),
       provider_confirm_request, coalesce(provider_confirm_idempotency_key_sent,''),
       extract(epoch from (clock_timestamp() - updated_at))::float8`

func scanPurchaseOperation(row pgx.Row) (billing.PurchaseOperation, error) {
	var (
		op                         billing.PurchaseOperation
		response, request, confirm []byte
		provider                   string
		updatedAge                 float64
	)
	if err := row.Scan(
		&op.ID, &op.SubjectID, &op.WalletID, &op.ClientOpKey,
		&op.RequestHash, &op.DepositID, &op.ProviderIdempotencyKey, &request, &response,
		&op.CreatedAt, &op.UpdatedAt, &provider, &op.ProviderIdempotencyKeySent,
		&confirm, &op.ProviderConfirmIdempotencyKeySent, &updatedAge,
	); err != nil {
		return billing.PurchaseOperation{}, err
	}
	op.UpdatedAge = time.Duration(updatedAge * float64(time.Second))
	op.Response, op.ProviderRequest, op.ProviderConfirmRequest = response, request, confirm
	pname, ok := billing.ParseProviderName(provider)
	if !ok {
		return billing.PurchaseOperation{}, billing.ErrInternal(
			"purchase operation "+op.ID+" carries unknown provider "+provider, nil)
	}
	op.Provider = pname
	return op, nil
}

func (s *Store) PersistConfirmRequest(ctx context.Context, purchaseOperationID string, request []byte, keySent string) error {
	if !json.Valid(request) {
		return billing.ErrInternal("a confirm request must be valid JSON", nil)
	}
	tag, err := s.pool.Exec(ctx, `
UPDATE purchase_operations SET
  provider_confirm_request              = $2::jsonb,
  provider_confirm_idempotency_key_sent = nullif($3,''),
  -- The FIRST persist time is what parkAmbiguousConfirm measures the in-flight
  -- grace from: stamped by the DATABASE clock, the one every replica shares,
  -- and ONCE — an identical replay (the same bytes under the same key, which
  -- the predicate below admits) must not renew the grace, or a confirm whose
  -- outcome was lost could be retried into an ever-fresh "in flight" and never
  -- park.
  updated_at                            = CASE WHEN provider_confirm_request IS NULL
                                               THEN greatest(updated_at, clock_timestamp())
                                               ELSE updated_at END
WHERE purchase_operation_id = $1::uuid
  AND (provider_confirm_request IS NULL OR provider_confirm_request = $2::jsonb)
  AND (provider_confirm_idempotency_key_sent IS NULL OR provider_confirm_idempotency_key_sent = nullif($3,''))`,
		purchaseOperationID, string(request), keySent)
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() == 0 {
		return &billing.ProtocolError{
			Code: billing.CodeOperatorReview, Status: http.StatusConflict,
			Message: "purchase operation " + purchaseOperationID + " already persisted a different confirm request, " +
				"or does not exist; a retry must present the persisted bytes",
			Rule: "MP-15", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	return nil
}

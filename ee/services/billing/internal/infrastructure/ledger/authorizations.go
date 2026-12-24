package ledger

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

const advisoryLockNamespace = "tokevo_billing:charge_event"

func (s *Store) withCharge(
	ctx context.Context,
	chargeEventID string,
	fallbackSubject string,
	fn func(ctx context.Context, t *txn, existing *billing.Authorization) error,
) (billing.Wallet, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return billing.Wallet{}, billing.ErrInternal("begin charge transaction", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()

	if _, err := tx.Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`,
		advisoryLockNamespace, chargeEventID); err != nil {
		return billing.Wallet{}, billing.ErrInternal("take charge advisory lock", err)
	}

	existing, err := readAuthorization(ctx, tx, chargeEventID)
	if err != nil {
		return billing.Wallet{}, err
	}

	lockSubject := fallbackSubject
	if existing != nil && existing.OrgPublicID != "" {
		lockSubject = existing.OrgPublicID
	}

	t := &txn{tx: tx, now: s.now()}
	if lockSubject != "" {
		w, lerr := scanWallet(tx.QueryRow(ctx,
			`SELECT `+walletRowColumns+` FROM wallets WHERE org_public_id = $1 FOR UPDATE`, lockSubject))
		switch {
		case errors.Is(lerr, pgx.ErrNoRows):
		case lerr != nil:
			return billing.Wallet{}, billing.ErrInternal("lock wallet for charge", lerr)
		default:
			t.wallet = &w
		}
	}

	if err := fn(ctx, t, existing); err != nil {
		return billing.Wallet{}, err
	}

	var out billing.Wallet
	if t.wallet != nil {
		if out, err = s.flushWallet(ctx, t); err != nil {
			return billing.Wallet{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return billing.Wallet{}, translateCommitError(err)
	}
	committed = true
	return out, nil
}

const authColumns = `charge_event_id, coalesce(wallet_id::text,''), coalesce(org_public_id,''),
	state, is_tombstone, coalesce(max_amount::text,'0'), coalesce(currency,''),
	coalesce(pricing_version,''), operation_epoch, highest_fence_seen, deadline_at,
	resolution, coalesce(execution_id,''), coalesce(client_request_id,''),
	rated_actual_known, coalesce(rated_actual::text,'0'), coalesce(customer_charge::text,'0'),
	coalesce(authorized_amount_asserted::text,'0'), coalesce(loss_kind,''),
	coalesce(loss_amount::text,'0'), coalesce(loss_estimate::text,'0'),
	coalesce(exposure_bound::text,'0'), coalesce(release_reason,''), coalesce(evidence_kind,''),
	coalesce(settlement_policy_version,''), coalesce(resolution_fence_token,0), resolved_at,
	coalesce(strand_reason,''), stranded_at, coalesce(cancel_reason,''),
	coalesce(non_contact_proof,''), cancelled_at,
	obligation_trip_breaker, obligation_alert_loss, obligation_realized_loss::text`

func readAuthorization(ctx context.Context, q pgx.Tx, chargeEventID string) (*billing.Authorization, error) {
	return scanAuthorizationRow(ctx, q, chargeEventID,
		`SELECT `+authColumns+` FROM credit_authorizations WHERE charge_event_id = $1 FOR UPDATE`)
}

func readAuthorizationUnlocked(ctx context.Context, q pgx.Tx, chargeEventID string) (*billing.Authorization, error) {
	return scanAuthorizationRow(ctx, q, chargeEventID,
		`SELECT `+authColumns+` FROM credit_authorizations WHERE charge_event_id = $1`)
}

func scanAuthorizationRow(ctx context.Context, q pgx.Tx, chargeEventID, query string) (*billing.Authorization, error) {
	a, err := scanAuthorization(q.QueryRow(ctx, query, chargeEventID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, billing.ErrInternal("read authorization", err)
	}
	allocs, err := readAllocations(ctx, q, chargeEventID)
	if err != nil {
		return nil, err
	}
	a.Allocations = allocs
	return &a, nil
}

func scanAuthorization(row pgx.Row) (billing.Authorization, error) {
	var (
		a                                                       billing.Authorization
		maxAmount, ratedActual, charge, asserted                string
		lossAmount, lossEstimate, exposure, realizedLoss        string
		resolution                                              *string
		ratedKnown                                              *bool
		lossKind, releaseReason, evidenceKind, settlementPolicy string
		fenceToken                                              int64
		resolvedAt                                              *time.Time
	)
	if err := row.Scan(
		&a.ChargeEventID, &a.WalletID, &a.OrgPublicID, &a.State, &a.IsTombstone,
		&maxAmount, &a.Currency, &a.PricingVersion, &a.OperationEpoch,
		&a.HighestFenceSeen, &a.DeadlineAt,
		&resolution, &a.ExecutionID, &a.ClientRequestID,
		&ratedKnown, &ratedActual, &charge, &asserted, &lossKind,
		&lossAmount, &lossEstimate, &exposure, &releaseReason, &evidenceKind,
		&settlementPolicy, &fenceToken, &resolvedAt,
		&a.StrandReason, &a.StrandedAt, &a.CancelReason, &a.NonContactProof, &a.CancelledAt,
		&a.Obligations.TripOverageBreaker, &a.Obligations.AlertPlatformLoss, &realizedLoss,
	); err != nil {
		return billing.Authorization{}, err
	}
	parse := func(s string) money.Amount {
		v, err := money.Parse(s)
		if err != nil {
			return 0
		}
		return v
	}
	a.MaxAmount = parse(maxAmount)
	a.Obligations.RecordRealizedLoss = parse(realizedLoss)
	if resolution != nil {
		known := ratedKnown != nil && *ratedKnown
		res := &billing.Resolution{
			Kind:                    billingcontract.SettlementResolution(*resolution),
			ExecutionID:             a.ExecutionID,
			ClientRequestID:         a.ClientRequestID,
			Currency:                a.Currency,
			PricingVersion:          a.PricingVersion,
			SettlementPolicyVersion: settlementPolicy,
			ReleaseReason:           releaseReason,
			EvidenceKind:            billingcontract.EvidenceKind(evidenceKind),
			RatedActualKnown:        known,
			RatedActual:             parse(ratedActual),
			CustomerCharge:          parse(charge),
			AuthorizedAmount:        parse(asserted),
			LossKind:                billingcontract.LossKind(lossKind),
			LossAmount:              parse(lossAmount),
			LossEstimate:            parse(lossEstimate),
			ExposureBound:           parse(exposure),
			FenceToken:              fenceToken,
		}
		if resolvedAt != nil {
			res.ResolvedAt = *resolvedAt
		}
		a.StoredResolution = res
	}
	return a, nil
}

func readAllocations(ctx context.Context, q pgx.Tx, chargeEventID string) ([]billing.Allocation, error) {
	rows, err := q.Query(ctx, `
SELECT grant_id, ordinal, amount::text
FROM authorization_allocations
WHERE charge_event_id = $1 AND released_at IS NULL
ORDER BY ordinal`, chargeEventID)
	if err != nil {
		return nil, billing.ErrInternal("read authorization allocations", err)
	}
	defer rows.Close()
	var out []billing.Allocation
	for rows.Next() {
		var a billing.Allocation
		var amt string
		if err := rows.Scan(&a.GrantID, &a.Ordinal, &amt); err != nil {
			return nil, billing.ErrInternal("scan authorization allocation", err)
		}
		v, perr := money.Parse(amt)
		if perr != nil {
			return nil, billing.ErrInvariant("LG-I2", "hold amount "+amt+" does not parse")
		}
		a.Amount = v
		out = append(out, a)
	}
	return out, rows.Err()
}

func (t *txn) advanceFence(ctx context.Context, chargeEventID string, highestAfter int64) error {
	if _, err := t.tx.Exec(ctx, `
UPDATE credit_authorizations
SET highest_fence_seen = $2, updated_at = now()
WHERE charge_event_id = $1 AND highest_fence_seen < $2`,
		chargeEventID, highestAfter); err != nil {
		return billing.ErrInternal("advance highest_fence_seen", err)
	}
	return nil
}

func resultFrom(chargeEventID string, v billing.Verdict, existing *billing.Authorization, wallet billing.Wallet) (billing.OperationResult, error) {
	state := v.Next
	if v.Refused() && existing != nil {
		state = existing.State
	}
	res := billing.OperationResult{
		ChargeEventID: chargeEventID,
		State:         state,
		Code:          v.Code,
		HTTPStatus:    v.HTTPStatus,
		Alert:         v.Alert,
		DecidedBy:     v.DecidedBy,
		StoredResult:  v.DecidedBy == billingcontract.StepStoredResult,
		NoStore:       v.CacheControlNoStore,
		Obligations:   v.Obligations(),
		Wallet:        wallet,
		Problem:       v.Rule,
	}
	if existing != nil {
		res.Allocations = existing.Allocations
		res.Currency = existing.Currency
		if existing.StoredResolution != nil {
			res.CustomerCharge = existing.StoredResolution.CustomerCharge
		}
		if state.HoldsReservation() {
			held, herr := existing.HoldTotal()
			if herr != nil {
				return billing.OperationResult{}, billing.ErrInvariant("LG-I2",
					"the authorization's hold total does not fit the money type: "+herr.Error())
			}
			res.Reserved = held
		}
	}
	return res, nil
}

func (s *Store) Authorize(ctx context.Context, cmd billing.AuthorizeCommand) (billing.OperationResult, error) {
	if cmd.ChargeEventID == "" {
		return billing.OperationResult{}, billing.ErrInvalidRequest("charge_event_id is required; billing never mints it (AZ-6)")
	}
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return billing.OperationResult{}, err
	}
	if !cmd.MaxAmount.IsPositive() {
		return billing.OperationResult{}, &billing.ProtocolError{
			Code: billingcontract.CodeNotSafelyBillable, Status: 422,
			Message: "max_amount must be positive: an authorization is a bounded risk ceiling",
			Rule:    "AZ-27",
		}
	}

	var out billing.OperationResult
	wallet, err := s.withCharge(ctx, cmd.ChargeEventID, cmd.SubjectID,
		func(ctx context.Context, t *txn, existing *billing.Authorization) error {
			verdict := billing.EvaluateOperation(billing.OperationInput{
				Op:       billingcontract.OpAuthorize,
				Existing: existing,
				AuthorizeCore: billing.AuthorizeSemanticCore(
					cmd.SubjectID, cmd.MaxAmount, cmd.Currency, cmd.PricingVersion),
				Now:            cmd.Now,
				OperationEpoch: cmd.OperationEpoch,
				ReplayHorizon:  s.retention.ReplayHorizon,
				ClockSkew:      s.retention.ClockSkew,
			})
			var rerr error
			if out, rerr = resultFrom(cmd.ChargeEventID, verdict, existing, billing.Wallet{}); rerr != nil {
				return rerr
			}
			if verdict.Refused() || existing != nil {
				return nil
			}
			return s.insertAuthorization(ctx, t, cmd, &out)
		})
	if err != nil {
		return billing.OperationResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func (s *Store) insertAuthorization(ctx context.Context, t *txn, cmd billing.AuthorizeCommand, out *billing.OperationResult) error {
	if t.wallet == nil {
		return billing.ErrUnavailable("no wallet is provisioned for this billing subject yet")
	}
	state, err := t.subjectState(ctx, t.wallet.OrgPublicID)
	if err != nil {
		return err
	}
	if !state.AdmitsPaid() {
		return billing.ErrSubjectNotAdmissible(state)
	}
	if t.wallet.Frozen() {
		return billing.ErrFrozen("wallet is frozen: " + t.wallet.FrozenReason)
	}
	if t.wallet.OutstandingDebt.IsPositive() {
		return billing.ErrInsufficient("wallet has outstanding debt of " + t.wallet.OutstandingDebt.String())
	}

	lots, err := t.loadSpendableLots(ctx, cmd.Now)
	if err != nil {
		return err
	}
	holds, err := t.activeHolds(ctx)
	if err != nil {
		return err
	}
	plan, err := billing.PlanAllocation(lots, holds, cmd.MaxAmount)
	if errors.Is(err, billing.ErrInsufficientCredit) {
		if lerr := t.loadLapsed(ctx, cmd.Now); lerr != nil {
			return lerr
		}
		available, aerr := t.wallet.Available()
		if aerr != nil {
			return billing.ErrInternal("compute available", aerr)
		}
		return billing.ErrInsufficient("available credit " + available.String() +
			" cannot cover the requested ceiling " + cmd.MaxAmount.String())
	}
	if err != nil {
		return err
	}

	if _, err := t.tx.Exec(ctx, `
INSERT INTO credit_authorizations
  (charge_event_id, wallet_id, org_public_id, state, is_tombstone,
   max_amount, currency, pricing_version, operation_epoch, create_op_id, deadline_at)
VALUES ($1, $2, $3, 'ACTIVE', false, $4::numeric, $5, $6, $7, $8, $9)`,
		cmd.ChargeEventID, t.wallet.WalletID, t.wallet.OrgPublicID,
		cmd.MaxAmount.String(), cmd.Currency, cmd.PricingVersion,
		cmd.OperationEpoch, nullIfEmpty(cmd.OpID), cmd.DeadlineAt); err != nil {
		return translateCommitError(err)
	}

	var held money.Amount
	for _, alloc := range plan {
		if _, err := t.tx.Exec(ctx, `
INSERT INTO authorization_allocations (charge_event_id, grant_id, wallet_id, ordinal, amount)
VALUES ($1, $2, $3, $4, $5::numeric)`,
			cmd.ChargeEventID, alloc.GrantID, t.wallet.WalletID, alloc.Ordinal, alloc.Amount.String()); err != nil {
			return translateCommitError(err)
		}
		if held, err = money.Add(held, alloc.Amount); err != nil {
			return billing.ErrInternal("hold total overflowed", err)
		}
	}
	if t.dResAuth, err = money.Add(t.dResAuth, held); err != nil {
		return billing.ErrInternal("reserved delta overflowed", err)
	}
	out.Allocations = plan
	out.Reserved = held
	out.Currency = cmd.Currency
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (t *txn) subjectState(ctx context.Context, subjectID string) (billing.SubjectState, error) {
	var state billing.SubjectState
	err := t.tx.QueryRow(ctx,
		`SELECT state FROM billing_subjects WHERE billing_subject_id = $1`, subjectID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", billing.ErrUnavailable(
			"no lifecycle projection exists for billing subject " + subjectID +
				"; admission cannot proceed on an unknown subject state")
	}
	if err != nil {
		return "", billing.ErrInternal("read subject state", err)
	}
	return state, nil
}

func (t *txn) releaseHolds(ctx context.Context, chargeEventID string, allocations []billing.Allocation, spend money.Amount) ([]billing.Allocation, error) {
	ordered := make([]billing.Allocation, len(allocations))
	copy(ordered, allocations)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Ordinal < ordered[j].Ordinal })

	remaining := spend
	var spent []billing.Allocation
	for _, alloc := range ordered {
		if remaining.IsPositive() {
			take := money.Min(alloc.Amount, remaining)
			spent = append(spent, billing.Allocation{GrantID: alloc.GrantID, Ordinal: alloc.Ordinal, Amount: take})
			var err error
			if remaining, err = money.Sub(remaining, take); err != nil {
				return nil, billing.ErrInternal("capture remainder underflowed", err)
			}
		}
	}
	if remaining.IsPositive() {
		return nil, billing.ErrInvariant("AZ-I5",
			"customer_charge exceeds the grant-allocated hold by "+remaining.String())
	}

	if _, err := t.tx.Exec(ctx, `
UPDATE authorization_allocations SET released_at = now()
WHERE charge_event_id = $1 AND released_at IS NULL`, chargeEventID); err != nil {
		return nil, billing.ErrInternal("release holds", err)
	}
	var total money.Amount
	for _, alloc := range allocations {
		var err error
		if total, err = money.Add(total, alloc.Amount); err != nil {
			return nil, billing.ErrInternal("hold total overflowed", err)
		}
	}
	var err error
	if t.dResAuth, err = money.Sub(t.dResAuth, total); err != nil {
		return nil, billing.ErrInternal("reserved delta underflowed", err)
	}
	return spent, nil
}

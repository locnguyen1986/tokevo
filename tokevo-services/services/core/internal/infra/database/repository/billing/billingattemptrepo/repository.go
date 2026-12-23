package billingattemptrepo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"tokevo/contract/billingcontract"
	"tokevo/contract/dbutil"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/infra/database/dbschema"
	"tokevo/core/internal/infra/database/transaction"
)

type PostgresRepository struct {
	db *transaction.Database
}

var (
	_ billingattempt.Repository         = (*PostgresRepository)(nil)
	_ billingattempt.ProviderRepository = (*PostgresRepository)(nil)
)

func NewPostgresRepository(db *transaction.Database) *PostgresRepository {
	return &PostgresRepository{db: db}
}

func (r *PostgresRepository) conn(ctx context.Context) *gorm.DB {
	return r.db.GetTx(ctx).WithContext(ctx)
}

func (r *PostgresRepository) inTransaction(ctx context.Context) bool {
	return r.db.GetTx(ctx) != r.db.GetTx(context.Background())
}

func (r *PostgresRepository) Insert(ctx context.Context, a *billingattempt.Attempt) error {
	if a == nil {
		return fmt.Errorf("billingattemptrepo: nil attempt")
	}
	if err := a.Validate(); err != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			"billing attempt is not well formed",
			err,
			"9f1c53a8-4d7e-4a02-8b16-2c95e7d4f831")
	}
	if !billingattempt.IsBornState(a.State) {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			fmt.Sprintf("an attempt is born CREATED or LIMIT_RESERVED, not %s (AT-6)", a.State),
			nil,
			"3b7d92e1-6c48-4f05-a9d3-71e2c8b45f60")
	}

	row := dbschema.DtoEBillingAttempt(a)
	if err := r.conn(ctx).Create(&row).Error; err != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to insert billing attempt",
			err,
			"c48e1f07-95b2-4d6a-83c1-0fa7b62d95e4")
	}
	return nil
}

func (r *PostgresRepository) Get(ctx context.Context, executionID uuid.UUID) (*billingattempt.Attempt, error) {
	var row dbschema.BillingAttempt
	err := r.conn(ctx).Where("execution_id = ?", executionID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, billingattempt.ErrNotFound
	}
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to read billing attempt",
			err,
			"7a29d5c3-8e14-4b70-9f6d-25c1e8a43b09")
	}
	out := row.EtoD()
	return &out, nil
}

func (r *PostgresRepository) Apply(ctx context.Context, t billingattempt.Transition) (billingattempt.TransitionOutcome, error) {
	if err := t.Validate(); err != nil {
		return "", err
	}

	fromStates := make([]string, 0, len(t.From))
	for _, s := range t.From {
		fromStates = append(fromStates, string(s))
	}

	updates := map[string]any{
		"state":            string(t.To),
		"state_changed_at": gorm.Expr("now()"),
		"updated_at":       gorm.Expr("now()"),
	}
	if t.AuthorizedAmount != nil {
		updates["authorized_amount"] = *t.AuthorizedAmount
	}
	if t.StaleAfter != nil {
		updates["stale_after"] = *t.StaleAfter
	}
	if t.EvidenceWindowUntil != nil {
		updates["evidence_window_until"] = *t.EvidenceWindowUntil
	}
	if t.ProviderFirstContactAt != nil {
		updates["provider_first_contact_at"] = *t.ProviderFirstContactAt
	}
	if t.LastError != "" {
		updates["last_error"] = t.LastError
	}
	if t.ClearCompensation {
		updates["compensation_attempts"] = 0
		updates["compensation_next_at"] = nil
	}
	if t.SetStrandPending {
		updates["strand_pending"] = true
	}
	if t.CompensationNextAt != nil {
		updates["compensation_next_at"] = *t.CompensationNextAt
	}
	if t.SetFenceToken != nil {
		updates["settlement_fence_token"] = *t.SetFenceToken
		updates["settlement_owner"] = nil
		updates["settlement_lease_until"] = nil
	}

	q := r.conn(ctx).
		Model(&dbschema.BillingAttempt{}).
		Where("execution_id = ? AND state IN ?", t.ExecutionID, fromStates)
	if t.HeldFenceToken != nil {
		q = q.Where("settlement_fence_token = ?", *t.HeldFenceToken)
	}
	if t.RequireNoCompensationClaim {
		q = q.Where("compensation_claimed_at IS NULL")
	}

	res := q.Updates(updates)
	if res.Error != nil {
		return "", platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			fmt.Sprintf("failed to transition billing attempt to %s", t.To),
			res.Error,
			"1d63b8f4-7a25-4c91-b0e8-96f2d5c14a73")
	}
	if res.RowsAffected > 0 {
		return billingattempt.OutcomeApplied, nil
	}

	current, err := r.Get(ctx, t.ExecutionID)
	if err != nil {
		return "", err
	}

	if t.RequireNoCompensationClaim && current.CompensationClaimed() {
		return "", fmt.Errorf("%w: %w: attempt %s is claimed for compensation by %s",
			billingattempt.ErrStateConflict, billingattempt.ErrCompensationClaimed,
			t.ExecutionID, ownerOf(current))
	}

	if t.HeldFenceToken != nil && current.SettlementFenceToken != *t.HeldFenceToken {
		return "", fmt.Errorf("%w: attempt %s is at fence %d, this worker holds %d",
			billingattempt.ErrFenceLost, t.ExecutionID,
			current.SettlementFenceToken, *t.HeldFenceToken)
	}
	if current.State == t.To {
		return billingattempt.OutcomeAlreadyAtTarget, nil
	}
	return "", fmt.Errorf("%w: attempt %s is %s, the transition to %s allows only %v",
		billingattempt.ErrStateConflict, t.ExecutionID, current.State, t.To, t.From)
}

func (r *PostgresRepository) ClaimFence(ctx context.Context, c billingattempt.FenceClaim) (bool, error) {
	if err := c.Validate(); err != nil {
		return false, err
	}

	claimable := make([]string, 0, 4)
	for _, s := range billingcontract.FenceClaimableStates() {
		claimable = append(claimable, string(s))
	}

	res := r.conn(ctx).
		Model(&dbschema.BillingAttempt{}).
		Where("execution_id = ?", c.ExecutionID).
		Where("state IN ?", claimable).
		Where("(settlement_lease_until IS NULL OR settlement_lease_until < ?)", c.Now).
		Where("settlement_fence_token < ?", c.NewToken).
		Updates(map[string]any{
			"settlement_fence_token": c.NewToken,
			"settlement_owner":       c.OwnerID,
			"settlement_lease_until": c.LeaseUntil,
			"updated_at":             gorm.Expr("now()"),
		})
	if res.Error != nil {
		return false, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to claim the settlement fence",
			res.Error,
			"5e8c1a97-3f64-4b20-8d75-c1e93b47f206")
	}
	return res.RowsAffected > 0, nil
}

func (r *PostgresRepository) ClaimForCompensation(ctx context.Context, c billingattempt.CompensationClaim) ([]billingattempt.Attempt, error) {
	if err := c.Validate(); err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			"invalid compensation claim",
			err,
			"5a30f7c8-1b46-4d29-9e07-c8b512746af3")
	}
	limit := c.Limit
	if limit <= 0 {
		limit = 100
	}

	var rows []dbschema.BillingAttempt
	err := r.conn(ctx).Raw(`
		WITH claimable AS (
		    SELECT execution_id
		    FROM billing_attempts
		    WHERE state IN ('CREATED', 'LIMIT_RESERVED', 'ADMITTED')
		      AND created_at < ?
		      AND (compensation_next_at IS NULL OR compensation_next_at <= ?)
		    ORDER BY created_at ASC
		    LIMIT ?
		    FOR UPDATE SKIP LOCKED
		)
		UPDATE billing_attempts a
		   SET compensation_claimed_at = COALESCE(a.compensation_claimed_at, ?),
		       compensation_owner      = ?,
		       compensation_next_at    = ?,
		       updated_at              = now()
		  FROM claimable
		 WHERE a.execution_id = claimable.execution_id
		RETURNING a.*`,
		c.Now.Add(-c.MinAge),
		c.Now,
		limit,
		c.Now,
		c.OwnerID,
		c.Now.Add(c.Lease),
	).Scan(&rows).Error
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to claim attempts for compensation",
			err,
			"b7f24d19-8c53-4e06-a2b8-40d15e9c7f3a")
	}
	return toDomain(rows), nil
}

func (r *PostgresRepository) ClaimOneForCompensation(
	ctx context.Context,
	executionID uuid.UUID,
	c billingattempt.AttemptClaim,
) (*billingattempt.Attempt, bool, error) {
	if err := c.Validate(); err != nil {
		return nil, false, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			"invalid single-attempt compensation claim",
			err,
			"6d4a17c9-53b2-4e08-91f7-8c20e5b3d746")
	}

	var rows []dbschema.BillingAttempt
	err := r.conn(ctx).Raw(`
		UPDATE billing_attempts
		   SET compensation_claimed_at = COALESCE(compensation_claimed_at, ?),
		       compensation_owner      = COALESCE(compensation_owner, ?),
		       compensation_next_at    = ?,
		       updated_at              = now()
		 WHERE execution_id = ?
		   AND state IN ('CREATED', 'LIMIT_RESERVED', 'ADMITTED')
		RETURNING *`,
		c.Now, c.OwnerID, c.Now.Add(c.Lease), executionID,
	).Scan(&rows).Error
	if err != nil {
		return nil, false, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to claim an attempt for compensation",
			err,
			"a92f5b71-4c68-4d03-b5e9-27013a8cf64d")
	}
	if len(rows) == 1 {
		out := rows[0].EtoD()
		return &out, true, nil
	}

	current, err := r.Get(ctx, executionID)
	if err != nil {
		return nil, false, err
	}
	return current, false, nil
}

func (r *PostgresRepository) ClaimStrandRetries(ctx context.Context, c billingattempt.CompensationClaim) ([]billingattempt.Attempt, error) {
	if err := c.Validate(); err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			"invalid strand-retry claim",
			err,
			"9c14e0b5-6a37-4f82-b1d9-402e75c8a36f")
	}
	limit := c.Limit
	if limit <= 0 {
		limit = 100
	}

	var rows []dbschema.BillingAttempt
	err := r.conn(ctx).Raw(`
		WITH claimable AS (
		    SELECT execution_id
		    FROM billing_attempts
		    WHERE strand_pending
		      AND state = 'UNCERTAIN'
		      AND (compensation_next_at IS NULL OR compensation_next_at <= ?)
		    ORDER BY compensation_next_at ASC NULLS FIRST
		    LIMIT ?
		    FOR UPDATE SKIP LOCKED
		)
		UPDATE billing_attempts a
		   SET compensation_owner   = ?,
		       compensation_next_at = ?,
		       updated_at           = now()
		  FROM claimable
		 WHERE a.execution_id = claimable.execution_id
		RETURNING a.*`,
		c.Now, limit, c.OwnerID, c.Now.Add(c.Lease),
	).Scan(&rows).Error
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to claim strand retries",
			err,
			"3f82d915-7c40-4ba6-98e1-6d27058bc4a1")
	}
	return toDomain(rows), nil
}

func (r *PostgresRepository) DischargeStrandObligation(ctx context.Context, executionID uuid.UUID) error {
	res := r.conn(ctx).
		Model(&dbschema.BillingAttempt{}).
		Where("execution_id = ?", executionID).
		Updates(map[string]any{
			"strand_pending":       false,
			"compensation_next_at": nil,
			"updated_at":           gorm.Expr("now()"),
		})
	if res.Error != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to discharge the strand obligation",
			res.Error,
			"7e04a2c6-9b58-4137-82fd-15c3e07b94da")
	}
	if res.RowsAffected == 0 {
		return billingattempt.ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) ListStale(ctx context.Context, now time.Time, limit int) ([]billingattempt.Attempt, error) {
	if limit <= 0 {
		limit = 100
	}
	staleable := []string{
		string(billingcontract.AttemptDispatching),
		string(billingcontract.AttemptProviderAccepted),
	}

	var rows []dbschema.BillingAttempt
	err := r.conn(ctx).
		Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
		Where("state IN ?", staleable).
		Where("stale_after IS NOT NULL AND stale_after <= ?", now).
		Order("stale_after ASC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to list stale billing attempts",
			err,
			"e2a95c48-1b73-4d6f-90c5-8fd37b129e04")
	}
	return toDomain(rows), nil
}

func (r *PostgresRepository) ListFinalizable(ctx context.Context, now time.Time, limit int) ([]billingattempt.Attempt, error) {
	if limit <= 0 {
		limit = 100
	}
	finalizable := make([]string, 0, len(billingcontract.FenceClaimableStates()))
	for _, s := range billingcontract.FenceClaimableStates() {
		if s == billingcontract.AttemptDispatching {
			continue
		}
		finalizable = append(finalizable, string(s))
	}

	var rows []dbschema.BillingAttempt
	err := r.conn(ctx).
		Where("state IN ?", finalizable).
		Where("settlement_lease_until IS NULL OR settlement_lease_until < ?", now).
		Where("state = ? OR (stale_after IS NOT NULL AND stale_after <= ?)",
			string(billingcontract.AttemptUncertain), now).
		Order("state_changed_at ASC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to list finalizable billing attempts",
			err,
			"3f8b16c0-4d2a-4b57-9e11-0c7a5d938e62")
	}
	return toDomain(rows), nil
}

func (r *PostgresRepository) CountUncertain(ctx context.Context) (int64, error) {
	var n int64
	err := r.conn(ctx).
		Model(&dbschema.BillingAttempt{}).
		Where("state = ?", string(billingcontract.AttemptUncertain)).
		Count(&n).Error
	if err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to count uncertain billing attempts",
			err,
			"8f52d3b1-06a7-4e94-bc28-741e0ad596f3")
	}
	return n, nil
}

func (r *PostgresRepository) CountUnfinished(ctx context.Context) (int64, error) {
	var total int64
	for _, group := range unfinishedStateGroups {
		var n int64
		err := r.conn(ctx).
			Model(&dbschema.BillingAttempt{}).
			Where("state IN ?", group).
			Count(&n).Error
		if err != nil {
			return 0, platformerrors.NewError(ctx,
				platformerrors.LayerRepository,
				platformerrors.ErrorTypeInternal,
				"failed to count unfinished billing attempts",
				err,
				"3d6b9c17-5f42-4a08-91be-7c0d24e8af35")
		}
		total += n
	}
	return total, nil
}

var unfinishedStateGroups = [][]string{
	{
		string(billingcontract.AttemptCreated),
		string(billingcontract.AttemptLimitReserved),
		string(billingcontract.AttemptAdmitted),
	},
	{
		string(billingcontract.AttemptDispatching),
		string(billingcontract.AttemptProviderAccepted),
		string(billingcontract.AttemptSettling),
	},
	{
		string(billingcontract.AttemptUncertain),
	},
}

func (r *PostgresRepository) RecordCompensationFailure(ctx context.Context, executionID uuid.UUID, reason string, nextAttemptAt time.Time) error {
	res := r.conn(ctx).
		Model(&dbschema.BillingAttempt{}).
		Where("execution_id = ?", executionID).
		Updates(map[string]any{
			"compensation_attempts": gorm.Expr("compensation_attempts + 1"),
			"compensation_next_at":  nextAttemptAt,
			"last_error":            truncateError(reason),
			"updated_at":            gorm.Expr("now()"),
		})
	if res.Error != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to record a compensation failure",
			res.Error,
			"6c31e8b7-42a9-4f05-83d6-1975cba24e83")
	}
	if res.RowsAffected == 0 {
		return billingattempt.ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) AppendProvider(ctx context.Context, p *billingattempt.ProviderAttempt) (int, error) {
	if p == nil {
		return 0, fmt.Errorf("billingattemptrepo: nil provider attempt")
	}
	if err := p.Validate(); err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			"provider attempt is not well formed",
			err,
			"0a5d7e29-6b14-4c83-9f27-e8b143d059c6")
	}

	if !r.inTransaction(ctx) {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"AppendProvider must run inside a transaction: it serialises child_seq allocation "+
				"against concurrent fallbacks by locking the parent attempt, and outside a "+
				"transaction that lock is released before the insert",
			nil,
			"2c95a740-8e13-46bf-b0d7-5f18e34c9a62")
	}

	var locked struct {
		ExecutionID string
		State       string
	}
	if err := r.conn(ctx).Raw(
		`SELECT execution_id, state FROM billing_attempts WHERE execution_id = ? FOR UPDATE`,
		p.ExecutionID,
	).Scan(&locked).Error; err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to lock the parent attempt before appending a provider child",
			err,
			"b6e15c83-27d4-4901-a5f8-3ce07249b1d5")
	}
	if locked.ExecutionID == "" {
		return 0, billingattempt.ErrNotFound
	}
	if !childAppendable(billingcontract.AttemptState(locked.State)) {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			fmt.Sprintf("attempt %s is %s, which admits no provider child: a child records a "+
				"provider call, and one appended here would be an interaction the settlement "+
				"either never accounts for or has already closed (AT-13, AT-15)",
				p.ExecutionID, locked.State),
			billingattempt.ErrStateConflict,
			"e17c4b95-8a26-4f30-b7d1-92c605e84a3f")
	}

	snapshot := p.PricingSnapshot
	if len(snapshot) == 0 {
		snapshot = []byte(`{}`)
	}

	var seq int
	err := r.conn(ctx).Raw(`
		INSERT INTO billing_attempt_providers
		    (execution_id, child_seq, state, provider_request_key,
		     provider_key, provider_model, provider_request_id,
		     pricing_version, pricing_snapshot, evidence_kind, rated_actual_known,
		     rated_actual, billable, outcome, prompt_tokens, completion_tokens, started_at,
		     call_lease_until, call_owner)
		VALUES (
		    ?,
		    COALESCE((SELECT MAX(child_seq) + 1 FROM billing_attempt_providers WHERE execution_id = ?), 0),
		    ?, ?, ?, ?, ?, ?, CAST(? AS jsonb), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING child_seq`,
		p.ExecutionID, p.ExecutionID,
		string(p.State), p.RequestKey,
		p.ProviderKey, p.ProviderModel, p.ProviderRequestID,
		p.PricingVersion, string(snapshot), string(p.EvidenceKind), p.RatedActualKnown,
		p.RatedActual, p.Billable, p.Outcome, p.PromptTokens, p.CompletionTokens,
		p.StartedAt,
		p.CallLeaseUntil, p.CallOwner,
	).Scan(&seq).Error
	if err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to append a provider attempt",
			err,
			"4f92c1a8-5d36-47b0-8e94-2c73bd85fa1e")
	}
	p.ChildSeq = seq
	return seq, nil
}

func (r *PostgresRepository) ClaimStaleProviderCall(
	ctx context.Context,
	c billingattempt.ProviderCallClaim,
) (*billingattempt.ProviderAttempt, bool, error) {
	if err := c.Validate(); err != nil {
		return nil, false, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			"invalid provider-call claim",
			err,
			"0b7e34a1-95c6-4d28-8f10-63a274e5c9db")
	}

	var rows []dbschema.BillingAttemptProvider
	err := r.conn(ctx).Raw(`
		UPDATE billing_attempt_providers
		   SET call_lease_until = ?,
		       call_owner       = ?
		 WHERE execution_id = ?
		   AND state = 'DISPATCHING'
		   AND provider_key = ?
		   AND provider_request_key IS NOT NULL
		   AND (call_lease_until IS NULL OR call_lease_until <= ?)
		RETURNING *`,
		c.Now.Add(c.Lease), c.OwnerID, c.ExecutionID, c.ProviderKey, c.Now,
	).Scan(&rows).Error
	if err != nil {
		return nil, false, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to claim a stale provider call",
			err,
			"7c53e8b0-2a94-4f61-b3d7-18e0642cf95a")
	}
	if len(rows) != 1 {
		return nil, false, nil
	}
	out := rows[0].EtoD()
	return &out, true, nil
}

func (r *PostgresRepository) RecordProviderOutcome(ctx context.Context, o billingattempt.ProviderOutcome) error {
	if err := o.Validate(); err != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			"invalid provider outcome",
			err,
			"c07a4b91-3e58-42fd-b6c1-70d914e8a52b")
	}

	updates := map[string]any{
		"state":       string(o.State),
		"finished_at": o.At,
	}
	if o.ProviderRequestID != nil {
		updates["provider_request_id"] = *o.ProviderRequestID
	}
	if o.Outcome != "" {
		updates["outcome"] = o.Outcome
	}

	res := r.conn(ctx).
		Model(&dbschema.BillingAttemptProvider{}).
		Where("execution_id = ? AND child_seq = ? AND state = ?",
			o.ExecutionID, o.ChildSeq, string(billingattempt.ProviderDispatching)).
		Updates(updates)
	if res.Error != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to record a provider outcome",
			res.Error,
			"41d6b8ea-25c7-4f93-a018-6be5c7139d4f")
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("billingattemptrepo: no DISPATCHING provider child %d for attempt %s "+
			"(already resolved, or never opened)", o.ChildSeq, o.ExecutionID)
	}
	return nil
}

func (r *PostgresRepository) ListProviders(ctx context.Context, executionID uuid.UUID) ([]billingattempt.ProviderAttempt, error) {
	var rows []dbschema.BillingAttemptProvider
	err := r.conn(ctx).
		Where("execution_id = ?", executionID).
		Order("child_seq ASC").
		Find(&rows).Error
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to list provider attempts",
			err,
			"2d61b94f-7c08-4a35-91e6-583fbc207d4a")
	}
	out := make([]billingattempt.ProviderAttempt, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].EtoD())
	}
	return out, nil
}

func childAppendable(s billingcontract.AttemptState) bool {
	switch s {
	case billingcontract.AttemptAdmitted,
		billingcontract.AttemptDispatching,
		billingcontract.AttemptProviderAccepted:
		return true
	default:
		return false
	}
}

func ownerOf(a *billingattempt.Attempt) string {
	if a == nil || a.CompensationOwner == nil || *a.CompensationOwner == "" {
		return "(unnamed worker)"
	}
	return *a.CompensationOwner
}

func toDomain(rows []dbschema.BillingAttempt) []billingattempt.Attempt {
	out := make([]billingattempt.Attempt, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].EtoD())
	}
	return out
}

const maxLastErrorBytes = 2000

func truncateError(s string) string {
	cut := dbutil.TruncateText(s, maxLastErrorBytes)
	if len(s) > maxLastErrorBytes {
		cut += " …(truncated)"
	}
	return cut
}

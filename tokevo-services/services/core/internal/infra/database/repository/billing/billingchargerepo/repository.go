package billingchargerepo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"tokevo/contract/dbutil"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/infra/database/dbschema"
	"tokevo/core/internal/infra/database/transaction"
)

type PostgresRepository struct {
	db *transaction.Database
}

var _ billingcharge.Repository = (*PostgresRepository)(nil)

func NewPostgresRepository(db *transaction.Database) *PostgresRepository {
	return &PostgresRepository{db: db}
}

func (r *PostgresRepository) conn(ctx context.Context) *gorm.DB {
	return r.db.GetTx(ctx).WithContext(ctx)
}

const maxLastErrorBytes = 2000

func truncate(s string) string {
	return dbutil.TruncateText(s, maxLastErrorBytes)
}

func (r *PostgresRepository) Append(ctx context.Context, row billingcharge.Row) error {
	if err := row.Validate(); err != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			"refusing to store an undeliverable resolution envelope",
			err,
			"7c1e4a92-5b83-4f26-8d47-a0b2e93f61c5")
	}
	envelope, err := json.Marshal(row.Envelope)
	if err != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to encode the resolution envelope",
			err,
			"1a5c9f34-6d21-4e8b-b70f-3c92d5e84a16")
	}
	rec := dbschema.BillingChargeOutbox{
		ExecutionID:      row.ExecutionID,
		ChargeEventID:    row.ChargeEventID,
		BillingSubjectID: row.BillingSubjectID,
		Resolution:       string(row.Resolution),
		Envelope:         envelope,
		FenceToken:       row.FenceToken,
		NextAttemptAt:    row.NextAttemptAt,
		CreatedAt:        row.CreatedAt,
	}
	res := r.conn(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "execution_id"}}, DoNothing: true}).
		Create(&rec)
	if res.Error != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to append the resolution envelope",
			res.Error,
			"b8f27d05-3e64-49a1-95c8-6d10ba4f7e32")
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("%w: execution %s", billingcharge.ErrAlreadyQueued, row.ExecutionID)
	}
	return nil
}

func (r *PostgresRepository) ClaimBatch(ctx context.Context, owner string, now, until time.Time, limit int) ([]billingcharge.Row, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows []dbschema.BillingChargeOutbox
	err := r.conn(ctx).Raw(`
WITH due AS (
    SELECT execution_id
    FROM billing_charge_outbox
    WHERE dispatched_at IS NULL
      AND dead_lettered_at IS NULL
      AND next_attempt_at <= ?
      AND (claim_until IS NULL OR claim_until < ?)
    ORDER BY next_attempt_at ASC
    LIMIT ?
    FOR UPDATE SKIP LOCKED
)
UPDATE billing_charge_outbox o
   SET claimed_by = ?,
       claim_until = ?,
       claim_generation = o.claim_generation + 1
  FROM due
 WHERE o.execution_id = due.execution_id
RETURNING o.*`, now, now, limit, owner, until).Scan(&rows).Error
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to claim a charge-outbox batch",
			err,
			"4d93e17a-8c50-42bf-9e63-15a7c0b82d94")
	}
	out := make([]billingcharge.Row, 0, len(rows))
	for i := range rows {
		row, derr := rows[i].EtoD()
		if derr != nil {
			if _, dlErr := r.DeadLetter(ctx, rows[i].ExecutionID, rows[i].ClaimGeneration,
				"the stored envelope cannot be decoded: "+derr.Error(), now); dlErr != nil {
				return nil, dlErr
			}
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func (r *PostgresRepository) MarkDelivered(ctx context.Context, executionID uuid.UUID, generation int64, at time.Time) (bool, error) {
	res := r.conn(ctx).
		Model(&dbschema.BillingChargeOutbox{}).
		Where("execution_id = ? AND claim_generation = ? AND dispatched_at IS NULL", executionID, generation).
		Updates(map[string]any{
			"dispatched_at": at,
			"claimed_by":    nil,
			"claim_until":   nil,
			"last_error":    "",
		})
	if res.Error != nil {
		return false, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to mark a resolution delivered",
			res.Error,
			"9e2b7c41-0a68-4d35-8f19-c53d7a06b8e2")
	}
	return res.RowsAffected == 1, nil
}

func (r *PostgresRepository) RecordFailure(ctx context.Context, executionID uuid.UUID, generation int64, reason string, nextAttemptAt time.Time) (bool, error) {
	res := r.conn(ctx).
		Model(&dbschema.BillingChargeOutbox{}).
		Where("execution_id = ? AND claim_generation = ? AND dispatched_at IS NULL AND dead_lettered_at IS NULL",
			executionID, generation).
		Updates(map[string]any{
			"attempts":        gorm.Expr("attempts + 1"),
			"next_attempt_at": nextAttemptAt,
			"last_error":      truncate(reason),
			"claimed_by":      nil,
			"claim_until":     nil,
		})
	if res.Error != nil {
		return false, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to record a resolution delivery failure",
			res.Error,
			"c07a5f38-2b91-4e64-a8d5-71e3b092c4f6")
	}
	return res.RowsAffected == 1, nil
}

func (r *PostgresRepository) DeadLetter(ctx context.Context, executionID uuid.UUID, generation int64, reason string, at time.Time) (bool, error) {
	if reason == "" {
		reason = "dead-lettered with no reason recorded"
	}
	res := r.conn(ctx).
		Model(&dbschema.BillingChargeOutbox{}).
		Where("execution_id = ? AND claim_generation = ? AND dispatched_at IS NULL AND dead_lettered_at IS NULL",
			executionID, generation).
		Updates(map[string]any{
			"dead_lettered_at":   at,
			"dead_letter_reason": truncate(reason),
			"claimed_by":         nil,
			"claim_until":        nil,
			"claim_generation":   gorm.Expr("claim_generation + 1"),
		})
	if res.Error != nil {
		return false, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to dead-letter a resolution",
			res.Error,
			"5b8d3e70-9c14-4a26-bf85-2d70e9a13c48")
	}
	return res.RowsAffected == 1, nil
}

func (r *PostgresRepository) Get(ctx context.Context, executionID uuid.UUID) (*billingcharge.Row, error) {
	var rec dbschema.BillingChargeOutbox
	err := r.conn(ctx).Where("execution_id = ?", executionID).Take(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to read a resolution envelope",
			err,
			"e14f6a09-7d52-4b83-9c60-8a25f7d14b30")
	}
	row, derr := rec.EtoD()
	if derr != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"the stored resolution envelope cannot be decoded",
			derr,
			"2f9c1b86-4a37-4d50-8e92-b0d63a71f5c8")
	}
	return &row, nil
}

func (r *PostgresRepository) Requeue(ctx context.Context, executionID uuid.UUID, at time.Time) (bool, error) {
	res := r.conn(ctx).
		Model(&dbschema.BillingChargeOutbox{}).
		Where("execution_id = ? AND dead_lettered_at IS NOT NULL AND dispatched_at IS NULL", executionID).
		Updates(map[string]any{
			"dead_lettered_at":   nil,
			"dead_letter_reason": "",
			"attempts":           0,
			"next_attempt_at":    at,
			"claimed_by":         nil,
			"claim_until":        nil,
		})
	if res.Error != nil {
		return false, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to requeue a dead-lettered resolution",
			res.Error,
			"7a04c39d-1e58-4b62-95f7-3c80d6b21ae4")
	}
	return res.RowsAffected == 1, nil
}

func (r *PostgresRepository) PendingCount(ctx context.Context) (int64, error) {
	var n int64
	err := r.conn(ctx).
		Model(&dbschema.BillingChargeOutbox{}).
		Where("dispatched_at IS NULL AND dead_lettered_at IS NULL").
		Count(&n).Error
	if err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to count the charge-outbox backlog",
			err,
			"3c72b5e1-8f46-40d9-a153-6e2b90d84fa7")
	}
	return n, nil
}

func (r *PostgresRepository) OldestPendingAge(ctx context.Context, now time.Time) (time.Duration, error) {
	var oldest sql.NullTime
	err := r.conn(ctx).
		Model(&dbschema.BillingChargeOutbox{}).
		Where("dispatched_at IS NULL AND dead_lettered_at IS NULL").
		Select("MIN(created_at)").
		Scan(&oldest).Error
	if err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to read the oldest outstanding resolution",
			err,
			"8d51a27c-6b09-4e34-bf78-a2c46d9013eb")
	}
	if !oldest.Valid {
		return 0, nil
	}
	age := now.Sub(oldest.Time)
	if age < 0 {
		return 0, nil
	}
	return age, nil
}

func (r *PostgresRepository) DeadLetterCount(ctx context.Context) (int64, error) {
	var n int64
	err := r.conn(ctx).
		Model(&dbschema.BillingChargeOutbox{}).
		Where("dead_lettered_at IS NOT NULL").
		Count(&n).Error
	if err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to count dead-lettered resolutions",
			err,
			"6e39f84b-2d17-4c05-8a93-71b5c0e24d68")
	}
	return n, nil
}

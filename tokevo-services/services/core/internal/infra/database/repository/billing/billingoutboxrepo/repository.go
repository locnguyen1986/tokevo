package billingoutboxrepo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"tokevo/contract/dbutil"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billingoutbox"
	"tokevo/core/internal/infra/database/dbschema"
	"tokevo/core/internal/infra/database/transaction"
)

const billingOutboxDispatchLockID int64 = 0x746B_6269_6C6C

type PostgresRepository struct {
	db *transaction.Database
}

var (
	_ billingoutbox.Repository       = (*PostgresRepository)(nil)
	_ billingoutbox.VersionAllocator = (*PostgresRepository)(nil)
)

func NewPostgresRepository(db *transaction.Database) *PostgresRepository {
	return &PostgresRepository{db: db}
}

func (r *PostgresRepository) conn(ctx context.Context) *gorm.DB {
	return r.db.GetTx(ctx).WithContext(ctx)
}

func (r *PostgresRepository) Next(ctx context.Context, billingSubjectID string) (uint64, error) {
	if err := billingoutbox.ValidateSubject(billingSubjectID); err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			"cannot allocate a subject version for a malformed billing subject",
			err,
			"cb4e7a13-9d25-4086-bf71-3e0a29c5d846")
	}

	var version uint64
	err := r.conn(ctx).Raw(`
		INSERT INTO billing_subject_versions (billing_subject_id, version, updated_at)
		VALUES (?, 1, now())
		ON CONFLICT (billing_subject_id) DO UPDATE
		    SET version = billing_subject_versions.version + 1
		RETURNING version`, billingSubjectID).Scan(&version).Error
	if err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to allocate a monotone subject version",
			err,
			"7d18f5b2-3c69-4a40-95e7-b2841de60c39")
	}
	if version == 0 {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			fmt.Sprintf("subject version allocation for %s returned 0", billingSubjectID),
			nil,
			"f052c8a6-4b71-49d3-8e05-6a1937bd2c74")
	}
	return version, nil
}

func (r *PostgresRepository) Append(ctx context.Context, e *billingoutbox.Event) error {
	if e == nil {
		return fmt.Errorf("billingoutboxrepo: nil event")
	}
	row := dbschema.BillingOutbox{
		EventID:          e.EventID,
		Kind:             string(e.Kind),
		BillingSubjectID: e.BillingSubjectID,
		SubjectVersion:   e.SubjectVersion,
		Payload:          datatypes.JSON(e.Payload),
		Attempts:         e.Attempts,
		NextAttemptAt:    e.NextAttemptAt,
		LastError:        e.LastError,
		CreatedAt:        e.CreatedAt,
		DispatchedAt:     e.DispatchedAt,
	}
	if err := r.conn(ctx).Create(&row).Error; err != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			fmt.Sprintf("failed to enqueue billing lifecycle event %s", e.Kind),
			err,
			"3a6c92e5-7f18-4b53-a0d9-c4157be82d60")
	}
	return nil
}

func (r *PostgresRepository) ClaimBatch(ctx context.Context, now time.Time, limit int) ([]billingoutbox.Event, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows []dbschema.BillingOutbox
	err := r.conn(ctx).
		Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
		Where("dispatched_at IS NULL AND next_attempt_at <= ?", now).
		Order("id ASC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to claim pending billing lifecycle events",
			err,
			"9e2b47c0-6d31-4a85-b7f2-08c53de19a4b")
	}
	out := make([]billingoutbox.Event, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].EtoD())
	}
	return out, nil
}

func (r *PostgresRepository) MarkDispatched(ctx context.Context, eventID uuid.UUID, at time.Time) error {
	res := r.conn(ctx).
		Model(&dbschema.BillingOutbox{}).
		Where("event_id = ? AND dispatched_at IS NULL", eventID).
		Updates(map[string]any{
			"dispatched_at": at,
			"last_error":    "",
		})
	if res.Error != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to mark a billing lifecycle event dispatched",
			res.Error,
			"5c0f8d31-2e74-4b96-83a1-71fd9e4c25b8")
	}
	return nil
}

func (r *PostgresRepository) RecordFailure(ctx context.Context, eventID uuid.UUID, reason string, nextAttemptAt time.Time) error {
	res := r.conn(ctx).
		Model(&dbschema.BillingOutbox{}).
		Where("event_id = ?", eventID).
		Updates(map[string]any{
			"attempts":        gorm.Expr("attempts + 1"),
			"next_attempt_at": nextAttemptAt,
			"last_error":      truncate(reason),
		})
	if res.Error != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to schedule a billing lifecycle retry",
			res.Error,
			"0b73e6a9-5148-42fd-9c07-e28615bd3f4a")
	}
	return nil
}

func (r *PostgresRepository) PendingCount(ctx context.Context) (int64, error) {
	var n int64
	err := r.conn(ctx).
		Model(&dbschema.BillingOutbox{}).
		Where("dispatched_at IS NULL").
		Count(&n).Error
	if err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to count pending billing lifecycle events",
			err,
			"6a14c82d-9b50-4e73-81f6-3c07de925a4b")
	}
	return n, nil
}

func (r *PostgresRepository) WithDispatchLock(ctx context.Context, fn func(ctx context.Context) error) (bool, error) {
	acquired := false
	err := r.db.WithinTransaction(ctx, func(txCtx context.Context) error {
		var ok bool
		if err := r.conn(txCtx).
			Raw("SELECT pg_try_advisory_xact_lock(?)", billingOutboxDispatchLockID).
			Scan(&ok).Error; err != nil {
			return platformerrors.NewError(txCtx,
				platformerrors.LayerRepository,
				platformerrors.ErrorTypeInternal,
				"failed to acquire the billing outbox dispatch lock",
				err,
				"d47b9c25-8f13-4a60-b2e8-590cf1a73d26")
		}
		if !ok {
			return nil
		}
		acquired = true
		return fn(txCtx)
	})
	if err != nil {
		return acquired, err
	}
	return acquired, nil
}

func (r *PostgresRepository) UnreportedOrganizations(ctx context.Context, limit int) ([]billingoutbox.UnreportedOrganization, error) {
	var out []billingoutbox.UnreportedOrganization
	err := r.conn(ctx).Raw(`
		SELECT o.public_id, o.name, o.slug, o.is_personal, o.created_at, o.archived_at,
		       last.kind IS NOT NULL AS known
		FROM organizations o
		LEFT JOIN LATERAL (
			SELECT b.kind FROM billing_outbox b
			WHERE b.billing_subject_id = o.public_id
			  AND b.kind IN ('org.created', 'org.archived', 'org.unarchived')
			ORDER BY b.subject_version DESC
			LIMIT 1
		) last ON true
		WHERE o.public_id ~ '^org_[0-9a-f]{16}$'
		  AND (last.kind IS NULL OR (o.archived_at IS NOT NULL) <> (last.kind = 'org.archived'))
		ORDER BY o.id
		LIMIT ?`, limit).Scan(&out).Error
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to list organizations billing has no record of",
			err,
			"b0e3d6f4-51c7-4a29-9d84-27f6a1c05e93")
	}
	return out, nil
}

const maxLastErrorBytes = 2000

func truncate(s string) string {
	cut := dbutil.TruncateText(s, maxLastErrorBytes)
	if len(s) > maxLastErrorBytes {
		cut += " …(truncated)"
	}
	return cut
}

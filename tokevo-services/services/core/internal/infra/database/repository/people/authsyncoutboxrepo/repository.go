package authsyncoutboxrepo

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/people/authsync"
	"tokevo/core/internal/infra/database/dbschema"
	"tokevo/core/internal/infra/database/transaction"
)

const authSyncDispatchLockID int64 = 0x746B_6173_796E

type PostgresRepository struct {
	db *transaction.Database
}

var _ authsync.Outbox = (*PostgresRepository)(nil)

func NewPostgresRepository(db *transaction.Database) *PostgresRepository {
	return &PostgresRepository{db: db}
}

func (r *PostgresRepository) getDB(ctx context.Context) *gorm.DB {
	return r.db.GetTx(ctx)
}

func (r *PostgresRepository) Enqueue(ctx context.Context, kind authsync.EventKind, payload any) error {
	_, err := r.EnqueueID(ctx, kind, payload)
	return err
}

func (r *PostgresRepository) EnqueueID(ctx context.Context, kind authsync.EventKind, payload any) (uint, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to marshal auth sync payload",
			err,
			"a7c4e9d2-1f38-4b6a-9c05-83d12e7f4a90")
	}
	row := dbschema.AuthSyncOutbox{
		Kind:          string(kind),
		Payload:       datatypes.JSON(raw),
		NextAttemptAt: time.Now(),
	}
	if err := r.getDB(ctx).Create(&row).Error; err != nil {
		return 0, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to enqueue auth sync event",
			err,
			"d31b8f6e-92a4-47c0-8e5d-fb60c2a91e47")
	}
	return row.ID, nil
}

func (r *PostgresRepository) FactState(ctx context.Context, id uint) (dispatched bool, lastError string, err error) {
	var row struct {
		Dispatched bool
		LastError  string
	}
	res := r.getDB(ctx).WithContext(ctx).Raw(`
SELECT dispatched_at IS NOT NULL AS dispatched, COALESCE(last_error, '') AS last_error
FROM auth_sync_outbox WHERE id = ?`, id).Scan(&row)
	if res.Error != nil {
		return false, "", platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, res.Error,
			"failed to read the delivery state of an outbox fact", "722bc0f4-4363-490b-80cc-71514a998f90")
	}
	if res.RowsAffected == 0 {
		return true, "", nil
	}
	return row.Dispatched, row.LastError, nil
}

func (r *PostgresRepository) MemberFactStates(ctx context.Context, orgID uint, userIDs []uint) (map[uint]string, error) {
	out := map[uint]string{}
	if orgID == 0 || len(userIDs) == 0 {
		return out, nil
	}
	ids := make([]string, len(userIDs))
	for i, id := range userIDs {
		ids[i] = strconv.FormatUint(uint64(id), 10)
	}
	var rows []struct {
		UserID    string
		Pending   bool
		LastError string
	}
	if err := r.getDB(ctx).WithContext(ctx).Raw(`
SELECT DISTINCT ON (payload->>'user_id')
       payload->>'user_id' AS user_id,
       dispatched_at IS NULL AS pending,
       COALESCE(last_error, '') AS last_error
FROM auth_sync_outbox
WHERE kind IN ?
  AND payload->>'org_id' = ?
  AND payload->>'user_id' IN ?
ORDER BY payload->>'user_id', id DESC`,
		[]string{string(authsync.KindOrgMemberUpsert), string(authsync.KindOrgMemberRemove)},
		strconv.FormatUint(uint64(orgID), 10), ids).Scan(&rows).Error; err != nil {
		return nil, platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, err,
			"failed to read member sync states", "2d7f9b35-6ca8-4e4e-9f13-8b5e0d2c7f46")
	}
	for _, row := range rows {
		id, err := strconv.ParseUint(row.UserID, 10, 64)
		if err != nil {
			continue
		}
		switch {
		case row.Pending:
			out[uint(id)] = "pending"
		case row.LastError != "":
			out[uint(id)] = "rejected"
		}
	}
	return out, nil
}

func (r *PostgresRepository) LatestMemberStateFact(ctx context.Context, orgID, userID uint, disabled bool) (uint, error) {
	var ids []uint
	org, user := strconv.FormatUint(uint64(orgID), 10), strconv.FormatUint(uint64(userID), 10)
	if err := r.getDB(ctx).WithContext(ctx).Raw(`
SELECT id FROM auth_sync_outbox
WHERE kind = ?
  AND payload->>'org_id' = ?
  AND payload->>'user_id' = ?
  AND payload->>'disabled' = ?
  AND id > COALESCE((
    SELECT max(id) FROM auth_sync_outbox
    WHERE kind = ? AND payload->>'org_id' = ? AND payload->>'user_id' = ?), 0)
ORDER BY id DESC
LIMIT 1`,
		string(authsync.KindOrgMemberUpsert), org, user, strconv.FormatBool(disabled),
		string(authsync.KindOrgMemberRemove), org, user).Scan(&ids).Error; err != nil {
		return 0, platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, err,
			"failed to read the latest member state fact", "4b0e8c61-2f7d-4a39-b5e2-9d16c3a07f58")
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return ids[0], nil
}

func (r *PostgresRepository) OrgTeamIDs(ctx context.Context, orgID uint) ([]uint, error) {
	var ids []uint
	if err := r.getDB(ctx).WithContext(ctx).Raw(`
SELECT id FROM teams WHERE organization_id = ? ORDER BY id`, orgID).Scan(&ids).Error; err != nil {
		return nil, platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, err,
			"failed to read the organization's teams", "6e2b9d14-7c58-4f3a-a0d1-5b8e2c9f7a36")
	}
	return ids, nil
}

func (r *PostgresRepository) ListPending(ctx context.Context, limit int) ([]authsync.Event, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows []dbschema.AuthSyncOutbox
	err := r.getDB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
		Where("dispatched_at IS NULL").
		Order("id ASC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to list pending auth sync events",
			err,
			"0e8a5c13-7d96-4b2f-a1c4-59e3d8b7f602")
	}
	events := make([]authsync.Event, 0, len(rows))
	for i := range rows {
		events = append(events, rows[i].EtoD())
	}
	return events, nil
}

func (r *PostgresRepository) MarkDispatched(ctx context.Context, id uint, lastError string) error {
	err := r.getDB(ctx).
		Model(&dbschema.AuthSyncOutbox{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"dispatched_at": time.Now(),
			"last_error":    lastError,
		}).Error
	if err != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to mark auth sync event dispatched",
			err,
			"6f2d4a81-3c5e-49b7-90a6-e17b8d4c2f35")
	}
	return nil
}

func (r *PostgresRepository) WithDispatchLock(ctx context.Context, fn func(ctx context.Context) error) (bool, error) {
	acquired := false
	err := r.db.WithinTransaction(ctx, func(txCtx context.Context) error {
		var ok bool
		if err := r.getDB(txCtx).
			Raw("SELECT pg_try_advisory_xact_lock(?)", authSyncDispatchLockID).
			Scan(&ok).Error; err != nil {
			return platformerrors.NewError(txCtx,
				platformerrors.LayerRepository,
				platformerrors.ErrorTypeInternal,
				"failed to acquire auth sync dispatch lock",
				err,
				"4c1f9e6a-2b7d-4583-9a04-d6e58f12c7b9")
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

func (r *PostgresRepository) MarkRetry(ctx context.Context, id uint, lastError string, nextAttemptAt time.Time) error {
	err := r.getDB(ctx).
		Model(&dbschema.AuthSyncOutbox{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"attempts":        gorm.Expr("attempts + 1"),
			"next_attempt_at": nextAttemptAt,
			"last_error":      lastError,
		}).Error
	if err != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to schedule auth sync retry",
			err,
			"9b5e7f20-48d1-4c6a-b3e9-02a7c5d18f64")
	}
	return nil
}

func (r *PostgresRepository) SyncStateFor(ctx context.Context, orgID uint) (pending bool, rejected bool, err error) {
	if orgID == 0 {
		return false, false, nil
	}
	identityKinds := []string{string(authsync.KindOrgUpsert), string(authsync.KindOrgMemberUpsert)}
	orgKey := strconv.FormatUint(uint64(orgID), 10)

	var counts struct {
		Pending  int64
		Rejected int64
	}
	ranked := r.getDB(ctx).
		Model(&dbschema.AuthSyncOutbox{}).
		Select("dispatched_at, last_error, row_number() OVER (PARTITION BY kind, COALESCE(payload->>'user_id', '') ORDER BY id DESC) AS attempt_rank").
		Where("kind IN ?", identityKinds).
		Where("COALESCE(payload->>'id', payload->>'org_id') = ?", orgKey)

	err = r.getDB(ctx).
		Table("(?) AS attempts", ranked).
		Select(`
COUNT(*) FILTER (WHERE dispatched_at IS NULL) AS pending,
COUNT(*) FILTER (WHERE attempt_rank = 1 AND dispatched_at IS NOT NULL AND last_error <> '') AS rejected`).
		Scan(&counts).Error
	if err != nil {
		return false, false, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to probe auth sync state for organization",
			err,
			"c05a91f4-7b26-4d83-a1e0-58f39c7b4d2a")
	}
	return counts.Pending > 0, counts.Rejected > 0, nil
}

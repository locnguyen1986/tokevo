package modelrepo

import (
	"context"
	"time"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/database/transaction"
)

type ProviderSyncStamps struct {
	db *transaction.Database
}

var _ domainmodel.SyncStamps = (*ProviderSyncStamps)(nil)

func NewProviderSyncStamps(db *transaction.Database) *ProviderSyncStamps {
	return &ProviderSyncStamps{db: db}
}

func (r *ProviderSyncStamps) ClaimMissCount(ctx context.Context, providerID uint, minGap time.Duration) (bool, error) {
	res := r.db.GetTx(ctx).WithContext(ctx).Exec(
		`UPDATE providers SET misses_counted_at = now(), last_synced_at = now()
		  WHERE id = ? AND deleted_at IS NULL
		    AND (misses_counted_at IS NULL OR misses_counted_at <= now() - make_interval(secs => ?))`,
		providerID, minGap.Seconds())
	if res.Error != nil {
		return false, platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeDatabaseError, "failed to claim the provider's sync", res.Error, "e5a18da6-eeb8-415a-a2c7-24f8f9393160")
	}
	return res.RowsAffected == 1, nil
}

func (r *ProviderSyncStamps) Stamp(ctx context.Context, providerID uint) error {
	if err := r.db.GetTx(ctx).WithContext(ctx).Exec(
		`UPDATE providers SET last_synced_at = now() WHERE id = ? AND deleted_at IS NULL`, providerID).Error; err != nil {
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeDatabaseError, "failed to stamp the provider's sync", err, "12e71343-89d1-4a9d-a345-0ab446fef1c4")
	}
	return nil
}

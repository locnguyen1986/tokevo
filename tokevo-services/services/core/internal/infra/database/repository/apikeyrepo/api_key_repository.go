package apikeyrepo

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/apikey"
	"tokevo/core/internal/infra/database/dbschema"
)

type Repository struct {
	db *gorm.DB
}

func NewAPIKeyRepository(db *gorm.DB) apikey.Repository {
	return &Repository{db: db}
}

func (r *Repository) Create(ctx context.Context, key *apikey.APIKey) (*apikey.APIKey, error) {
	model := dbschema.FromDomain(key)
	if err := r.db.WithContext(ctx).Create(model).Error; err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerRepository, err, "failed to create api key")
	}
	return model.EtoD(), nil
}

func (r *Repository) FindByHash(ctx context.Context, hash string) (*apikey.APIKey, error) {
	var model dbschema.APIKey
	if err := r.db.WithContext(ctx).Where("hash = ?", hash).First(&model).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, platformerrors.AsError(ctx, platformerrors.LayerRepository, err, "failed to fetch api key by hash")
	}
	return model.EtoD(), nil
}

// PurgeExpiredSystemKeys hard-deletes system keys (is_system=true) whose
// expires_at is older than the provided cutoff. User-created keys are never
// touched — only the short-lived task / inference / webhook keys minted
// per automation run, which would otherwise pile up indefinitely.
func (r *Repository) PurgeExpiredSystemKeys(ctx context.Context, olderThan time.Time) (int64, error) {
	res := r.db.WithContext(ctx).
		Where("is_system = ? AND expires_at < ?", true, olderThan).
		Delete(&dbschema.APIKey{})
	if res.Error != nil {
		return 0, platformerrors.AsError(
			ctx,
			platformerrors.LayerRepository,
			res.Error,
			"failed to purge expired system api keys",
		)
	}
	return res.RowsAffected, nil
}

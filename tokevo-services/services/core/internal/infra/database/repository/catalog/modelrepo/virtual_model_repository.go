package modelrepo

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/datatypes"
	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/database/transaction"
)

// VirtualModelGormRepository persists virtual models (ADR-0005). The table is
// created by migration 000004; nothing here is auto-migrated.
type VirtualModelGormRepository struct {
	db *transaction.Database
}

var _ domainmodel.VirtualModelRepository = (*VirtualModelGormRepository)(nil)

func NewVirtualModelGormRepository(db *transaction.Database) domainmodel.VirtualModelRepository {
	return &VirtualModelGormRepository{db: db}
}

type virtualModelRow struct {
	ID          int64          `gorm:"column:id;primaryKey"`
	PublicID    string         `gorm:"column:public_id"`
	DisplayName string         `gorm:"column:display_name"`
	Description string         `gorm:"column:description"`
	Enabled     bool           `gorm:"column:enabled"`
	Candidates  datatypes.JSON `gorm:"column:candidates"`
	FallbackOn  datatypes.JSON `gorm:"column:fallback_on"`
	MaxAttempts int            `gorm:"column:max_attempts"`
	CreatedAt   time.Time      `gorm:"column:created_at"`
	UpdatedAt   time.Time      `gorm:"column:updated_at"`
}

func (virtualModelRow) TableName() string { return "virtual_models" }

func (r virtualModelRow) toDomain() *domainmodel.VirtualModel {
	vm := &domainmodel.VirtualModel{
		ID: r.ID, PublicID: r.PublicID, DisplayName: r.DisplayName, Description: r.Description,
		Enabled: r.Enabled, MaxAttempts: r.MaxAttempts, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	_ = json.Unmarshal(r.Candidates, &vm.Candidates)
	_ = json.Unmarshal(r.FallbackOn, &vm.FallbackOn)
	return vm
}

func rowOfVirtualModel(vm *domainmodel.VirtualModel) (virtualModelRow, error) {
	candidates, err := json.Marshal(vm.Candidates)
	if err != nil {
		return virtualModelRow{}, err
	}
	fallbackOn, err := json.Marshal(vm.FallbackOn)
	if err != nil {
		return virtualModelRow{}, err
	}
	return virtualModelRow{
		ID: vm.ID, PublicID: vm.PublicID, DisplayName: vm.DisplayName, Description: vm.Description,
		Enabled: vm.Enabled, Candidates: candidates, FallbackOn: fallbackOn, MaxAttempts: vm.MaxAttempts,
		CreatedAt: vm.CreatedAt, UpdatedAt: vm.UpdatedAt,
	}, nil
}

func (repo *VirtualModelGormRepository) List(ctx context.Context) ([]*domainmodel.VirtualModel, error) {
	var rows []virtualModelRow
	if err := repo.db.GetTx(ctx).Order("public_id ASC").Find(&rows).Error; err != nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeInternal, "failed to list virtual models", err, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f01")
	}
	out := make([]*domainmodel.VirtualModel, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDomain())
	}
	return out, nil
}

func (repo *VirtualModelGormRepository) FindByPublicID(ctx context.Context, publicID string) (*domainmodel.VirtualModel, error) {
	var row virtualModelRow
	err := repo.db.GetTx(ctx).Where("public_id = ?", publicID).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeNotFound, "virtual model not found", nil, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f02")
		}
		return nil, platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeInternal, "failed to load virtual model", err, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f03")
	}
	return row.toDomain(), nil
}

func (repo *VirtualModelGormRepository) Create(ctx context.Context, vm *domainmodel.VirtualModel) error {
	now := time.Now()
	vm.CreatedAt, vm.UpdatedAt = now, now
	row, err := rowOfVirtualModel(vm)
	if err != nil {
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeInternal, "failed to encode virtual model", err, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f04")
	}
	if err := repo.db.GetTx(ctx).Omit("id").Create(&row).Error; err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode {
			return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeConflict, "virtual model already exists", err, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f05")
		}
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeInternal, "failed to save virtual model", err, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f06")
	}
	vm.ID = row.ID
	return nil
}

func (repo *VirtualModelGormRepository) Update(ctx context.Context, vm *domainmodel.VirtualModel) error {
	vm.UpdatedAt = time.Now()
	row, err := rowOfVirtualModel(vm)
	if err != nil {
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeInternal, "failed to encode virtual model", err, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f07")
	}
	result := repo.db.GetTx(ctx).Model(&virtualModelRow{}).Where("public_id = ?", vm.PublicID).Updates(map[string]any{
		"display_name": row.DisplayName, "description": row.Description, "enabled": row.Enabled,
		"candidates": row.Candidates, "fallback_on": row.FallbackOn, "max_attempts": row.MaxAttempts,
		"updated_at": row.UpdatedAt,
	})
	if result.Error != nil {
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeInternal, "failed to save virtual model", result.Error, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f08")
	}
	if result.RowsAffected == 0 {
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeNotFound, "virtual model not found", nil, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f09")
	}
	return nil
}

func (repo *VirtualModelGormRepository) Delete(ctx context.Context, publicID string) error {
	result := repo.db.GetTx(ctx).Where("public_id = ?", publicID).Delete(&virtualModelRow{})
	if result.Error != nil {
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeInternal, "failed to delete virtual model", result.Error, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f10")
	}
	if result.RowsAffected == 0 {
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeNotFound, "virtual model not found", nil, "5d2a7e10-4c3b-4f9a-8b16-2e7c0a9d4f11")
	}
	return nil
}

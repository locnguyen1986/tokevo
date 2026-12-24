package domainmappingrepo

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/people/domainmapping"
	"tokevo/core/internal/infra/database/dbschema"
	"tokevo/core/internal/infra/database/transaction"
)

type PostgresRepository struct {
	db *transaction.Database
}

func NewDomainMappingRepository(db *transaction.Database) *PostgresRepository {
	return &PostgresRepository{db: db}
}

var _ domainmapping.Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) getDB(ctx context.Context) *gorm.DB {
	return r.db.GetTx(ctx)
}

func (r *PostgresRepository) Create(ctx context.Context, m *domainmapping.DomainMapping) (*domainmapping.DomainMapping, error) {
	schema := dbschema.NewSchemaDomainMapping(m)
	if err := r.getDB(ctx).Create(schema).Error; err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to create domain mapping",
			err,
			"b3c4d5e6-0002-4000-8000-000000000001")
	}
	m.ID = schema.ID
	m.CreatedAt = schema.CreatedAt
	m.UpdatedAt = schema.UpdatedAt
	return m, nil
}

func (r *PostgresRepository) Delete(ctx context.Context, id uint) error {
	result := r.getDB(ctx).Delete(&dbschema.DomainMapping{}, id)
	if result.Error != nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to delete domain mapping",
			result.Error,
			"b3c4d5e6-0002-4000-8000-000000000002")
	}
	if result.RowsAffected == 0 {
		return platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeNotFound,
			"domain mapping not found",
			nil,
			"b3c4d5e6-0002-4000-8000-000000000007")
	}
	return nil
}

func (r *PostgresRepository) List(ctx context.Context) ([]*domainmapping.DomainMapping, error) {
	var schemas []dbschema.DomainMapping
	if err := r.getDB(ctx).Order("id ASC").Find(&schemas).Error; err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to list domain mappings",
			err,
			"b3c4d5e6-0002-4000-8000-000000000003")
	}
	result := make([]*domainmapping.DomainMapping, len(schemas))
	for i := range schemas {
		result[i] = schemas[i].EtoD()
	}
	return result, nil
}

func (r *PostgresRepository) FindBySourceDomain(ctx context.Context, sourceDomain string) (*domainmapping.DomainMapping, error) {
	var schema dbschema.DomainMapping
	if err := r.getDB(ctx).Where("source_domain = ?", sourceDomain).First(&schema).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, platformerrors.NewError(ctx,
				platformerrors.LayerRepository,
				platformerrors.ErrorTypeNotFound,
				"domain mapping not found",
				err,
				"b3c4d5e6-0002-4000-8000-000000000004")
		}
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to find domain mapping by source domain",
			err,
			"b3c4d5e6-0002-4000-8000-000000000005")
	}
	return schema.EtoD(), nil
}

func (r *PostgresRepository) FindMappedDomains(ctx context.Context, domain string) ([]string, error) {
	var schemas []dbschema.DomainMapping
	if err := r.getDB(ctx).
		Where("source_domain = ? OR target_domain = ?", domain, domain).
		Find(&schemas).Error; err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to find mapped domains",
			err,
			"b3c4d5e6-0002-4000-8000-000000000006")
	}

	seen := map[string]struct{}{}
	var out []string
	for _, s := range schemas {
		other := s.TargetDomain
		if s.SourceDomain != domain {
			other = s.SourceDomain
		}
		if _, ok := seen[other]; !ok {
			seen[other] = struct{}{}
			out = append(out, other)
		}
	}
	return out, nil
}

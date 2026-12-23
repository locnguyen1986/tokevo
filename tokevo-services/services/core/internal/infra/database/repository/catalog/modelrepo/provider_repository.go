package modelrepo

import (
	"context"
	"strings"

	"gorm.io/gen/field"
	"gorm.io/gorm"

	"tokevo/contract/utils/functional"
	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/platform/query"
	"tokevo/core/internal/infra/database/dbschema"
	"tokevo/core/internal/infra/database/gormgen"
	"tokevo/core/internal/infra/database/transaction"
)

type ProviderGormRepository struct {
	db *transaction.Database
}

var _ domainmodel.ProviderRepository = (*ProviderGormRepository)(nil)

func NewProviderGormRepository(db *transaction.Database) domainmodel.ProviderRepository {
	return &ProviderGormRepository{db: db}
}

func (repo *ProviderGormRepository) applyFilter(query *gormgen.Query, sql gormgen.IProviderDo, filter domainmodel.ProviderFilter) gormgen.IProviderDo {
	if filter.IDs != nil && len(*filter.IDs) > 0 {
		sql = sql.Where(query.Provider.ID.In((*filter.IDs)...))
	}
	if filter.PublicID != nil {
		sql = sql.Where(query.Provider.PublicID.Eq(*filter.PublicID))
	}
	if filter.Kind != nil {
		sql = sql.Where(query.Provider.Kind.Eq(string(*filter.Kind)))
	}
	if filter.Category != nil {
		sql = sql.Where(query.Provider.Category.Eq(string(*filter.Category)))
	}
	if filter.Active != nil {
		sql = sql.Where(query.Provider.Active.Is(*filter.Active))
	}
	if filter.IsModerated != nil {
		sql = sql.Where(query.Provider.IsModerated.Is(*filter.IsModerated))
	}
	if filter.LastSyncedAfter != nil {
		sql = sql.Where(query.Provider.LastSyncedAt.Gte(*filter.LastSyncedAfter))
	}
	if filter.LastSyncedBefore != nil {
		sql = sql.Where(query.Provider.LastSyncedAt.Lte(*filter.LastSyncedBefore))
	}
	if filter.SearchText != nil && strings.TrimSpace(*filter.SearchText) != "" {
		pat := "%" + strings.TrimSpace(*filter.SearchText) + "%"
		cond1 := query.Provider.PublicID.Like(pat)
		cond2 := query.Provider.DisplayName.Like(pat)
		cond3 := query.Provider.Kind.Like(pat)
		sql = sql.Where(field.Or(cond1, cond2, cond3))
	}
	return sql
}

func (repo *ProviderGormRepository) Create(ctx context.Context, provider *domainmodel.Provider) error {
	defer domainmodel.NoteCatalogWrite()
	model := dbschema.NewSchemaProvider(provider)
	query := repo.db.GetQuery(ctx)
	if err := query.Provider.WithContext(ctx).Create(model); err != nil {
		return err
	}
	provider.ID = model.ID
	provider.CreatedAt = model.CreatedAt
	provider.UpdatedAt = model.UpdatedAt
	return nil
}

func (repo *ProviderGormRepository) Update(ctx context.Context, provider *domainmodel.Provider) error {
	defer domainmodel.NoteCatalogWrite()
	model := dbschema.NewSchemaProvider(provider)
	query := repo.db.GetQuery(ctx)
	p := query.Provider
	_, err := p.WithContext(ctx).Where(p.ID.Eq(model.ID)).
		Select(p.OrganizationID, p.PublicID, p.DisplayName, p.Kind, p.Category, p.BaseURL, p.Endpoints,
			p.EncryptedAPIKey, p.APIKeyHint, p.IsModerated, p.Active, p.Metadata, p.UpstreamHeaders).
		Updates(model)
	return err
}

func (repo *ProviderGormRepository) DeleteByID(ctx context.Context, id uint) error {
	defer domainmodel.NoteCatalogWrite()
	query := repo.db.GetQuery(ctx)
	sql := query.Provider.WithContext(ctx).Where(query.Provider.ID.Eq(id))
	_, err := sql.Delete(&dbschema.Provider{})
	return err
}

func (repo *ProviderGormRepository) FindByID(ctx context.Context, id uint) (*domainmodel.Provider, error) {
	ids := []uint{id}
	filter := domainmodel.ProviderFilter{
		IDs: &ids,
	}
	results, err := repo.FindByFilter(ctx, filter, nil)
	if err != nil {
		return nil, err
	}
	if len(results) == 0 {
		return nil, nil
	}
	return results[0], nil
}

func (repo *ProviderGormRepository) FindByPublicID(ctx context.Context, publicID string) (*domainmodel.Provider, error) {
	filter := domainmodel.ProviderFilter{
		PublicID: &publicID,
	}
	results, err := repo.FindByFilter(ctx, filter, nil)
	if err != nil {
		return nil, err
	}
	if len(results) == 0 {
		return nil, nil
	}
	return results[0], nil
}

func (repo *ProviderGormRepository) FindByFilter(ctx context.Context, filter domainmodel.ProviderFilter, p *query.Pagination) ([]*domainmodel.Provider, error) {
	// orgscope:exempt platform-wide by design.
	query := repo.db.GetQuery(ctx)
	sql := query.Provider.WithContext(ctx)
	sql = repo.applyFilter(query, sql, filter)
	if p != nil {
		if p.Limit != nil && *p.Limit > 0 {
			sql = sql.Limit(*p.Limit)
		}
		if p.Offset != nil && *p.Offset >= 0 {
			sql = sql.Offset(*p.Offset)
		}
		if p.Order == "desc" {
			sql = sql.Order(query.Provider.CreatedAt.Desc())
		} else {
			sql = sql.Order(query.Provider.CreatedAt.Asc())
		}
	}
	rows, err := sql.Find()
	if err != nil {
		return nil, err
	}
	providers := functional.Map(rows, func(item *dbschema.Provider) *domainmodel.Provider {
		return item.EtoD()
	})
	return providers, nil
}

func (repo *ProviderGormRepository) Count(ctx context.Context, filter domainmodel.ProviderFilter) (int64, error) {
	query := repo.db.GetQuery(ctx)
	sql := query.Provider.WithContext(ctx)
	sql = repo.applyFilter(query, sql, filter)
	return sql.Count()
}

func (repo *ProviderGormRepository) FindByIDs(ctx context.Context, ids []uint) ([]*domainmodel.Provider, error) {
	if len(ids) == 0 {
		return []*domainmodel.Provider{}, nil
	}

	filter := domainmodel.ProviderFilter{
		IDs: &ids,
	}
	return repo.FindByFilter(ctx, filter, nil)
}

func (repo *ProviderGormRepository) ActiveForShare(ctx context.Context, ids []uint) (map[uint]bool, error) {
	tx, ok := ctx.Value(transaction.TransactionContextKey{}).(*gorm.DB)
	if !ok || tx == nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeInternal, "ActiveForShare needs a transaction", nil, "4c8e2f61-7a3d-4b95-9e10-d5a6b7c3f281")
	}
	active := map[uint]bool{}
	if len(ids) == 0 {
		return active, nil
	}
	var rows []struct {
		ID     uint
		Active bool
	}
	if err := tx.WithContext(ctx).Raw(
		`SELECT id, active FROM providers WHERE id IN ? AND deleted_at IS NULL ORDER BY id FOR SHARE`, ids).
		Scan(&rows).Error; err != nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeDatabaseError, "failed to read providers", err, "9b7d1e35-c2f4-4a68-8e03-61f5a9d2b7c4")
	}
	for _, row := range rows {
		active[row.ID] = row.Active
	}
	return active, nil
}

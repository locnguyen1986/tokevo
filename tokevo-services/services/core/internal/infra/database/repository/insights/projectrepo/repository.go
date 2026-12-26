package projectrepo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/insights/projectcost"
)

type PostgresRepository struct {
	db *gorm.DB
}

func NewPostgresRepository(db *gorm.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

var _ projectcost.Repository = (*PostgresRepository)(nil)

type projectRow struct {
	ID               uint             `gorm:"column:id;primaryKey"`
	OrganizationID   uint             `gorm:"column:organization_id"`
	PublicID         string           `gorm:"column:public_id"`
	Name             string           `gorm:"column:name"`
	MonthlyBudgetUSD *decimal.Decimal `gorm:"column:monthly_budget_usd"`
	ArchivedAt       *time.Time       `gorm:"column:archived_at"`
	CreatedAt        time.Time        `gorm:"column:created_at"`
	UpdatedAt        time.Time        `gorm:"column:updated_at"`
}

func (projectRow) TableName() string { return "org_projects" }

func (r projectRow) toDomain(sources []projectcost.Source) projectcost.Project {
	if sources == nil {
		sources = []projectcost.Source{}
	}
	return projectcost.Project{ID: r.PublicID, Name: r.Name, MonthlyBudgetUSD: r.MonthlyBudgetUSD, Sources: sources,
		ArchivedAt: r.ArchivedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

type sourceRow struct {
	OrganizationID uint   `gorm:"column:organization_id;primaryKey"`
	Kind           string `gorm:"column:kind;primaryKey"`
	Value          string `gorm:"column:value;primaryKey"`
	Label          string `gorm:"column:label"`
	ProjectID      uint   `gorm:"column:project_id"`
}

func (sourceRow) TableName() string { return "org_project_sources" }

func failed(ctx context.Context, err error, message, uuid string) error {
	for _, known := range []error{projectcost.ErrInvalid, projectcost.ErrNotFound, projectcost.ErrNameTaken, projectcost.ErrSourceIn} {
		if errors.Is(err, known) {
			return err
		}
	}
	if err == nil {
		return nil
	}
	return platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, err, message, uuid)
}

func (r *PostgresRepository) List(ctx context.Context, orgID uint) ([]projectcost.Project, error) {
	var rows []projectRow
	var sources []sourceRow
	db := r.db.WithContext(ctx)
	if err := db.Where("organization_id = ?", orgID).Order("lower(name), id").Find(&rows).Error; err != nil {
		return nil, failed(ctx, err, "failed to list projects", "4b1f7a60-3a0e-4c55-9b0a-6f1d0e5c1301")
	}
	if err := db.Where("organization_id = ?", orgID).Order("kind DESC, value").Find(&sources).Error; err != nil {
		return nil, failed(ctx, err, "failed to list project sources", "4b1f7a60-3a0e-4c55-9b0a-6f1d0e5c1302")
	}
	byProject := map[uint][]projectcost.Source{}
	for _, s := range sources {
		byProject[s.ProjectID] = append(byProject[s.ProjectID], projectcost.Source{Kind: projectcost.SourceKind(s.Kind), Value: s.Value, Label: s.Label})
	}
	out := make([]projectcost.Project, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toDomain(byProject[row.ID]))
	}
	return out, nil
}

func (r *PostgresRepository) change(ctx context.Context, orgID uint, edit func(tx *gorm.DB) (string, error)) (*projectcost.Project, error) {
	var id string
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('org_projects:' || ?::text, 0))`, fmt.Sprint(orgID)).Error; err != nil {
			return err
		}
		var err error
		id, err = edit(tx)
		return err
	})
	if err != nil {
		return nil, failed(ctx, err, "failed to change a project", "4b1f7a60-3a0e-4c55-9b0a-6f1d0e5c1303")
	}
	all, err := r.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].ID == id {
			return &all[i], nil
		}
	}
	return nil, projectcost.ErrNotFound
}

func find(tx *gorm.DB, orgID uint, id string) (*projectRow, error) {
	var rows []projectRow
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("organization_id = ? AND public_id = ?", orgID, id).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, projectcost.ErrNotFound
	}
	return &rows[0], nil
}

func nameFree(tx *gorm.DB, orgID, except uint, name string) error {
	var taken int64
	if err := tx.Model(&projectRow{}).Where("organization_id = ? AND id <> ? AND archived_at IS NULL AND lower(name) = lower(?)", orgID, except, name).
		Count(&taken).Error; err != nil {
		return err
	}
	if taken > 0 {
		return projectcost.ErrNameTaken
	}
	return nil
}

func replaceSources(tx *gorm.DB, orgID, projectID uint, sources []projectcost.Source) error {
	if err := tx.Where("project_id = ?", projectID).Delete(&sourceRow{}).Error; err != nil {
		return err
	}
	for _, s := range sources {
		var owner []string
		if err := tx.Raw(`SELECT p.name FROM org_project_sources s JOIN org_projects p ON p.id = s.project_id
			WHERE s.organization_id = ? AND s.kind = ? AND s.value = ?`, orgID, s.Kind, s.Value).Scan(&owner).Error; err != nil {
			return err
		}
		if len(owner) > 0 {
			return fmt.Errorf("%w: %s is in %s", projectcost.ErrSourceIn, s.Value, owner[0])
		}
		if err := tx.Create(&sourceRow{OrganizationID: orgID, Kind: string(s.Kind), Value: s.Value, Label: s.Label, ProjectID: projectID}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *PostgresRepository) Create(ctx context.Context, orgID uint, id string, draft projectcost.Draft) (*projectcost.Project, error) {
	return r.change(ctx, orgID, func(tx *gorm.DB) (string, error) {
		var count int64
		if err := tx.Model(&projectRow{}).Where("organization_id = ?", orgID).Count(&count).Error; err != nil {
			return "", err
		}
		if count >= projectcost.MaxProjects {
			return "", fmt.Errorf("%w: an organization has at most %d projects", projectcost.ErrInvalid, projectcost.MaxProjects)
		}
		if err := nameFree(tx, orgID, 0, draft.Name); err != nil {
			return "", err
		}
		now := time.Now().UTC()
		row := projectRow{OrganizationID: orgID, PublicID: id, Name: draft.Name, MonthlyBudgetUSD: draft.MonthlyBudgetUSD, CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&row).Error; err != nil {
			return "", err
		}
		return id, replaceSources(tx, orgID, row.ID, draft.Sources)
	})
}

func (r *PostgresRepository) Update(ctx context.Context, orgID uint, id string, draft projectcost.Draft) (*projectcost.Project, error) {
	return r.change(ctx, orgID, func(tx *gorm.DB) (string, error) {
		row, err := find(tx, orgID, id)
		if err != nil {
			return "", err
		}
		if row.ArchivedAt == nil {
			if err := nameFree(tx, orgID, row.ID, draft.Name); err != nil {
				return "", err
			}
		}
		if err := tx.Model(&projectRow{}).Where("id = ?", row.ID).Updates(map[string]any{
			"name": draft.Name, "monthly_budget_usd": draft.MonthlyBudgetUSD, "updated_at": time.Now().UTC()}).Error; err != nil {
			return "", err
		}
		return id, replaceSources(tx, orgID, row.ID, draft.Sources)
	})
}

func (r *PostgresRepository) SetArchived(ctx context.Context, orgID uint, id string, archived bool) (*projectcost.Project, error) {
	return r.change(ctx, orgID, func(tx *gorm.DB) (string, error) {
		row, err := find(tx, orgID, id)
		if err != nil || (row.ArchivedAt != nil) == archived {
			return id, err
		}
		now := time.Now().UTC()
		var at *time.Time
		if archived {
			at = &now
		} else if err := nameFree(tx, orgID, row.ID, row.Name); err != nil {
			return "", err
		}
		return id, tx.Model(&projectRow{}).Where("id = ?", row.ID).Updates(map[string]any{"archived_at": at, "updated_at": now}).Error
	})
}

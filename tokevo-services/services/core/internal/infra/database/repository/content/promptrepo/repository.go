package promptrepo

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/content/promptregistry"
)

type PostgresRepository struct {
	db *gorm.DB
}

func NewPostgresRepository(db *gorm.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

var _ promptregistry.Repository = (*PostgresRepository)(nil)

type promptRow struct {
	ID             uint      `gorm:"column:id;primaryKey"`
	OrganizationID uint      `gorm:"column:organization_id"`
	Name           string    `gorm:"column:name"`
	Description    string    `gorm:"column:description"`
	LiveVersion    int       `gorm:"column:live_version"`
	LatestVersion  int       `gorm:"column:latest_version"`
	CreatedAt      time.Time `gorm:"column:created_at"`
	UpdatedAt      time.Time `gorm:"column:updated_at"`
}

func (promptRow) TableName() string { return "prompts" }

func (r promptRow) toDomain() promptregistry.Prompt {
	return promptregistry.Prompt{Name: r.Name, Description: r.Description, LiveVersion: r.LiveVersion, LatestVersion: r.LatestVersion,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

type versionRow struct {
	PromptID  uint      `gorm:"column:prompt_id;primaryKey"`
	Version   int       `gorm:"column:version;primaryKey"`
	Text      string    `gorm:"column:text"`
	Note      string    `gorm:"column:note"`
	CreatedBy string    `gorm:"column:created_by"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

func (versionRow) TableName() string { return "prompt_versions" }

func (r versionRow) toDomain(name string) promptregistry.Version {
	return promptregistry.Version{Name: name, Version: r.Version, Text: r.Text, Note: r.Note, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}
}

func failed(ctx context.Context, err error, message, uuid string) error {
	if err == nil || errors.Is(err, promptregistry.ErrNotFound) || errors.Is(err, promptregistry.ErrNameTaken) {
		return err
	}
	return platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, err, message, uuid)
}

func named(db *gorm.DB, orgID uint, name string) *gorm.DB {
	return db.Where("organization_id = ? AND name = ?", orgID, name)
}

func (r *PostgresRepository) List(ctx context.Context, orgID uint) ([]promptregistry.Prompt, error) {
	var rows []promptRow
	if err := r.db.WithContext(ctx).Where("organization_id = ?", orgID).Order("name").Limit(promptregistry.MaxPrompts).Find(&rows).Error; err != nil {
		return nil, failed(ctx, err, "failed to list prompts", "7c0d4be2-51a9-4f63-9e08-3b6fd2a17c01")
	}
	out := make([]promptregistry.Prompt, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toDomain())
	}
	return out, nil
}

func (r *PostgresRepository) Get(ctx context.Context, orgID uint, name string) (*promptregistry.Prompt, error) {
	var rows []promptRow
	if err := named(r.db.WithContext(ctx), orgID, name).Limit(1).Find(&rows).Error; err != nil {
		return nil, failed(ctx, err, "failed to read a prompt", "7c0d4be2-51a9-4f63-9e08-3b6fd2a17c02")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	p := rows[0].toDomain()
	return &p, nil
}

func (r *PostgresRepository) versions(ctx context.Context, orgID uint, name string) *gorm.DB {
	owner := named(r.db.WithContext(ctx).Model(&promptRow{}), orgID, name).Select("id")
	return r.db.WithContext(ctx).Where("prompt_id = (?)", owner)
}

func (r *PostgresRepository) Version(ctx context.Context, orgID uint, name string, version int) (*promptregistry.Version, error) {
	var rows []versionRow
	if err := r.versions(ctx, orgID, name).Where("version = ?", version).Find(&rows).Error; err != nil {
		return nil, failed(ctx, err, "failed to read a prompt version", "7c0d4be2-51a9-4f63-9e08-3b6fd2a17c03")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	v := rows[0].toDomain(name)
	return &v, nil
}

func (r *PostgresRepository) Versions(ctx context.Context, orgID uint, name string) ([]promptregistry.Version, error) {
	var rows []versionRow
	if err := r.versions(ctx, orgID, name).Order("version DESC").Limit(200).Find(&rows).Error; err != nil {
		return nil, failed(ctx, err, "failed to list prompt versions", "7c0d4be2-51a9-4f63-9e08-3b6fd2a17c04")
	}
	out := make([]promptregistry.Version, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toDomain(name))
	}
	return out, nil
}

func (r *PostgresRepository) Create(ctx context.Context, orgID uint, p promptregistry.Prompt, first promptregistry.Draft) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row := promptRow{OrganizationID: orgID, Name: p.Name, Description: p.Description, LiveVersion: p.LiveVersion,
			LatestVersion: p.LatestVersion, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
		created := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if created.Error != nil {
			return created.Error
		}
		if created.RowsAffected == 0 {
			return promptregistry.ErrNameTaken
		}
		return tx.Create(&versionRow{PromptID: row.ID, Version: p.LatestVersion, Text: first.Text, Note: first.Note,
			CreatedBy: first.CreatedBy, CreatedAt: p.CreatedAt}).Error
	})
	return failed(ctx, err, "failed to create a prompt", "7c0d4be2-51a9-4f63-9e08-3b6fd2a17c05")
}

func (r *PostgresRepository) change(ctx context.Context, orgID uint, name string, edit func(tx *gorm.DB, row *promptRow, now time.Time) error) (*promptregistry.Prompt, error) {
	var out promptregistry.Prompt
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []promptRow
		if err := named(tx.Clauses(clause.Locking{Strength: "UPDATE"}), orgID, name).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return promptregistry.ErrNotFound
		}
		row, before := rows[0], rows[0]
		now := time.Now().UTC()
		if err := edit(tx, &row, now); err != nil {
			return err
		}
		if row != before {
			row.UpdatedAt = now
			if err := tx.Model(&promptRow{}).Where("id = ?", row.ID).Updates(map[string]any{
				"live_version": row.LiveVersion, "latest_version": row.LatestVersion, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		out = row.toDomain()
		return nil
	})
	if err != nil {
		return nil, failed(ctx, err, "failed to change a prompt", "7c0d4be2-51a9-4f63-9e08-3b6fd2a17c06")
	}
	return &out, nil
}

func (r *PostgresRepository) AddVersion(ctx context.Context, orgID uint, name string, draft promptregistry.Draft, live bool) (*promptregistry.Prompt, error) {
	return r.change(ctx, orgID, name, func(tx *gorm.DB, row *promptRow, now time.Time) error {
		var latest versionRow
		if err := tx.Where("prompt_id = ? AND version = ?", row.ID, row.LatestVersion).Take(&latest).Error; err != nil {
			return err
		}
		if latest.Text != draft.Text {
			row.LatestVersion++
			if err := tx.Create(&versionRow{PromptID: row.ID, Version: row.LatestVersion, Text: draft.Text, Note: draft.Note,
				CreatedBy: draft.CreatedBy, CreatedAt: now}).Error; err != nil {
				return err
			}
		}
		if live {
			row.LiveVersion = row.LatestVersion
		}
		return nil
	})
}

func (r *PostgresRepository) SetLive(ctx context.Context, orgID uint, name string, version int) (*promptregistry.Prompt, error) {
	return r.change(ctx, orgID, name, func(_ *gorm.DB, row *promptRow, _ time.Time) error {
		if version > row.LatestVersion {
			return promptregistry.ErrNotFound
		}
		row.LiveVersion = version
		return nil
	})
}

func (r *PostgresRepository) Delete(ctx context.Context, orgID uint, name string) (bool, error) {
	res := named(r.db.WithContext(ctx), orgID, name).Delete(&promptRow{})
	if res.Error != nil {
		return false, failed(ctx, res.Error, "failed to delete a prompt", "7c0d4be2-51a9-4f63-9e08-3b6fd2a17c07")
	}
	return res.RowsAffected > 0, nil
}

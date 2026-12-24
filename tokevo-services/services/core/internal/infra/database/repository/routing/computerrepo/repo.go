package computerrepo

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/routing/computer"
)

type PostgresRepository struct {
	db *gorm.DB
}

func NewPostgresRepository(db *gorm.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

var _ computer.Repository = (*PostgresRepository)(nil)

type computerRow struct {
	ID             uint      `gorm:"column:id;primaryKey"`
	PublicID       string    `gorm:"column:public_id"`
	OrganizationID uint      `gorm:"column:organization_id"`
	UserID         uint      `gorm:"column:user_id"`
	Name           string    `gorm:"column:name"`
	SecretHash     string    `gorm:"column:secret_hash"`
	Models         string    `gorm:"column:models"`
	CreatedAt      time.Time `gorm:"column:created_at"`
	LastSeenAt     time.Time `gorm:"column:last_seen_at"`
}

func (computerRow) TableName() string { return "connected_computers" }

func (r computerRow) toDomain() (computer.Computer, error) {
	c := computer.Computer{ID: r.PublicID, Name: r.Name, OrganizationID: r.OrganizationID, UserID: r.UserID,
		SecretHash: r.SecretHash, CreatedAt: r.CreatedAt, LastSeenAt: r.LastSeenAt}
	return c, json.Unmarshal([]byte(r.Models), &c.Models)
}

func failed(ctx context.Context, err error, message, uuid string) error {
	return platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, err, message, uuid)
}

func (r *PostgresRepository) find(q *gorm.DB) ([]computer.Computer, error) {
	var rows []computerRow
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]computer.Computer, 0, len(rows))
	for _, row := range rows {
		c, err := row.toDomain()
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (r *PostgresRepository) one(ctx context.Context, q *gorm.DB) (*computer.Computer, error) {
	found, err := r.find(q.Limit(1))
	if err != nil {
		return nil, failed(ctx, err, "failed to read a connected computer", "2b7e1d90-6c3f-4a58-b1e4-90d7f3a5c601")
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

func (r *PostgresRepository) List(ctx context.Context) ([]computer.Computer, error) {
	all, err := r.find(r.db.WithContext(ctx).Order("created_at DESC, id DESC").Limit(500))
	if err != nil {
		return nil, failed(ctx, err, "failed to list connected computers", "2b7e1d90-6c3f-4a58-b1e4-90d7f3a5c602")
	}
	return all, nil
}

func (r *PostgresRepository) Get(ctx context.Context, id string) (*computer.Computer, error) {
	return r.one(ctx, r.db.WithContext(ctx).Where("public_id = ?", id))
}

func (r *PostgresRepository) GetByName(ctx context.Context, owner computer.Owner, name string) (*computer.Computer, error) {
	return r.one(ctx, r.db.WithContext(ctx).Where("organization_id = ? AND user_id = ? AND name = ?", owner.OrganizationID, owner.UserID, name))
}

func (r *PostgresRepository) Count(ctx context.Context, owner computer.Owner) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&computerRow{}).Where("organization_id = ? AND user_id = ?", owner.OrganizationID, owner.UserID).Count(&n).Error
	if err != nil {
		return 0, failed(ctx, err, "failed to count connected computers", "2b7e1d90-6c3f-4a58-b1e4-90d7f3a5c603")
	}
	return int(n), nil
}

func (r *PostgresRepository) Create(ctx context.Context, c computer.Computer) error {
	models, err := json.Marshal(c.Models)
	if err != nil {
		return failed(ctx, err, "failed to encode a computer's models", "2b7e1d90-6c3f-4a58-b1e4-90d7f3a5c604")
	}
	row := computerRow{PublicID: c.ID, OrganizationID: c.OrganizationID, UserID: c.UserID, Name: c.Name, SecretHash: c.SecretHash,
		Models: string(models), CreatedAt: c.CreatedAt, LastSeenAt: c.LastSeenAt}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return failed(ctx, err, "failed to register a connected computer", "2b7e1d90-6c3f-4a58-b1e4-90d7f3a5c605")
	}
	return nil
}

func (r *PostgresRepository) Update(ctx context.Context, id string, models []string, seen time.Time) error {
	raw, err := json.Marshal(models)
	if err != nil {
		return failed(ctx, err, "failed to encode a computer's models", "2b7e1d90-6c3f-4a58-b1e4-90d7f3a5c606")
	}
	return r.set(ctx, id, map[string]any{"models": gorm.Expr("?::jsonb", string(raw)), "last_seen_at": seen})
}

func (r *PostgresRepository) Seen(ctx context.Context, id string, at time.Time) error {
	return r.set(ctx, id, map[string]any{"last_seen_at": at})
}

func (r *PostgresRepository) set(ctx context.Context, id string, values map[string]any) error {
	if err := r.db.WithContext(ctx).Model(&computerRow{}).Where("public_id = ?", id).Updates(values).Error; err != nil {
		return failed(ctx, err, "failed to update a connected computer", "2b7e1d90-6c3f-4a58-b1e4-90d7f3a5c607")
	}
	return nil
}

func (r *PostgresRepository) Delete(ctx context.Context, id string) (bool, error) {
	res := r.db.WithContext(ctx).Where("public_id = ?", id).Delete(&computerRow{})
	if res.Error != nil {
		return false, failed(ctx, res.Error, "failed to remove a connected computer", "2b7e1d90-6c3f-4a58-b1e4-90d7f3a5c608")
	}
	return res.RowsAffected > 0, nil
}

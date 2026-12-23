package auth

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// RefreshTokenRecord is a row of core's refresh_tokens table. Nothing in core
// writes it: refresh tokens belong to the auth service.
type RefreshTokenRecord struct {
	ID        string     `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserID    uint       `gorm:"not null;index:idx_refresh_tokens_user"`
	TokenHash string     `gorm:"type:varchar(128);not null;uniqueIndex:idx_refresh_tokens_hash"`
	ExpiresAt time.Time  `gorm:"not null"`
	RevokedAt *time.Time `gorm:""`
	CreatedAt time.Time  `gorm:"not null;default:now()"`
}

func (RefreshTokenRecord) TableName() string {
	return "refresh_tokens"
}

// RefreshTokenStore clears core's leftover refresh tokens.
type RefreshTokenStore struct {
	db *gorm.DB
}

// NewRefreshTokenStore creates a new refresh token store.
func NewRefreshTokenStore(db *gorm.DB) *RefreshTokenStore {
	return &RefreshTokenStore{db: db}
}

// CleanExpired deletes expired or revoked tokens older than the given cutoff.
func (s *RefreshTokenStore) CleanExpired(ctx context.Context) error {
	return s.db.WithContext(ctx).
		Where("expires_at < ? OR revoked_at IS NOT NULL", time.Now().UTC()).
		Delete(&RefreshTokenRecord{}).Error
}

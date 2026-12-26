package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func liveSessionSQL(placeholder string) string {
	return `EXISTS (
    SELECT 1 FROM refresh_tokens r
    WHERE r.session_id = NULLIF(` + placeholder + `, '')::uuid
      AND r.user_id = u.id AND r.revoked_at IS NULL AND r.expires_at > now())`
}

func sessionClaim(claims jwt.MapClaims) (string, error) {
	raw, present := claims["sid"]
	if !present {
		return "", nil
	}
	text, _ := raw.(string)
	id, err := uuid.Parse(text)
	if err != nil {
		return "", ErrInvalidCredential
	}
	return id.String(), nil
}

func (s *Store) StoreRefreshToken(ctx context.Context, userID int64, sessionID, tokenHash string, expiresAt time.Time) error {
	if s == nil {
		return ErrNoCredential
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO refresh_tokens (user_id, session_id, token_hash, expires_at)
VALUES ($1, NULLIF($2, '')::uuid, $3, $4)`, userID, sessionID, tokenHash, expiresAt.UTC())
	if err != nil {
		return fmt.Errorf("store auth refresh token: %w", err)
	}
	return nil
}

func (s *Store) ValidateRefreshToken(ctx context.Context, tokenHash string) (int64, string, error) {
	if s == nil {
		return 0, "", ErrNoCredential
	}
	var userID int64
	var sessionID string
	err := s.db.QueryRowContext(ctx, `
SELECT user_id, COALESCE(session_id::text, '')
FROM refresh_tokens
WHERE token_hash = $1
  AND revoked_at IS NULL
  AND expires_at > now()
LIMIT 1`, tokenHash).Scan(&userID, &sessionID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, "", ErrInvalidCredential
		}
		return 0, "", fmt.Errorf("validate auth refresh token: %w", err)
	}
	return userID, sessionID, nil
}

func (s *Store) RevokeRefreshToken(ctx context.Context, tokenHash string) error {
	_, err := s.revokeRefreshTokens(ctx, `
SELECT u.id FROM users u JOIN refresh_tokens r ON r.user_id = u.id
WHERE r.token_hash = $1 FOR NO KEY UPDATE OF u`, `
UPDATE refresh_tokens SET revoked_at = now()
WHERE revoked_at IS NULL
  AND (token_hash = $1 OR session_id = (SELECT session_id FROM refresh_tokens WHERE token_hash = $1))`, tokenHash)
	if err != nil {
		return fmt.Errorf("revoke auth refresh token: %w", err)
	}
	return nil
}

func (s *Store) RevokeUserSessions(ctx context.Context, issuer, subject string) error {
	_, err := s.revokeRefreshTokens(ctx, `
SELECT id FROM users WHERE issuer = $1 AND subject = $2 FOR NO KEY UPDATE`, `
UPDATE refresh_tokens SET revoked_at = now()
WHERE revoked_at IS NULL
  AND user_id IN (SELECT id FROM users WHERE issuer = $1 AND subject = $2)`, issuer, subject)
	if err != nil {
		return fmt.Errorf("revoke user sessions: %w", err)
	}
	return nil
}

func (s *Store) revokeRefreshTokens(ctx context.Context, lockUser, revoke string, args ...any) (int64, error) {
	if s == nil {
		return 0, ErrNoCredential
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, lockUser, args...); err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, revoke, args...)
	if err != nil {
		return 0, err
	}
	revoked, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return revoked, tx.Commit()
}

func (s *Store) RotateRefreshToken(ctx context.Context, userID int64, sessionID, oldHash, newHash string, expiresAt time.Time) error {
	if s == nil {
		return ErrNoCredential
	}
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin refresh rotation: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	var activeID int64
	err = transaction.QueryRowContext(ctx, `
SELECT id FROM users
WHERE id = $1 AND deleted_at IS NULL AND disabled_at IS NULL
FOR SHARE`, userID).Scan(&activeID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidCredential
	}
	if err != nil {
		return fmt.Errorf("check refresh account: %w", err)
	}
	var consumedID int64
	err = transaction.QueryRowContext(ctx, `
UPDATE refresh_tokens SET revoked_at = now()
WHERE token_hash = $1 AND user_id = $2 AND revoked_at IS NULL AND expires_at > now()
  AND (session_id IS NULL OR session_id = NULLIF($3, '')::uuid)
RETURNING user_id`, oldHash, userID, sessionID).Scan(&consumedID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidCredential
	}
	if err != nil {
		return fmt.Errorf("consume refresh token: %w", err)
	}
	_, err = transaction.ExecContext(ctx, `
INSERT INTO refresh_tokens (user_id, session_id, token_hash, expires_at)
VALUES ($1, NULLIF($2, '')::uuid, $3, $4)`, consumedID, sessionID, newHash, expiresAt)
	if err != nil {
		return fmt.Errorf("store rotated refresh token: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit refresh rotation: %w", err)
	}
	return nil
}

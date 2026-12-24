package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/serviceaccount"
)

func (s *Store) SetAPIKeyAllowedIPs(ctx context.Context, keyID string, allowed []string) (apikey.Key, bool, error) {
	if s == nil {
		return apikey.Key{}, false, ErrNoCredential
	}
	if _, err := uuid.Parse(keyID); err != nil {
		return apikey.Key{}, false, nil
	}
	key, err := scanAPIKey(s.db.QueryRowContext(ctx, `
UPDATE api_keys SET allowed_ips = $2, updated_at = now()
WHERE id = $1::uuid AND service_account_id IS NULL AND revoked_at IS NULL
RETURNING `+apiKeyColumns, keyID, allowedIPsValue(allowed)))
	if errors.Is(err, sql.ErrNoRows) {
		return apikey.Key{}, false, nil
	}
	if err != nil {
		return apikey.Key{}, false, fmt.Errorf("set api key allowed ips: %w", err)
	}
	return key, true, nil
}

func (s *Store) SetServiceAccountKeyAllowedIPs(ctx context.Context, accountID int64, keyID string, allowed []string, actorID int64) (apikey.Key, error) {
	if s == nil {
		return apikey.Key{}, ErrNoCredential
	}
	key, err := scanAPIKey(s.db.QueryRowContext(ctx, `
UPDATE api_keys SET allowed_ips = $3, updated_at = now()
WHERE id::text = $2 AND service_account_id = $1 AND revoked_at IS NULL
RETURNING `+apiKeyColumns, accountID, strings.TrimSpace(keyID), allowedIPsValue(allowed)))
	if errors.Is(err, sql.ErrNoRows) {
		return apikey.Key{}, serviceaccount.ErrKeyNotFound
	}
	if err != nil {
		return apikey.Key{}, fmt.Errorf("set agent key allowed ips: %w", err)
	}
	s.auditServiceAccount(ctx, actorID, "service_account.key_ips_changed", accountID, map[string]any{
		"key_id": key.ID, "key_name": key.Name, "allowed_ips": key.AllowedIPs,
	})
	return key, nil
}

func allowedIPsValue(allowed []string) []string {
	if allowed == nil {
		return []string{}
	}
	return allowed
}

func splitAllowedIPs(joined string) []string {
	if joined == "" {
		return nil
	}
	return strings.Split(joined, ",")
}

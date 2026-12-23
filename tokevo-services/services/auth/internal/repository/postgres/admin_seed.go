package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"tokevo/auth/internal/domain/rbac"
)

func (s *Store) EnsurePlatformOwnerByEmail(ctx context.Context, email string) (int, error) {
	if s == nil {
		return 0, ErrNoCredential
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return 0, nil
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT id FROM users
WHERE lower(email) = $1 AND email_verified AND deleted_at IS NULL
ORDER BY id`, email)
	if err != nil {
		return 0, fmt.Errorf("find users for platform-owner seed: %w", err)
	}
	defer rows.Close()
	var userIDs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, fmt.Errorf("scan user for platform-owner seed: %w", err)
		}
		userIDs = append(userIDs, id)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("iterate users for platform-owner seed: %w", err)
	}
	if len(userIDs) == 0 {
		return 0, nil
	}

	roleID, err := s.systemRoleID(ctx, "platform", "owner")
	if err != nil {
		return 0, err
	}

	granted := 0
	for _, userID := range userIDs {
		principalID := strconv.FormatInt(userID, 10)
		has, err := s.hasPlatformOwnerOrAdmin(ctx, principalID)
		if err != nil {
			return granted, err
		}
		if has {
			continue
		}
		if _, err := s.Assign(ctx, rbac.AssignInput{
			PrincipalKind: rbac.PrincipalKindUser,
			PrincipalID:   principalID,
			RoleID:        roleID,
			ScopeKind:     "platform",
		}); err != nil {
			return granted, fmt.Errorf("assign platform owner to user %d: %w", userID, err)
		}
		granted++
	}
	return granted, nil
}

func (s *Store) EnsurePlatformOwnerByUserID(ctx context.Context, userID int64) (bool, error) {
	if s == nil {
		return false, ErrNoCredential
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin platform owner grant: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	granted, err := s.EnsurePlatformOwnerTx(ctx, tx, userID)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit platform owner grant: %w", err)
	}
	return granted, nil
}

func (s *Store) EnsurePlatformOwnerTx(ctx context.Context, tx *sql.Tx, userID int64) (bool, error) {
	if s == nil {
		return false, ErrNoCredential
	}
	if userID <= 0 {
		return false, ErrInvalidCredential
	}
	roleID, err := systemRoleIDOn(ctx, tx, "platform", "owner")
	if err != nil {
		return false, err
	}
	principalID := strconv.FormatInt(userID, 10)
	has, err := hasDurablePlatformRole(ctx, tx, principalID, roleID)
	if err != nil {
		return false, err
	}
	if has {
		return false, nil
	}
	if _, err := s.AssignTx(ctx, tx, rbac.AssignInput{
		PrincipalKind: rbac.PrincipalKindUser,
		PrincipalID:   principalID,
		RoleID:        roleID,
		ScopeKind:     "platform",
	}); err != nil {
		return false, fmt.Errorf("assign platform owner to user %d: %w", userID, err)
	}
	return true, nil
}

func (s *Store) systemRoleID(ctx context.Context, scopeKind, name string) (int64, error) {
	return systemRoleIDOn(ctx, s.db, scopeKind, name)
}

func systemRoleIDOn(ctx context.Context, q rowQuerier, scopeKind, name string) (int64, error) {
	var roleID int64
	err := q.QueryRowContext(ctx, `
SELECT id FROM rbac_role_definitions
WHERE scope_kind = $1 AND name = $2 AND organization_id IS NULL
ORDER BY COALESCE(is_system, false) DESC, id ASC
LIMIT 1`, scopeKind, name).Scan(&roleID)
	if err != nil {
		return 0, fmt.Errorf("resolve system role %s/%s: %w", scopeKind, name, err)
	}
	return roleID, nil
}

func hasDurablePlatformRole(ctx context.Context, q rowQuerier, principalID string, roleID int64) (bool, error) {
	var exists bool
	err := q.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM rbac_assignments a
  WHERE a.principal_kind = 'user'
    AND a.principal_id = $1
    AND a.scope_kind = 'platform'
    AND a.role_id = $2
    AND a.expires_at IS NULL
)`, principalID, roleID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check existing platform role: %w", err)
	}
	return exists, nil
}

func (s *Store) hasPlatformOwnerOrAdmin(ctx context.Context, principalID string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1
  FROM rbac_assignments a
  JOIN rbac_role_definitions r ON r.id = a.role_id
  WHERE a.principal_kind = 'user'
    AND a.principal_id = $1
    AND a.scope_kind = 'platform'
    AND r.name IN ('owner', 'admin')
    AND (a.expires_at IS NULL OR a.expires_at > now())
)`, principalID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check existing platform grant: %w", err)
	}
	return exists, nil
}

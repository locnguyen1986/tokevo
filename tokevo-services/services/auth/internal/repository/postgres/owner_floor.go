package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func lockScopeOwners(
	ctx context.Context,
	tx *sql.Tx,
	principalID, scopeKind string,
	scopeID int64,
) (isOwner bool, otherOwners int, err error) {
	if err := requireReadCommitted(ctx, tx); err != nil {
		return false, 0, err
	}
	if _, err := tx.ExecContext(ctx, `
SELECT a.id
FROM rbac_assignments a
JOIN rbac_role_definitions r ON r.id = a.role_id
WHERE a.scope_kind = $1 AND a.scope_id = $2
  AND r.name = 'owner' AND r.is_system
FOR UPDATE OF a`, scopeKind, scopeID); err != nil {
		return false, 0, fmt.Errorf("lock owner rows at scope: %w", err)
	}
	//nolint:gosec // G202: only package-level column lists and fixed placeholders are concatenated; values are bound parameters
	rows, err := tx.QueryContext(ctx, `
SELECT a.principal_id
FROM rbac_assignments a
JOIN rbac_role_definitions r ON r.id = a.role_id
JOIN users u ON u.id::text = a.principal_id
WHERE a.principal_kind = 'user'
  AND u.deleted_at IS NULL AND u.disabled_at IS NULL
  AND a.scope_kind = $1 AND a.scope_id = $2
  AND r.name = 'owner' AND r.is_system
  AND (a.expires_at IS NULL OR a.expires_at > now())
  AND `+notUnderDisabledMembership("a"), scopeKind, scopeID)
	if err != nil {
		return false, 0, fmt.Errorf("count healthy owners at scope: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var ownerPrincipal string
		if err := rows.Scan(&ownerPrincipal); err != nil {
			return false, 0, fmt.Errorf("scan owner row: %w", err)
		}
		if ownerPrincipal == principalID {
			isOwner = true
		} else {
			otherOwners++
		}
	}
	if err := rows.Err(); err != nil {
		return false, 0, fmt.Errorf("iterate owner rows: %w", err)
	}
	return isOwner, otherOwners, nil
}

var errOwnerFloorIsolation = errors.New("owner floor check requires a READ COMMITTED transaction")

func requireReadCommitted(ctx context.Context, tx *sql.Tx) error {
	var level string
	if err := tx.QueryRowContext(ctx, `SELECT current_setting('transaction_isolation')`).Scan(&level); err != nil {
		return fmt.Errorf("read transaction isolation: %w", err)
	}
	if level != "read committed" {
		return fmt.Errorf("%w (got %s)", errOwnerFloorIsolation, level)
	}
	return nil
}

func lockAnyScopeOwners(
	ctx context.Context,
	tx *sql.Tx,
	principalID, scopeKind string,
	scopeID int64,
) (isOwner bool, otherOwners int, err error) {
	rows, err := tx.QueryContext(ctx, `
SELECT a.principal_id
FROM rbac_assignments a
JOIN rbac_role_definitions r ON r.id = a.role_id
WHERE a.scope_kind = $1 AND a.scope_id = $2
  AND r.name = 'owner' AND r.is_system
  AND (a.expires_at IS NULL OR a.expires_at > now())
FOR UPDATE OF a`, scopeKind, scopeID)
	if err != nil {
		return false, 0, fmt.Errorf("lock all owner rows at scope: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var ownerPrincipal string
		if err := rows.Scan(&ownerPrincipal); err != nil {
			return false, 0, fmt.Errorf("scan owner row: %w", err)
		}
		if ownerPrincipal == principalID {
			isOwner = true
		} else {
			otherOwners++
		}
	}
	if err := rows.Err(); err != nil {
		return false, 0, fmt.Errorf("iterate owner rows: %w", err)
	}
	return isOwner, otherOwners, nil
}

func wouldOrphanScope(
	ctx context.Context,
	tx *sql.Tx,
	principalID, scopeKind string,
	scopeID int64,
) (bool, error) {
	isOwner, otherOwners, err := lockScopeOwners(ctx, tx, principalID, scopeKind, scopeID)
	if err != nil {
		return false, err
	}
	if isOwner && otherOwners == 0 {
		return true, nil
	}

	isAnyOwner, otherAnyOwners, err := lockAnyScopeOwners(ctx, tx, principalID, scopeKind, scopeID)
	if err != nil {
		return false, err
	}
	return isAnyOwner && otherAnyOwners == 0, nil
}

func countUsablePlatformAdminsExcludingRole(
	ctx context.Context,
	tx *sql.Tx,
	excludeRoleID int64,
) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `
WITH locked AS (
  -- No DISTINCT here: Postgres refuses FOR UPDATE alongside it. The join to
  -- grants can yield a row per matching permission, so the dedup moves to the
  -- outer count.
  SELECT a.id
  FROM rbac_assignments a
  JOIN rbac_role_grants g ON g.role_id = a.role_id
  JOIN rbac_permission_catalog p ON p.id = g.permission_id
  JOIN users u ON u.id::text = a.principal_id
  WHERE a.principal_kind = 'user'
    AND u.deleted_at IS NULL AND u.disabled_at IS NULL
    AND a.scope_kind = 'platform'
    AND p.name IN ('admin.users.manage','admin.workspace.manage','org.admin')
    AND (a.expires_at IS NULL OR a.expires_at > now())
    AND ($1 = 0 OR a.role_id <> $1)
  FOR UPDATE OF a
)
SELECT count(DISTINCT id) FROM locked`, excludeRoleID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count platform admins: %w", err)
	}
	return n, nil
}

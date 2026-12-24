package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/rbac"
)

const memberSyncLockTimeout = "5s"

func setMemberSyncLockTimeout(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `SET LOCAL lock_timeout = '`+memberSyncLockTimeout+`'`); err != nil {
		return fmt.Errorf("set membership sync lock_timeout: %w", err)
	}
	return nil
}

func lockMembershipsTx(ctx context.Context, tx *sql.Tx, orgID int64, userIDs ...int64) (map[int64]bool, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT user_id, disabled_at IS NOT NULL FROM memberships
WHERE organization_id = $1 AND user_id = ANY($2::bigint[])
ORDER BY user_id
FOR UPDATE`, orgID, userIDs)
	if err != nil {
		return nil, fmt.Errorf("lock memberships: %w", err)
	}
	defer rows.Close()
	disabled := map[int64]bool{}
	for rows.Next() {
		var userID int64
		var off bool
		if err := rows.Scan(&userID, &off); err != nil {
			return nil, fmt.Errorf("scan locked membership: %w", err)
		}
		disabled[userID] = off
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate locked memberships: %w", err)
	}
	return disabled, nil
}

func reconcileTeamGrantOrgTx(ctx context.Context, tx *sql.Tx, orgID int64, teamIDs []int64) error {
	if len(teamIDs) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE rbac_assignments SET organization_id = $1
WHERE id IN (
  SELECT id FROM rbac_assignments
  WHERE scope_kind = 'team' AND scope_id = ANY($2::bigint[]) AND organization_id IS NULL
  ORDER BY id
  FOR UPDATE)
  AND organization_id IS NULL
  AND EXISTS (SELECT 1 FROM organizations WHERE id = $1)`, orgID, teamIDs); err != nil {
		return fmt.Errorf("reconcile team grant organization: %w", err)
	}
	return nil
}

func notUnderDisabledMembership(alias string) string {
	return `NOT EXISTS (
    SELECT 1 FROM memberships dm
    WHERE dm.organization_id = CASE WHEN ` + alias + `.scope_kind = 'org' THEN ` + alias + `.scope_id ELSE ` + alias + `.organization_id END
      AND dm.user_id::text = ` + alias + `.principal_id
      AND dm.disabled_at IS NOT NULL)`
}

func (s *Store) SyncMembershipState(ctx context.Context, orgID, userID int64, disabled bool, teamIDs ...int64) error {
	if s == nil {
		return ErrNoCredential
	}
	if orgID <= 0 || userID <= 0 {
		return rbac.ErrInvalidScopeID
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin membership state sync: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if err := setMemberSyncLockTimeout(ctx, tx); err != nil {
		return err
	}
	locked, err := lockMembershipsTx(ctx, tx, orgID, userID)
	if err != nil {
		return err
	}
	wasDisabled, found := locked[userID]
	if err := reconcileTeamGrantOrgTx(ctx, tx, orgID, teamIDs); err != nil {
		return err
	}
	if disabled && found && !wasDisabled {
		if err := refuseOrphaningDisableTx(ctx, tx, orgID, userID); err != nil {
			return err
		}
	}
	if err := applyMembershipDisabledTx(ctx, tx, orgID, userID, disabled); err != nil {
		return err
	}
	if err := bumpRBACVersionTx(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit membership state sync: %w", err)
	}
	tx = nil
	action := "membership.enable"
	if disabled {
		action = "membership.disable"
	}
	s.recordAudit(ctx, auditEntry{Action: action, TargetKind: "org", TargetID: orgID,
		After: jsonObject(map[string]any{"principal_id": strconv.FormatInt(userID, 10)})})
	return nil
}

func refuseOrphaningDisableTx(ctx context.Context, tx *sql.Tx, orgID, userID int64) error {
	principalID := strconv.FormatInt(userID, 10)
	rows, err := tx.QueryContext(ctx, `
SELECT a.scope_kind, a.scope_id
FROM rbac_assignments a
JOIN rbac_role_definitions r ON r.id = a.role_id
WHERE a.principal_kind = 'user' AND a.principal_id = $1
  AND r.name = 'owner' AND r.is_system
  AND (a.expires_at IS NULL OR a.expires_at > now())
  AND ((a.scope_kind = 'org' AND a.scope_id = $2)
    OR (a.scope_kind = 'team' AND a.organization_id = $2))
ORDER BY a.scope_kind, a.scope_id`, principalID, orgID)
	if err != nil {
		return fmt.Errorf("list owned scopes: %w", err)
	}
	type scope struct {
		kind string
		id   int64
	}
	owned, err := func() ([]scope, error) {
		defer rows.Close()
		var out []scope
		for rows.Next() {
			var sc scope
			if err := rows.Scan(&sc.kind, &sc.id); err != nil {
				return nil, fmt.Errorf("scan owned scope: %w", err)
			}
			out = append(out, sc)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate owned scopes: %w", err)
		}
		return out, nil
	}()
	if err != nil {
		return err
	}
	for _, sc := range owned {
		isOwner, others, err := lockScopeOwners(ctx, tx, principalID, sc.kind, sc.id)
		if err != nil {
			return err
		}
		if isOwner && others == 0 {
			if sc.kind == "team" {
				return ErrMembershipLastTeamOwner
			}
			return rbac.ErrScopeOwnerFloor
		}
	}
	return nil
}

var ErrMembershipLastTeamOwner = errors.New("disabling this membership would leave a team without a healthy owner")

var ErrTransferToDisabledMember = errors.New("the recipient's membership in this organization is disabled")

func applyMembershipDisabledTx(ctx context.Context, tx *sql.Tx, orgID, userID int64, disabled bool) error {
	if disabled {
		if _, err := tx.ExecContext(ctx, `
UPDATE memberships
SET disabled_at = COALESCE(disabled_at, now()), status = 'disabled', updated_at = now()
WHERE organization_id = $1 AND user_id = $2`, orgID, userID); err != nil {
			return fmt.Errorf("disable membership: %w", err)
		}
		if err := disableOrgBoundKeysTx(ctx, tx, orgID, userID, apikey.DisabledReasonOrgMembershipDisabled); err != nil {
			return err
		}
		return clearActiveOrgTx(ctx, tx, orgID, userID)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE memberships
SET disabled_at = NULL, status = 'active', updated_at = now()
WHERE organization_id = $1 AND user_id = $2 AND disabled_at IS NOT NULL`, orgID, userID); err != nil {
		return fmt.Errorf("enable membership: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE api_keys
SET disabled_at = NULL, disabled_reason = NULL, updated_at = now()
WHERE user_id = $1 AND organization_id = $2
  AND revoked_at IS NULL
  AND disabled_reason = $3`, userID, orgID, apikey.DisabledReasonOrgMembershipDisabled); err != nil {
		return fmt.Errorf("re-enable org-bound api keys: %w", err)
	}
	return nil
}

func disableOrgBoundKeysTx(ctx context.Context, tx *sql.Tx, orgID, userID int64, reason string) error {
	query := `
UPDATE api_keys
SET disabled_at = now(), disabled_reason = $3, updated_at = now()
WHERE user_id = $1 AND organization_id = $2 AND revoked_at IS NULL
  AND disabled_at IS NULL`
	if reason == apikey.DisabledReasonOrgMembershipRemoved {
		query = `
UPDATE api_keys
SET disabled_at = COALESCE(disabled_at, now()), disabled_reason = $3, updated_at = now()
WHERE user_id = $1 AND organization_id = $2 AND revoked_at IS NULL
  AND disabled_reason IS DISTINCT FROM $3`
	}
	if _, err := tx.ExecContext(ctx, query, userID, orgID, reason); err != nil {
		return fmt.Errorf("disable org-bound api keys: %w", err)
	}
	return nil
}

func clearActiveOrgTx(ctx context.Context, tx *sql.Tx, orgID, userID int64) error {
	if _, err := tx.ExecContext(ctx, `
UPDATE users SET active_organization_id = NULL, updated_at = now()
WHERE id = $1 AND active_organization_id = $2`, userID, orgID); err != nil {
		return fmt.Errorf("clear active organization: %w", err)
	}
	return nil
}

func bumpRBACVersionTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `
UPDATE rbac_meta SET schema_version = schema_version + 1, updated_at = now() WHERE id = 1`); err != nil {
		return fmt.Errorf("bump auth rbac version: %w", err)
	}
	return nil
}

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/rbac"
)

var ErrUnknownPrincipal = errors.New("rbac: unknown principal (no auth identity)")

func (s *Store) principalExists(ctx context.Context, userID int64) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND deleted_at IS NULL)`, userID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check principal exists: %w", err)
	}
	return exists, nil
}

func (s *Store) SyncTeamMember(ctx context.Context, teamID, userID, orgID int64, roleName string) error {
	if s == nil {
		return ErrNoCredential
	}
	roleName = strings.ToLower(strings.TrimSpace(roleName))
	if teamID <= 0 || userID <= 0 || roleName == "" {
		return rbac.ErrInvalidScopeID
	}
	if exists, err := s.principalExists(ctx, userID); err != nil {
		return err
	} else if !exists {
		return ErrUnknownPrincipal
	}
	principalID := strconv.FormatInt(userID, 10)

	roleID, err := s.systemRoleID(ctx, "team", roleName)
	if err != nil {
		return fmt.Errorf("%w: team/%s", rbac.ErrInvalidRole, roleName)
	}
	return s.replacePrincipalAtScope(ctx, principalID, roleID, "team", teamID, orgID, true)
}

func (s *Store) SyncTeamOwner(ctx context.Context, teamID, userID, orgID int64) error {
	if s == nil {
		return ErrNoCredential
	}
	if teamID <= 0 || userID <= 0 {
		return rbac.ErrInvalidScopeID
	}
	if exists, err := s.principalExists(ctx, userID); err != nil {
		return err
	} else if !exists {
		return ErrUnknownPrincipal
	}
	roleID, err := s.systemRoleID(ctx, "team", "owner")
	if err != nil {
		return err
	}
	return s.replacePrincipalAtScope(ctx, strconv.FormatInt(userID, 10), roleID, "team", teamID, orgID, false)
}

func (s *Store) SyncTeamMemberRemoval(ctx context.Context, teamID, userID int64) error {
	if s == nil {
		return ErrNoCredential
	}
	if teamID <= 0 || userID <= 0 {
		return rbac.ErrInvalidScopeID
	}
	return s.removePrincipalAtScope(ctx, strconv.FormatInt(userID, 10), "team", teamID)
}

func (s *Store) SyncOrgMemberRemoval(ctx context.Context, orgID, userID int64) error {
	if s == nil {
		return ErrNoCredential
	}
	if orgID <= 0 || userID <= 0 {
		return rbac.ErrInvalidScopeID
	}
	principalID := strconv.FormatInt(userID, 10)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin org member removal: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if err := setMemberSyncLockTimeout(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM memberships WHERE organization_id = $1 AND user_id = $2`, orgID, userID); err != nil {
		return fmt.Errorf("delete membership mirror: %w", err)
	}
	orphans, err := wouldOrphanScope(ctx, tx, principalID, "org", orgID)
	if err != nil {
		return err
	}
	if orphans {
		return rbac.ErrScopeOwnerFloor
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM rbac_assignments
WHERE principal_kind = 'user' AND principal_id = $1 AND scope_kind = 'org' AND scope_id = $2`,
		principalID, orgID); err != nil {
		return fmt.Errorf("delete assignments at scope: %w", err)
	}
	if err := disableOrgBoundKeysTx(ctx, tx, orgID, userID, apikey.DisabledReasonOrgMembershipRemoved); err != nil {
		return err
	}
	if err := clearActiveOrgTx(ctx, tx, orgID, userID); err != nil {
		return err
	}
	if err := bumpRBACVersionTx(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit org member removal: %w", err)
	}
	tx = nil
	s.recordAudit(ctx, auditEntry{Action: "membership.remove", TargetKind: "org", TargetID: orgID,
		Before: jsonObject(map[string]any{"principal_id": principalID})})
	return nil
}

func (s *Store) PurgeScopeAssignments(ctx context.Context, scopeKind string, scopeID int64) error {
	if s == nil {
		return ErrNoCredential
	}
	scopeKind = strings.ToLower(strings.TrimSpace(scopeKind))
	if scopeKind == "" || scopeKind == "platform" || !rbac.IsValidScopeKind(scopeKind) {
		return rbac.ErrInvalidScopeKind
	}
	if scopeID <= 0 {
		return rbac.ErrInvalidScopeID
	}
	if _, err := s.db.ExecContext(ctx, `
DELETE FROM rbac_assignments WHERE scope_kind = $1 AND scope_id = $2`, scopeKind, scopeID); err != nil {
		return fmt.Errorf("purge scope assignments: %w", err)
	}
	s.recordAudit(ctx, auditEntry{Action: "scope.purge", TargetKind: scopeKind, TargetID: scopeID})
	return s.bumpRBACVersion(ctx)
}

func (s *Store) replacePrincipalAtScope(ctx context.Context, principalID string, roleID int64, scopeKind string, scopeID, orgID int64, keepOwner bool) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin replace-at-scope: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	if keepOwner {
		const own = `
SELECT EXISTS (
  SELECT 1 FROM rbac_role_definitions r
  WHERE r.id = a.role_id AND r.name = 'owner' AND r.is_system
    AND (a.expires_at IS NULL OR a.expires_at > now()))
FROM rbac_assignments a
WHERE a.principal_kind = 'user' AND a.principal_id = $1 AND a.scope_kind = $2 AND a.scope_id = $3`
		if _, err := tx.ExecContext(ctx, own+` FOR UPDATE OF a`, principalID, scopeKind, scopeID); err != nil {
			return fmt.Errorf("lock assignments at scope: %w", err)
		}
		var isOwner bool
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(bool_or(o.owner), false) FROM (`+own+`) AS o(owner)`,
			principalID, scopeKind, scopeID).Scan(&isOwner); err != nil {
			return fmt.Errorf("check ownership at scope: %w", err)
		}
		if isOwner {
			return nil
		}
	}

	var alreadyExact bool
	if err := tx.QueryRowContext(ctx, `
SELECT count(*) = 1
  AND COALESCE(bool_and(role_id = $4 AND (expires_at IS NULL OR expires_at > now())
    AND organization_id IS NOT DISTINCT FROM (SELECT id FROM organizations WHERE id = $5)), false)
FROM rbac_assignments
WHERE principal_kind = 'user' AND principal_id = $1
  AND scope_kind = $2 AND scope_id = $3`, principalID, scopeKind, scopeID, roleID, orgRef(orgID)).Scan(&alreadyExact); err != nil {
		return fmt.Errorf("check existing assignment: %w", err)
	}
	if alreadyExact {
		return nil
	}

	if _, err := tx.ExecContext(ctx, `
DELETE FROM rbac_assignments
WHERE principal_kind = 'user' AND principal_id = $1 AND scope_kind = $2 AND scope_id = $3`,
		principalID, scopeKind, scopeID); err != nil {
		return fmt.Errorf("clear prior assignments at scope: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO rbac_assignments (public_id, principal_kind, principal_id, role_id, scope_kind, scope_id, organization_id)
VALUES ($1, 'user', $2, $3, $4, $5, (SELECT id FROM organizations WHERE id = $6))`,
		newRBACPublicID("rba"), principalID, roleID, scopeKind, scopeID, orgRef(orgID)); err != nil {
		return fmt.Errorf("insert assignment at scope: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE rbac_meta SET schema_version = schema_version + 1, updated_at = now() WHERE id = 1`); err != nil {
		return fmt.Errorf("bump auth rbac version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace-at-scope: %w", err)
	}
	tx = nil
	s.recordAudit(ctx, auditEntry{Action: "membership.role.set", TargetKind: scopeKind, TargetID: scopeID,
		After: jsonObject(map[string]any{"principal_id": principalID, "role_id": roleID})})
	return nil
}

func (s *Store) removePrincipalAtScope(ctx context.Context, principalID, scopeKind string, scopeID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin remove-at-scope: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	orphans, err := wouldOrphanScope(ctx, tx, principalID, scopeKind, scopeID)
	if err != nil {
		return err
	}
	if orphans {
		return rbac.ErrScopeOwnerFloor
	}

	if _, err := tx.ExecContext(ctx, `
DELETE FROM rbac_assignments
WHERE principal_kind = 'user' AND principal_id = $1 AND scope_kind = $2 AND scope_id = $3`,
		principalID, scopeKind, scopeID); err != nil {
		return fmt.Errorf("delete assignments at scope: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE rbac_meta SET schema_version = schema_version + 1, updated_at = now() WHERE id = 1`); err != nil {
		return fmt.Errorf("bump auth rbac version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit remove-at-scope: %w", err)
	}
	tx = nil
	s.recordAudit(ctx, auditEntry{Action: "membership.remove", TargetKind: scopeKind, TargetID: scopeID,
		Before: jsonObject(map[string]any{"principal_id": principalID})})
	return nil
}

func orgRef(orgID int64) any {
	if orgID > 0 {
		return orgID
	}
	return nil
}

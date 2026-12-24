package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"tokevo/auth/internal/domain/rbac"
)

type OrgMirror struct {
	ID         int64
	PublicID   string
	Slug       string
	Name       string
	ArchivedAt *time.Time
	IsPersonal bool
}

func (s *Store) SyncOrganizationMirror(ctx context.Context, in OrgMirror) error {
	if s == nil {
		return ErrNoCredential
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO organizations (id, public_id, slug, name, archived_at, is_personal, created_at, updated_at)
VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, now(), now())
ON CONFLICT (id) DO UPDATE SET
  public_id = EXCLUDED.public_id,
  slug = EXCLUDED.slug,
  name = EXCLUDED.name,
  -- A deleted organization stays archived: facts can arrive out of order.
  archived_at = CASE WHEN organizations.deleted_at IS NULL THEN EXCLUDED.archived_at ELSE organizations.archived_at END,
  is_personal = EXCLUDED.is_personal,
  updated_at = now()`,
		in.ID, in.PublicID, in.Slug, in.Name, in.ArchivedAt, in.IsPersonal); err != nil {
		return fmt.Errorf("sync organization mirror: %w", err)
	}
	return nil
}

func (s *Store) SyncMembershipMirror(ctx context.Context, orgID, userID int64, roleName string) error {
	return s.SyncMembershipMirrorState(ctx, orgID, userID, roleName, nil)
}

func (s *Store) SyncMembershipMirrorState(ctx context.Context, orgID, userID int64, roleName string, disabled *bool, teamIDs ...int64) error {
	if disabled != nil {
		return s.SyncMembershipState(ctx, orgID, userID, *disabled, teamIDs...)
	}
	return s.syncMembershipRole(ctx, orgID, userID, roleName)
}

func (s *Store) syncMembershipRole(ctx context.Context, orgID, userID int64, roleName string) error {
	if s == nil {
		return ErrNoCredential
	}
	if exists, err := s.principalExists(ctx, userID); err != nil {
		return err
	} else if !exists {
		return ErrUnknownPrincipal
	}

	var roleID int64
	haveRole := true
	err := s.db.QueryRowContext(ctx, `
SELECT id FROM rbac_role_definitions
WHERE scope_kind = 'org' AND name = $1
ORDER BY COALESCE(is_system, false) DESC, id ASC
LIMIT 1`, roleName).Scan(&roleID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("resolve org role for sync: %w", err)
		}
		haveRole = false
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin membership sync: %w", err)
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
INSERT INTO memberships (organization_id, user_id, role_name, status, created_at, updated_at)
VALUES ($1, $2, $3, 'active', now(), now())
ON CONFLICT (organization_id, user_id) DO UPDATE SET
  role_name = EXCLUDED.role_name,
  status = CASE WHEN memberships.disabled_at IS NULL THEN 'active' ELSE 'disabled' END,
  updated_at = now()`, orgID, userID, roleName); err != nil {
		return fmt.Errorf("sync membership mirror: %w", err)
	}

	principalID := strconv.FormatInt(userID, 10)
	replacedAssignment := false
	if haveRole {
		var alreadyExact bool
		if err := tx.QueryRowContext(ctx, `
SELECT count(*) = 1
  AND COALESCE(bool_and(role_id = $3 AND (expires_at IS NULL OR expires_at > now())), false)
FROM rbac_assignments
WHERE principal_kind = 'user' AND principal_id = $1
  AND scope_kind = 'org' AND scope_id = $2`, principalID, orgID, roleID).Scan(&alreadyExact); err != nil {
			return fmt.Errorf("check existing org assignment: %w", err)
		}
		if !alreadyExact {
			if roleName != "owner" {
				orphans, err := wouldOrphanScope(ctx, tx, principalID, "org", orgID)
				if err != nil {
					return err
				}
				if orphans {
					return rbac.ErrScopeOwnerFloor
				}
			}
			if _, err := tx.ExecContext(ctx, `
DELETE FROM rbac_assignments
WHERE principal_kind = 'user' AND principal_id = $1 AND scope_kind = 'org' AND scope_id = $2`,
				principalID, orgID); err != nil {
				return fmt.Errorf("clear prior org assignment for sync: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO rbac_assignments (public_id, principal_kind, principal_id, role_id, scope_kind, scope_id, organization_id)
VALUES ($1, 'user', $2, $3, 'org', $4, (SELECT id FROM organizations WHERE id = $5))`,
				newRBACPublicID("rba"), principalID, roleID, orgID, orgID); err != nil {
				return fmt.Errorf("assign org role for sync: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `
UPDATE rbac_meta SET schema_version = schema_version + 1, updated_at = now() WHERE id = 1`); err != nil {
				return fmt.Errorf("bump auth rbac version: %w", err)
			}
			replacedAssignment = true
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit membership sync: %w", err)
	}
	tx = nil
	if replacedAssignment {
		s.recordAudit(ctx, auditEntry{Action: "membership.role.set", TargetKind: "org", TargetID: orgID,
			After: jsonObject(map[string]any{"principal_id": principalID, "role_id": roleID})})
	}
	return nil
}

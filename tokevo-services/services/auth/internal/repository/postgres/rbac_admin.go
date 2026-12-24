package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"tokevo/contract/utils/idgen"

	"tokevo/auth/internal/domain/rbac"
)

var rbacIDFallbackSeq atomic.Uint64

func newRBACPublicID(prefix string) string {
	id, err := idgen.GenerateSecureID(prefix, 16)
	if err != nil {
		return fmt.Sprintf("%s_fb_%d_%d", prefix, time.Now().UnixNano(), rbacIDFallbackSeq.Add(1))
	}
	return id
}

func (s *Store) ListRoles(ctx context.Context, scopeKind string, organizationID int64) ([]rbac.RoleDefinition, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	q := strings.Builder{}
	q.WriteString(`
SELECT id, public_id, name, display_name, COALESCE(description, ''), scope_kind,
       is_system, organization_id, created_at, updated_at
FROM rbac_role_definitions
WHERE 1=1`)
	args := []any{}
	idx := 1
	if scopeKind != "" {
		fmt.Fprintf(&q, " AND scope_kind = $%d", idx)
		args = append(args, scopeKind)
		idx++
	}
	if organizationID != 0 {
		fmt.Fprintf(&q, " AND (organization_id = $%d OR organization_id IS NULL)", idx)
		args = append(args, organizationID)
	}
	q.WriteString(" ORDER BY is_system DESC, scope_kind, name")
	rows, err := s.db.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("list auth rbac roles: %w", err)
	}
	defer rows.Close()
	var out []rbac.RoleDefinition
	for rows.Next() {
		role, err := scanRoleDefinition(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, role)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate auth rbac roles: %w", err)
	}
	return out, nil
}

func (s *Store) CreateRole(ctx context.Context, in rbac.CreateRoleInput) (rbac.RoleDefinition, error) {
	if s == nil {
		return rbac.RoleDefinition{}, ErrNoCredential
	}
	return rbac.RoleDefinition{}, rbac.ErrRoleModelFrozen
}

func (s *Store) UpdateRole(ctx context.Context, roleID int64, in rbac.UpdateRoleInput) (rbac.RoleDefinition, error) {
	if s == nil {
		return rbac.RoleDefinition{}, ErrNoCredential
	}
	var role rbac.RoleDefinition
	if err := s.withVersionBump(ctx, "auth rbac role update", func(tx *sql.Tx) error {
		var isSystem bool
		err := tx.QueryRowContext(ctx, `
SELECT is_system FROM rbac_role_definitions WHERE id = $1`, roleID).Scan(&isSystem)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return rbac.ErrInvalidRole
			}
			return fmt.Errorf("load auth rbac role: %w", err)
		}
		if isSystem {
			return rbac.ErrSystemRoleImmutable
		}
		row := tx.QueryRowContext(ctx, `
UPDATE rbac_role_definitions
SET display_name = COALESCE(NULLIF($2, ''), display_name),
    description = COALESCE(NULLIF($3, ''), description),
    updated_at = now()
WHERE id = $1
RETURNING id, public_id, name, display_name, COALESCE(description, ''), scope_kind,
          is_system, organization_id, created_at, updated_at`, roleID, in.DisplayName, in.Description,
		)
		if err := scanRoleDefinitionRow(row, &role); err != nil {
			return fmt.Errorf("update auth rbac role: %w", err)
		}
		return nil
	}); err != nil {
		return rbac.RoleDefinition{}, err
	}
	return role, nil
}

func (s *Store) DeleteRole(ctx context.Context, roleID int64) error {
	if s == nil {
		return ErrNoCredential
	}
	if err := s.withVersionBump(ctx, "auth rbac role delete", func(tx *sql.Tx) error {
		var isSystem bool
		err := tx.QueryRowContext(ctx, `
SELECT is_system FROM rbac_role_definitions WHERE id = $1`, roleID).Scan(&isSystem)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return rbac.ErrInvalidRole
			}
			return fmt.Errorf("load auth rbac role: %w", err)
		}
		if isSystem {
			return rbac.ErrSystemRoleImmutable
		}
		total, err := countUsablePlatformAdminsExcludingRole(ctx, tx, 0)
		if err != nil {
			return err
		}
		remaining, err := countUsablePlatformAdminsExcludingRole(ctx, tx, roleID)
		if err != nil {
			return err
		}
		if total > 0 && remaining == 0 {
			return rbac.ErrLastPlatformAdminFloor
		}
		if _, err := tx.ExecContext(ctx, `
DELETE FROM rbac_role_definitions WHERE id = $1`, roleID); err != nil {
			return fmt.Errorf("delete auth rbac role: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}
	s.recordAudit(ctx, auditEntry{Action: "role.delete", TargetKind: "role", TargetID: roleID})
	return nil
}

func (s *Store) AssignmentScopeKind(ctx context.Context, publicID string) (string, error) {
	if s == nil {
		return "", ErrNoCredential
	}
	var kind string
	err := s.db.QueryRowContext(ctx, `
SELECT scope_kind FROM rbac_assignments WHERE public_id = $1`, publicID).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return "", rbac.ErrAssignmentNotFound
	}
	if err != nil {
		return "", fmt.Errorf("load assignment scope: %w", err)
	}
	return kind, nil
}

func (s *Store) Assign(ctx context.Context, in rbac.AssignInput) (rbac.Assignment, error) {
	if s == nil {
		return rbac.Assignment{}, ErrNoCredential
	}
	var assignment rbac.Assignment
	if err := s.withVersionBump(ctx, "auth rbac assign", func(tx *sql.Tx) error {
		var err error
		assignment, err = assignInTx(ctx, tx, in)
		return err
	}); err != nil {
		return rbac.Assignment{}, err
	}
	s.recordAudit(ctx, assignmentAuditEntry(in, assignment))
	return assignment, nil
}

func (s *Store) AssignTx(ctx context.Context, tx *sql.Tx, in rbac.AssignInput) (rbac.Assignment, error) {
	if s == nil {
		return rbac.Assignment{}, ErrNoCredential
	}
	assignment, err := assignInTx(ctx, tx, in)
	if err != nil {
		return rbac.Assignment{}, err
	}
	if err := bumpRBACVersion(ctx, tx); err != nil {
		return rbac.Assignment{}, err
	}
	if err := insertAudit(ctx, tx, assignmentAuditEntry(in, assignment)); err != nil {
		return rbac.Assignment{}, fmt.Errorf("record assignment audit: %w", err)
	}
	return assignment, nil
}

func assignmentAuditEntry(in rbac.AssignInput, assignment rbac.Assignment) auditEntry {
	return auditEntry{Action: "assignment.create", TargetKind: "assignment", TargetID: assignment.ID,
		ActorID: in.GrantedByUserID,
		After: jsonObject(map[string]any{
			"principal_kind": string(in.PrincipalKind), "principal_id": in.PrincipalID,
			"role_id": in.RoleID, "scope_kind": in.ScopeKind,
		})}
}

func assignInTx(ctx context.Context, tx *sql.Tx, in rbac.AssignInput) (rbac.Assignment, error) {
	publicID := newRBACPublicID("rba")

	var roleScope, roleName string
	err := tx.QueryRowContext(ctx, `
SELECT scope_kind, name FROM rbac_role_definitions WHERE id = $1`, in.RoleID).Scan(&roleScope, &roleName)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return rbac.Assignment{}, rbac.ErrInvalidRole
		}
		return rbac.Assignment{}, fmt.Errorf("load auth rbac role for assign: %w", err)
	}
	if roleScope != in.ScopeKind {
		return rbac.Assignment{}, fmt.Errorf("%w: role scope %s does not match assignment scope %s",
			rbac.ErrInvalidScopeKind, roleScope, in.ScopeKind)
	}
	if roleName == "owner" && (in.ScopeKind == "org" || in.ScopeKind == "team") {
		return rbac.Assignment{}, rbac.ErrOwnerNotAssignable
	}

	if in.ExpiresAt != nil {
		var isRecoveryRole bool
		if err := tx.QueryRowContext(ctx, `
SELECT (r.name = 'owner' AND r.is_system)
    OR ($2 = 'platform' AND EXISTS (
          SELECT 1
          FROM rbac_role_grants g
          JOIN rbac_permission_catalog p ON p.id = g.permission_id
          WHERE g.role_id = r.id
            AND p.name IN ('admin.users.manage','admin.workspace.manage','org.admin')))
FROM rbac_role_definitions r WHERE r.id = $1`,
			in.RoleID, in.ScopeKind).Scan(&isRecoveryRole); err != nil {
			return rbac.Assignment{}, fmt.Errorf("load role for expiry guard: %w", err)
		}
		if isRecoveryRole {
			return rbac.Assignment{}, rbac.ErrRecoveryRoleCannotExpire
		}
	}

	upsert := `
INSERT INTO rbac_assignments (
  public_id, principal_kind, principal_id, role_id, scope_kind, scope_id,
  organization_id, granted_by_user_id, expires_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (principal_kind, principal_id, role_id) WHERE scope_kind = 'platform'
DO UPDATE SET expires_at = EXCLUDED.expires_at, granted_by_user_id = EXCLUDED.granted_by_user_id
RETURNING id, public_id, principal_kind, principal_id, role_id, scope_kind, scope_id,
          organization_id, granted_by_user_id, granted_at, expires_at`
	if in.ScopeKind != "platform" {
		upsert = `
INSERT INTO rbac_assignments (
  public_id, principal_kind, principal_id, role_id, scope_kind, scope_id,
  organization_id, granted_by_user_id, expires_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (principal_kind, principal_id, role_id, scope_kind, scope_id) WHERE scope_kind <> 'platform'
DO UPDATE SET expires_at = EXCLUDED.expires_at, granted_by_user_id = EXCLUDED.granted_by_user_id
RETURNING id, public_id, principal_kind, principal_id, role_id, scope_kind, scope_id,
          organization_id, granted_by_user_id, granted_at, expires_at`
	}
	var assignment rbac.Assignment
	row := tx.QueryRowContext(ctx, upsert,
		publicID, string(in.PrincipalKind), in.PrincipalID, in.RoleID, in.ScopeKind, in.ScopeID,
		in.OrganizationID, in.GrantedByUserID, in.ExpiresAt,
	)
	if err := scanAssignmentRow(row, &assignment); err != nil {
		return rbac.Assignment{}, fmt.Errorf("upsert auth rbac assignment: %w", err)
	}
	return assignment, nil
}

func (s *Store) Revoke(ctx context.Context, assignmentPublicID string) error {
	if s == nil {
		return ErrNoCredential
	}
	publicID := strings.TrimSpace(assignmentPublicID)
	if publicID == "" {
		return rbac.ErrAssignmentNotFound
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin auth rbac revoke: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	var (
		assignmentID  int64
		principalKind string
		principalID   string
		scopeKind     string
		scopeID       sql.NullInt64
		roleID        int64
		roleName      string
	)
	err = tx.QueryRowContext(ctx, `
SELECT a.id, a.principal_kind, a.principal_id, a.scope_kind, a.scope_id, a.role_id, r.name
FROM rbac_assignments a
JOIN rbac_role_definitions r ON r.id = a.role_id
WHERE a.public_id = $1`, publicID).
		Scan(&assignmentID, &principalKind, &principalID, &scopeKind, &scopeID, &roleID, &roleName)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return rbac.ErrAssignmentNotFound
		}
		return fmt.Errorf("load auth rbac assignment: %w", err)
	}

	if scopeKind == "platform" {
		others := map[int64]struct{}{}
		if err := func() error {
			rows, err := tx.QueryContext(ctx, `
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
FOR UPDATE OF a`)
			if err != nil {
				return fmt.Errorf("check platform admin floor: %w", err)
			}
			defer rows.Close()
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					return fmt.Errorf("scan platform admin row: %w", err)
				}
				if id != assignmentID {
					others[id] = struct{}{}
				}
			}
			if err := rows.Err(); err != nil {
				return fmt.Errorf("iterate platform admin rows: %w", err)
			}
			return nil
		}(); err != nil {
			return err
		}
		if len(others) == 0 {
			return rbac.ErrLastPlatformAdminFloor
		}
	}

	if (scopeKind == "org" || scopeKind == "team") && roleName == "owner" &&
		scopeID.Valid {
		orphans, err := wouldOrphanScope(ctx, tx, principalID, scopeKind, scopeID.Int64)
		if err != nil {
			return err
		}
		if orphans {
			return rbac.ErrScopeOwnerFloor
		}
	}

	if _, err := tx.ExecContext(ctx, `
DELETE FROM rbac_assignments WHERE id = $1`, assignmentID); err != nil {
		return fmt.Errorf("delete auth rbac assignment: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE rbac_meta SET schema_version = schema_version + 1, updated_at = now() WHERE id = 1`); err != nil {
		return fmt.Errorf("bump auth rbac version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit auth rbac revoke: %w", err)
	}
	tx = nil
	s.recordAudit(ctx, auditEntry{Action: "assignment.revoke", TargetKind: "assignment", TargetID: assignmentID,
		Before: jsonObject(map[string]any{"scope_kind": scopeKind, "role_id": roleID})})
	return nil
}

func (s *Store) ListAssignments(ctx context.Context, principalKind rbac.PrincipalKind, principalID, scopeKind string, scopeID int64) ([]rbac.Assignment, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	q := strings.Builder{}
	q.WriteString(`
SELECT id, public_id, principal_kind, principal_id, role_id, scope_kind, scope_id,
       organization_id, granted_by_user_id, granted_at, expires_at
FROM rbac_assignments
WHERE 1=1`)
	args := []any{}
	idx := 1
	if principalKind != "" {
		fmt.Fprintf(&q, " AND principal_kind = $%d", idx)
		args = append(args, string(principalKind))
		idx++
	}
	if strings.TrimSpace(principalID) != "" {
		fmt.Fprintf(&q, " AND principal_id = $%d", idx)
		args = append(args, principalID)
		idx++
	}
	if scopeKind != "" {
		fmt.Fprintf(&q, " AND scope_kind = $%d", idx)
		args = append(args, scopeKind)
		idx++
	}
	if scopeID != 0 {
		fmt.Fprintf(&q, " AND scope_id = $%d", idx)
		args = append(args, scopeID)
	}
	q.WriteString(" ORDER BY granted_at DESC")

	rows, err := s.db.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("list auth rbac assignments: %w", err)
	}
	defer rows.Close()
	var out []rbac.Assignment
	for rows.Next() {
		var a rbac.Assignment
		if err := scanAssignment(rows, &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate auth rbac assignments: %w", err)
	}
	return out, nil
}

func (s *Store) bumpRBACVersion(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
UPDATE rbac_meta SET schema_version = schema_version + 1, updated_at = now() WHERE id = 1`); err != nil {
		return fmt.Errorf("bump auth rbac version: %w", err)
	}
	return nil
}

func (s *Store) withVersionBump(ctx context.Context, label string, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin %s: %w", label, err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := bumpRBACVersion(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit %s: %w", label, err)
	}
	tx = nil
	return nil
}

func bumpRBACVersion(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `
UPDATE rbac_meta SET schema_version = schema_version + 1, updated_at = now() WHERE id = 1`); err != nil {
		return fmt.Errorf("bump auth rbac version: %w", err)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRoleDefinition(scanner rowScanner) (rbac.RoleDefinition, error) {
	var role rbac.RoleDefinition
	if err := scanRoleDefinitionRow(scanner, &role); err != nil {
		return rbac.RoleDefinition{}, err
	}
	return role, nil
}

func scanRoleDefinitionRow(scanner rowScanner, role *rbac.RoleDefinition) error {
	var orgID sql.NullInt64
	if err := scanner.Scan(
		&role.ID, &role.PublicID, &role.Name, &role.DisplayName, &role.Description,
		&role.ScopeKind, &role.IsSystem, &orgID, &role.CreatedAt, &role.UpdatedAt,
	); err != nil {
		return err
	}
	if orgID.Valid {
		v := orgID.Int64
		role.OrganizationID = &v
	}
	return nil
}

func scanAssignment(scanner rowScanner, a *rbac.Assignment) error {
	return scanAssignmentRow(scanner, a)
}

func scanAssignmentRow(scanner rowScanner, a *rbac.Assignment) error {
	var (
		scopeID   sql.NullInt64
		orgID     sql.NullInt64
		grantedBy sql.NullInt64
		expiresAt sql.NullTime
		kind      string
	)
	if err := scanner.Scan(
		&a.ID, &a.PublicID, &kind, &a.PrincipalID, &a.RoleID, &a.ScopeKind,
		&scopeID, &orgID, &grantedBy, &a.GrantedAt, &expiresAt,
	); err != nil {
		return err
	}
	a.PrincipalKind = rbac.PrincipalKind(kind)
	if scopeID.Valid {
		v := scopeID.Int64
		a.ScopeID = &v
	}
	if orgID.Valid {
		v := orgID.Int64
		a.OrganizationID = &v
	}
	if grantedBy.Valid {
		v := grantedBy.Int64
		a.GrantedByUserID = &v
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		a.ExpiresAt = &t
	}
	return nil
}

var _ rowScanner = (*sql.Row)(nil)
var _ rowScanner = (*sql.Rows)(nil)

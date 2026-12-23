package postgres

import "strings"

func attributedTeamSQL(alias string) string {
	return strings.ReplaceAll(`COALESCE(K.team_id, K.default_team_id,
    CASE WHEN K.user_id IS NOT NULL AND K.service_account_id IS NULL AND K.team_id IS NULL
              AND K.organization_id IS NOT NULL AND K.organization_id <> 0
              AND K.kind = 'inference' AND K.billing_subject_id IS NOT NULL
              AND K.created_at < COALESCE(
                    (SELECT team_derivation_cutoff FROM rbac_meta WHERE id = 1),
                    'infinity'::timestamptz) THEN (
      SELECT a.scope_id FROM rbac_assignments a
      JOIN memberships m ON m.user_id = K.user_id AND m.organization_id = K.organization_id
      JOIN organizations o ON o.id = m.organization_id
      WHERE a.principal_kind = 'user' AND a.principal_id = K.user_id::text
        AND a.scope_kind = 'team' AND a.organization_id = K.organization_id
        AND (a.expires_at IS NULL OR a.expires_at > now())
        AND m.status = 'active' AND m.deleted_at IS NULL
        AND o.archived_at IS NULL AND o.deleted_at IS NULL
        AND EXISTS (SELECT 1 FROM rbac_role_grants g JOIN rbac_permission_catalog p ON p.id = g.permission_id
                    WHERE g.role_id = a.role_id AND p.name = 'team.view')
      ORDER BY a.scope_id ASC
      LIMIT 1) END,
    0)`, "K.", alias+".")
}

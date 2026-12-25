package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

type DirectorySession struct {
	ID        string
	CreatedAt time.Time
	ExpiresAt time.Time
	RevokedAt *time.Time
}

func (d DirectorySession) Live(now time.Time) bool {
	return d.RevokedAt == nil && d.ExpiresAt.After(now)
}

type CLILoginRecord struct {
	ID         string
	ClientName string
	Status     string
	ApprovedAt *time.Time
	ClaimedAt  *time.Time
	ExpiresAt  time.Time
	CreatedAt  time.Time
}

type DirectorySummary struct {
	UserID          int64
	KeysTotal       int64
	KeysLive        int64
	LastKeyUsedAt   *time.Time
	FirstKeyCreated *time.Time
	Disabled        bool
	OrgCount        int64
	PrimaryOrgName  string
	PrimaryOrgRole  string
	PrimaryOrgIsPer bool
	LiveSessions    int64
	PlatformAdmin   bool
	PlatformRoles   []string
}

func (s *Store) AdminListSessions(ctx context.Context, userID int64, limit int) ([]DirectorySession, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	if userID <= 0 {
		return []DirectorySession{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id::text, created_at, expires_at, revoked_at
FROM refresh_tokens
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list user sessions: %w", err)
	}
	defer rows.Close()

	out := make([]DirectorySession, 0, limit)
	for rows.Next() {
		var d DirectorySession
		if err := rows.Scan(&d.ID, &d.CreatedAt, &d.ExpiresAt, &d.RevokedAt); err != nil {
			return nil, fmt.Errorf("scan user session: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user sessions: %w", err)
	}
	return out, nil
}

func (s *Store) AdminRevokeSessions(ctx context.Context, userID int64) (int64, error) {
	if s == nil {
		return 0, ErrNoCredential
	}
	if userID <= 0 {
		return 0, nil
	}
	revoked, err := s.revokeRefreshTokens(ctx, `
SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, `
UPDATE refresh_tokens
SET revoked_at = now()
WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now()`, userID)
	if err != nil {
		return 0, fmt.Errorf("revoke user sessions: %w", err)
	}
	return revoked, nil
}

func (s *Store) ListCLILogins(ctx context.Context, userID int64, limit int) ([]CLILoginRecord, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	if userID <= 0 {
		return []CLILoginRecord{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id::text, COALESCE(client_name, ''), status, approved_at, claimed_at, expires_at, created_at
FROM cli_login_sessions
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list cli logins: %w", err)
	}
	defer rows.Close()

	out := make([]CLILoginRecord, 0, limit)
	for rows.Next() {
		var r CLILoginRecord
		if err := rows.Scan(&r.ID, &r.ClientName, &r.Status, &r.ApprovedAt, &r.ClaimedAt, &r.ExpiresAt, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan cli login: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cli logins: %w", err)
	}
	return out, nil
}

func (s *Store) DirectorySummaries(ctx context.Context, ids []int64) (map[int64]DirectorySummary, error) {
	out := make(map[int64]DirectorySummary)
	if s == nil {
		return out, ErrNoCredential
	}
	ids = positiveIDs(ids)
	if len(ids) == 0 {
		return out, nil
	}

	rows, err := s.db.QueryContext(ctx, `
WITH RECURSIVE subject AS (
    SELECT unnest($1::bigint[]) AS user_id
),`+roleClosureCTE+`,
admins AS (
    -- Same predicate as IsPlatformAdmin, evaluated for the whole page:
    -- a platform-scope assignment whose role (or anything it inherits)
    -- grants one of the admin-tier permissions.
    SELECT DISTINCT CAST(a.principal_id AS BIGINT) AS user_id
    FROM rbac_assignments a
    JOIN role_closure c ON c.root_id = a.role_id
    JOIN rbac_role_grants g ON g.role_id = c.role_id
    JOIN rbac_permission_catalog p ON p.id = g.permission_id
    WHERE a.principal_kind = 'user'
      AND a.scope_kind = 'platform'
      AND (a.expires_at IS NULL OR a.expires_at > now())
      AND a.principal_id ~ '^[0-9]+$'
      AND p.name IN ('admin.users.manage', 'admin.workspace.manage', 'org.admin')
),
keys AS (
    SELECT k.user_id,
           COUNT(*)                                                      AS keys_total,
           COUNT(*) FILTER (
               WHERE k.revoked_at IS NULL
                 AND k.disabled_at IS NULL
                 AND (k.expires_at IS NULL OR k.expires_at > now())
           )                                                             AS keys_live,
           MAX(k.last_used_at)                                           AS last_key_used_at,
           MIN(k.created_at)                                             AS first_key_created
    FROM api_keys k
    JOIN subject s ON s.user_id = k.user_id
    WHERE k.is_system = false
    GROUP BY k.user_id
),
orgs AS (
    SELECT m.user_id,
           COUNT(*) AS org_count,
           -- A personal org loses the tie on purpose: when someone belongs to
           -- a real company AND carries the auto-provisioned personal org,
           -- the company is the answer to "who is this person here for".
           (ARRAY_AGG(o.name      ORDER BY o.is_personal ASC, o.name ASC))[1] AS primary_org_name,
           (ARRAY_AGG(m.role_name ORDER BY o.is_personal ASC, o.name ASC))[1] AS primary_org_role,
           (ARRAY_AGG(o.is_personal ORDER BY o.is_personal ASC, o.name ASC))[1] AS primary_org_personal
    FROM memberships m
    JOIN organizations o ON o.id = m.organization_id
    JOIN subject s ON s.user_id = m.user_id
    WHERE m.status = 'active'
      AND m.deleted_at IS NULL
      AND o.deleted_at IS NULL
      AND o.archived_at IS NULL
    GROUP BY m.user_id
),
sessions AS (
    SELECT r.user_id, COUNT(*) AS live_sessions
    FROM refresh_tokens r
    JOIN subject s ON s.user_id = r.user_id
    WHERE r.revoked_at IS NULL AND r.expires_at > now()
    GROUP BY r.user_id
),
platform_roles AS (
    -- Direct platform-scope assignments only, the same rows
    -- PlatformRoleHolders answers for the filter, so a row's column and the
    -- filter that selected it can never disagree.
    SELECT CAST(a.principal_id AS BIGINT) AS user_id,
           string_agg(DISTINCT r.name, ',' ORDER BY r.name) AS roles
    FROM rbac_assignments a
    JOIN rbac_role_definitions r ON r.id = a.role_id
    WHERE a.principal_kind = 'user'
      AND a.scope_kind = 'platform'
      AND (a.expires_at IS NULL OR a.expires_at > now())
      AND a.principal_id ~ '^[0-9]+$'
      AND CAST(a.principal_id AS BIGINT) IN (SELECT user_id FROM subject)
    GROUP BY 1
)
SELECT s.user_id,
       COALESCE(k.keys_total, 0),
       COALESCE(k.keys_live, 0),
       k.last_key_used_at,
       k.first_key_created,
       (u.disabled_at IS NOT NULL) AS disabled,
       COALESCE(o.org_count, 0),
       COALESCE(o.primary_org_name, ''),
       COALESCE(o.primary_org_role, ''),
       COALESCE(o.primary_org_personal, false),
       COALESCE(sess.live_sessions, 0),
       (ad.user_id IS NOT NULL) AS platform_admin,
       COALESCE(pr.roles, '')
FROM subject s
JOIN users u ON u.id = s.user_id
LEFT JOIN keys k ON k.user_id = s.user_id
LEFT JOIN orgs o ON o.user_id = s.user_id
LEFT JOIN sessions sess ON sess.user_id = s.user_id
LEFT JOIN admins ad ON ad.user_id = s.user_id
LEFT JOIN platform_roles pr ON pr.user_id = s.user_id`, int64Array(ids))
	if err != nil {
		return out, fmt.Errorf("directory summaries: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var d DirectorySummary
		var lastUsed, firstCreated sql.NullTime
		var platformRoles string
		if err := rows.Scan(
			&d.UserID,
			&d.KeysTotal,
			&d.KeysLive,
			&lastUsed,
			&firstCreated,
			&d.Disabled,
			&d.OrgCount,
			&d.PrimaryOrgName,
			&d.PrimaryOrgRole,
			&d.PrimaryOrgIsPer,
			&d.LiveSessions,
			&d.PlatformAdmin,
			&platformRoles,
		); err != nil {
			return out, fmt.Errorf("scan directory summary: %w", err)
		}
		d.PlatformRoles = splitRoleList(platformRoles)
		if lastUsed.Valid {
			t := lastUsed.Time
			d.LastKeyUsedAt = &t
		}
		if firstCreated.Valid {
			t := firstCreated.Time
			d.FirstKeyCreated = &t
		}
		out[d.UserID] = d
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("iterate directory summaries: %w", err)
	}
	return out, nil
}

func positiveIDs(ids []int64) []int64 {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func int64Array(ids []int64) string {
	if len(ids) == 0 {
		return "{}"
	}
	buf := make([]byte, 0, len(ids)*8+2)
	buf = append(buf, '{')
	for i, id := range ids {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = appendInt(buf, id)
	}
	buf = append(buf, '}')
	return string(buf)
}

func appendInt(buf []byte, v int64) []byte {
	if v == 0 {
		return append(buf, '0')
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var tmp [20]byte
	i := len(tmp)
	for v > 0 {
		i--
		tmp[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		tmp[i] = '-'
	}
	return append(buf, tmp[i:]...)
}

func (s *Store) AllDisabledUserIDs(ctx context.Context) (map[int64]bool, error) {
	out := make(map[int64]bool)
	if s == nil {
		return out, ErrNoCredential
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM users WHERE disabled_at IS NOT NULL AND deleted_at IS NULL`)
	if err != nil {
		return out, fmt.Errorf("list all disabled users: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return out, fmt.Errorf("scan disabled user id: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *Store) PlatformRoleHolders(ctx context.Context, roles []string) (map[int64][]string, error) {
	out := make(map[int64][]string)
	if s == nil {
		return out, ErrNoCredential
	}
	query := `
SELECT u.id AS user_id,
       string_agg(DISTINCT r.name, ',' ORDER BY r.name) AS roles
FROM rbac_assignments a
JOIN rbac_role_definitions r ON r.id = a.role_id
JOIN users u ON u.id::text = a.principal_id
WHERE a.principal_kind = 'user'
  AND a.scope_kind = 'platform'
  AND (a.expires_at IS NULL OR a.expires_at > now())
  AND u.deleted_at IS NULL`
	args := []any{}
	if len(roles) > 0 {
		query += `
  AND r.name = ANY(string_to_array($1, ','))`
		args = append(args, strings.Join(roles, ","))
	}
	query += `
GROUP BY 1`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return out, fmt.Errorf("platform role holders: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var list string
		if err := rows.Scan(&id, &list); err != nil {
			return out, fmt.Errorf("scan platform role holder: %w", err)
		}
		out[id] = splitRoleList(list)
	}
	return out, rows.Err()
}

func (s *Store) PlatformRoleNames(ctx context.Context) ([]string, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT DISTINCT ON (name) name
FROM rbac_role_definitions
WHERE scope_kind = 'platform' AND organization_id IS NULL
ORDER BY name, is_system DESC`)
	if err != nil {
		return nil, fmt.Errorf("platform role names: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan platform role name: %w", err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func splitRoleList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	return strings.Split(raw, ",")
}

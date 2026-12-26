package database

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
)

func mustExec(t *testing.T, db *sql.DB, quoted, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), strings.ReplaceAll(query, "{{S}}", quoted), args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func mustFail(t *testing.T, db *sql.DB, quoted, wantInErr, query string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), strings.ReplaceAll(query, "{{S}}", quoted), args...)
	if err == nil {
		t.Fatalf("expected failure containing %q: %s", wantInErr, query)
	}
	if wantInErr != "" && !strings.Contains(err.Error(), wantInErr) {
		t.Fatalf("error = %v, want it to contain %q (%s)", err, wantInErr, query)
	}
}

func mustInt(t *testing.T, db *sql.DB, quoted, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRowContext(context.Background(), strings.ReplaceAll(query, "{{S}}", quoted), args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func mustStrings(t *testing.T, db *sql.DB, quoted, query string, args ...any) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), strings.ReplaceAll(query, "{{S}}", quoted), args...)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func tableCount(t *testing.T, db *sql.DB, schema string) int64 {
	t.Helper()
	return mustInt(t, db, "", `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = '`+schema+`' AND c.relkind = 'r' AND c.relname <> 'schema_migrations'`)
}

func functionCount(t *testing.T, db *sql.DB, schema string) int64 {
	t.Helper()
	return mustInt(t, db, "", `SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = '`+schema+`'`)
}

func seedOrg(t *testing.T, db *sql.DB, quoted, tag string) (org, user int64, subject string) {
	t.Helper()
	subject = fmt.Sprintf("org_%016x", mustInt(t, db, quoted, `SELECT COALESCE(max(id),0)+1000 FROM {{S}}.organizations`))
	if err := db.QueryRow(strings.ReplaceAll(`INSERT INTO {{S}}.organizations (public_id, slug, name) VALUES ($1, $2, $2) RETURNING id`, "{{S}}", quoted), subject, "slug-"+tag).Scan(&org); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(strings.ReplaceAll(`INSERT INTO {{S}}.users (issuer, subject, email) VALUES ('test', $1, $1 || '@example.test') RETURNING id`, "{{S}}", quoted), "u-"+tag).Scan(&user); err != nil {
		t.Fatal(err)
	}
	return org, user, subject
}

const insertKey = `INSERT INTO {{S}}.api_keys (user_id, organization_id, billing_subject_id, name, prefix, suffix, hash, expires_at)
VALUES ($1, $2, $3, 'k', 'sk', 'zzzz', $4, now() + interval '1 day')`

func TestFreshInstall(t *testing.T) {
	db, schema, q := openMigrationTestDB(t)

	if got := tableCount(t, db, schema); got != allMigrationTables {
		t.Errorf("tables = %d, want %d", got, allMigrationTables)
	}
	if got := functionCount(t, db, schema); got != 19 {
		t.Errorf("functions = %d, want 19", got)
	}
	for table, want := range map[string]int64{
		"rbac_permission_catalog": 27,
		"rbac_role_definitions":   10,
		"rbac_role_grants":        60,
		"rbac_meta":               1,
		"api_key_binding_policy":  1,
		"identity_event_floor":    1,
		"users":                   0, "organizations": 0, "memberships": 0, "api_keys": 0,
		"rbac_assignments": 0, "rbac_scope_role_grants": 0, "rbac_role_hierarchy": 0,
		"identity_events":     0,
		"google_signin_links": 0,
	} {
		if got := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.`+table); got != want {
			t.Errorf("%s rows = %d, want %d", table, got, want)
		}
	}
	wantVersions := []string{baselineUp, localCredentialsUp, googleLinksUp, flagsPermissionUp, allowedIPsUp, sessionsUp, secondFactorsUp}
	if got := mustStrings(t, db, q, `SELECT version FROM {{S}}.schema_migrations ORDER BY version`); !slices.Equal(got, wantVersions) {
		t.Errorf("schema_migrations = %v, want %v", got, wantVersions)
	}
	if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.rbac_meta WHERE schema_version = 14 AND team_derivation_cutoff IS NOT NULL`); n != 1 {
		t.Errorf("rbac_meta seed row missing or wrong")
	}

	if err := applySQLMigrations(context.Background(), db, schema); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.schema_migrations`); n != int64(len(wantVersions)) {
		t.Errorf("schema_migrations rows after rerun = %d, want %d", n, len(wantVersions))
	}
	if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.rbac_permission_catalog`); n != 27 {
		t.Errorf("rerun changed the permission catalog: %d", n)
	}
}

func TestBaselineDown(t *testing.T) {
	db, schema, q := openMigrationTestDB(t)
	mustExec(t, db, q, `INSERT INTO {{S}}.signin_settings (key, enabled) VALUES ('admin_second_factor', true)`)
	if err := applyMigrationFile(t, db, q, secondFactorsDown); err != nil {
		t.Fatalf("apply 000007 down: %v", err)
	}
	mustFail(t, db, q, "signin_settings_key_check", `INSERT INTO {{S}}.signin_settings (key, enabled) VALUES ('admin_second_factor', true)`)
	_, user, _ := seedOrg(t, db, q, "down")
	mustExec(t, db, q, `INSERT INTO {{S}}.refresh_tokens (user_id, session_id, token_hash, expires_at) VALUES ($1, gen_random_uuid(), 'h', now())`, user)
	if err := applyMigrationFile(t, db, q, sessionsDown); err != nil {
		t.Fatalf("apply 000006 down: %v", err)
	}
	if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.refresh_tokens WHERE session_id IS NULL`); n != 1 {
		t.Errorf("000006 down kept a session id the restored constraint refuses")
	}
	if err := applyMigrationFile(t, db, q, googleLinksDown); err != nil {
		t.Fatalf("apply 000003 down: %v", err)
	}
	if err := applyMigrationFile(t, db, q, localCredentialsDown); err != nil {
		t.Fatalf("apply 000002 down: %v", err)
	}
	if err := applyMigrationFile(t, db, q, baselineDown); err != nil {
		t.Fatalf("apply down: %v", err)
	}
	if got := tableCount(t, db, schema); got != 0 {
		t.Errorf("tables after down = %d, want 0", got)
	}
	if got := functionCount(t, db, schema); got != 0 {
		t.Errorf("functions after down = %d, want 0", got)
	}
	if got := mustInt(t, db, "", `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = '`+schema+`' AND c.relkind IN ('S','v','m') `); got != 0 {
		t.Errorf("sequences/views left after down = %d", got)
	}
	if err := applyMigrationFile(t, db, q, baselineUp); err != nil {
		t.Fatalf("re-apply up after down: %v", err)
	}
	if got := tableCount(t, db, schema); got != baselineTables {
		t.Errorf("tables after re-up = %d, want %d", got, baselineTables)
	}
}

func TestRBACSeedIntegrity(t *testing.T) {
	db, _, q := openMigrationTestDB(t)

	if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.rbac_role_grants g
JOIN {{S}}.rbac_role_definitions r ON r.id = g.role_id
JOIN {{S}}.rbac_permission_catalog p ON p.id = g.permission_id
WHERE r.scope_kind <> p.scope_kind OR NOT r.is_system OR r.organization_id IS NOT NULL`); n != 0 {
		t.Errorf("%d grants cross scope kinds or attach to a non-system role", n)
	}
	got := mustStrings(t, db, q, `SELECT scope_kind || ':' || name FROM {{S}}.rbac_role_definitions`)
	want := []string{"org:admin", "org:billing_admin", "org:member", "org:owner", "platform:admin", "platform:member", "platform:owner", "team:admin", "team:member", "team:owner"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("roles = %v, want %v", got, want)
	}
	if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.rbac_role_definitions WHERE name IN ('manager','agent_manager')`); n != 0 {
		t.Errorf("a retired role was seeded")
	}
	for _, name := range []string{
		"org.members.manage_roles", "org.members.remove", "org.settings.update", "org.settings.view",
		"team.delete", "team.members.invite", "team.members.remove", "team.settings.update",
		"team.settings.view", "team.update",
	} {
		if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.rbac_permission_catalog WHERE name = $1`, name); n != 0 {
			t.Errorf("pruned permission %s is in the catalog", name)
		}
	}
	if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.rbac_permission_catalog WHERE name ~ '(prompt_template|wiki|board|automation|pmchat|project)'`); n != 0 {
		t.Errorf("%d legacy project-style permissions in the catalog", n)
	}
	grants := func(scope, role string) string {
		return strings.Join(mustStrings(t, db, q, `SELECT p.name FROM {{S}}.rbac_role_definitions r
JOIN {{S}}.rbac_role_grants g ON g.role_id = r.id JOIN {{S}}.rbac_permission_catalog p ON p.id = g.permission_id
WHERE r.scope_kind = $1 AND r.name = $2`, scope, role), ",")
	}
	has := func(set, perm string) bool { return strings.Contains(","+set+",", ","+perm+",") }
	for _, perm := range []string{"org.agents.manage", "org.providers.manage", "org.usage_limits.manage"} {
		for _, role := range []string{"owner", "admin", "member", "billing_admin"} {
			wantHas := role == "owner" || role == "admin" || (perm == "org.usage_limits.manage" && role == "billing_admin")
			if got := has(grants("org", role), perm); got != wantHas {
				t.Errorf("org %s %s = %v, want %v", role, perm, got, wantHas)
			}
		}
	}
	for _, role := range []string{"owner", "admin", "member", "billing_admin"} {
		if !has(grants("org", role), "org.outcomes.report") {
			t.Errorf("org %s lacks org.outcomes.report", role)
		}
		if got := has(grants("org", role), "org.outcomes.verify"); got != (role == "owner" || role == "admin") {
			t.Errorf("org %s org.outcomes.verify = %v", role, got)
		}
	}
	if g := grants("org", "billing_admin"); has(g, "org.delete") || has(g, "org.members.invite") || !has(g, "org.billing.manage") {
		t.Errorf("billing_admin grants = %s", g)
	}
	for _, role := range []string{"admin", "member", "billing_admin"} {
		if g := grants("org", role); has(g, "org.delete") || has(g, "org.transfer_ownership") {
			t.Errorf("org %s must not delete or transfer: %s", role, g)
		}
	}
	if g := grants("org", "owner"); !has(g, "org.delete") || !has(g, "org.transfer_ownership") {
		t.Errorf("owner grants = %s", g)
	}
	if has(grants("team", "admin"), "team.transfer_ownership") || !has(grants("team", "owner"), "team.transfer_ownership") {
		t.Errorf("team.transfer_ownership grants are wrong")
	}
	if n := mustInt(t, db, q, `SELECT count(DISTINCT public_id) FROM {{S}}.rbac_permission_catalog`); n != 27 {
		t.Errorf("distinct permission public ids = %d", n)
	}
	mustFail(t, db, q, "rbac_permission_catalog_scope_kind_check", `INSERT INTO {{S}}.rbac_permission_catalog (public_id, name, description, scope_kind, resource, action) VALUES ('perm_y', 'project.test.extra', 'x', 'project', 'test', 'extra')`)
	mustExec(t, db, q, `INSERT INTO {{S}}.rbac_permission_catalog (public_id, name, description, scope_kind, resource, action) VALUES ('perm_x', 'org.test.extra', 'x', 'org', 'test', 'extra')`)
	if n := mustInt(t, db, q, `SELECT id FROM {{S}}.rbac_permission_catalog WHERE name = 'org.test.extra'`); n <= 91 {
		t.Errorf("catalog sequence reissued id %d", n)
	}
}

func TestAPIKeyBindingConstraints(t *testing.T) {
	db, schema, q := openMigrationTestDB(t)
	org, user, subject := seedOrg(t, db, q, "bind")

	if def := mustStrings(t, db, q, `SELECT pg_get_constraintdef(c.oid) FROM pg_constraint c JOIN pg_class t ON t.oid = c.conrelid JOIN pg_namespace n ON n.oid = t.relnamespace
WHERE c.contype = 'f' AND t.relname = 'api_keys' AND n.nspname = $1 AND c.conname = 'fk_auth_api_keys_organization'`, schema); len(def) != 1 || !strings.Contains(def[0], "ON DELETE RESTRICT") {
		t.Fatalf("api_keys organization FK = %v, want ON DELETE RESTRICT", def)
	}

	mustFail(t, db, q, "", `INSERT INTO {{S}}.api_keys (user_id, name, prefix, suffix, hash, expires_at) VALUES ($1, 'k', 'sk', 'zzzz', 'h-unbound', now() + interval '1 day')`, user)
	mustFail(t, db, q, "ck_auth_api_keys_binding_pair", insertKey, user, org, "org_bad", "h-badshape")
	mustFail(t, db, q, "ck_auth_api_keys_binding_pair", insertKey, user, nil, subject, "h-orphan-subject")
	mustExec(t, db, q, insertKey, user, org, subject, "h-ok")

	org2, _, subject2 := seedOrg(t, db, q, "bind2")
	mustFail(t, db, q, "", `UPDATE {{S}}.api_keys SET organization_id = $1, billing_subject_id = $2 WHERE hash = 'h-ok'`, org2, subject2)
	mustFail(t, db, q, "", `UPDATE {{S}}.api_keys SET organization_id = NULL, billing_subject_id = NULL WHERE hash = 'h-ok'`)
	mustFail(t, db, q, "", `DELETE FROM {{S}}.organizations WHERE id = $1`, org)

	mustExec(t, db, q, `INSERT INTO {{S}}.org_provisioning_intents (owner_user_id, state, deadline_at) VALUES ($1, 'REQUESTED', now() + interval '1 day')`, user)
	mustFail(t, db, q, "uq_auth_org_prov_anchor_per_user", `INSERT INTO {{S}}.org_provisioning_intents (owner_user_id, state, deadline_at) VALUES ($1, 'REQUESTED', now() + interval '1 day')`, user)
	mustFail(t, db, q, "", `INSERT INTO {{S}}.org_provisioning_intents (owner_user_id, state, deadline_at) VALUES ($1, 'PROVISIONED_AUTH', now() + interval '1 day')`, user)
}

func TestAPIKeyClassAndDisable(t *testing.T) {
	db, _, q := openMigrationTestDB(t)
	org, user, subject := seedOrg(t, db, q, "class")

	mustExec(t, db, q, insertKey, user, org, subject, "h-default")
	if k := mustStrings(t, db, q, `SELECT kind FROM {{S}}.api_keys WHERE hash = 'h-default'`); len(k) != 1 || k[0] != "inference" {
		t.Fatalf("default key kind = %v, want inference", k)
	}
	mustFail(t, db, q, "ck_auth_api_keys_kind", `UPDATE {{S}}.api_keys SET kind = 'admin' WHERE hash = 'h-default'`)
	mustExec(t, db, q, `UPDATE {{S}}.api_keys SET disabled_at = now(), disabled_reason = 'org_membership_disabled' WHERE hash = 'h-default'`)
	mustFail(t, db, q, "ck_auth_api_keys_disabled_reason", `UPDATE {{S}}.api_keys SET disabled_at = NULL WHERE hash = 'h-default'`)
	mustExec(t, db, q, `UPDATE {{S}}.api_keys SET disabled_at = NULL, disabled_reason = NULL WHERE hash = 'h-default'`)
	if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.api_keys WHERE hash = 'h-default' AND revoked_at IS NULL`); n != 1 {
		t.Fatal("disable must not touch revoked_at")
	}

	mustFail(t, db, q, "ck_api_keys_default_team", `INSERT INTO {{S}}.api_keys (user_id, organization_id, billing_subject_id, name, prefix, suffix, hash, expires_at, default_team_id)
VALUES ($1, $2, $3, 'k', 'sk', 'zzzz', 'h-team0', now() + interval '1 day', 0)`, user, org, subject)
	mustExec(t, db, q, `INSERT INTO {{S}}.api_keys (user_id, organization_id, billing_subject_id, name, prefix, suffix, hash, expires_at, default_team_id)
VALUES ($1, $2, $3, 'k', 'sk', 'zzzz', 'h-team', now() + interval '1 day', 20)`, user, org, subject)
	mustFail(t, db, q, "immutable", `UPDATE {{S}}.api_keys SET default_team_id = 21 WHERE hash = 'h-team'`)

	var sa int64
	if err := db.QueryRow(strings.ReplaceAll(`INSERT INTO {{S}}.service_accounts (public_id, name, organization_id) VALUES ('sa_base', 'ci-bot', $1) RETURNING id`, "{{S}}", q), org).Scan(&sa); err != nil {
		t.Fatal(err)
	}
	const saKey = `INSERT INTO {{S}}.api_keys (service_account_id, organization_id, billing_subject_id, name, prefix, suffix, hash, kind, agent_type, agent_key, expires_at)
VALUES ($1, $2, $3, 'k', 'sk', 'zzzz', $4, $5, $6, $6, now() + interval '1 day')`
	mustFail(t, db, q, "ck_api_keys_service_inference", saKey, sa, org, subject, "h-sa-mgmt", "management", nil)
	mustFail(t, db, q, "ck_api_keys_service_inference", saKey, sa, org, subject, "h-sa-class", "inference", "codex")
	mustExec(t, db, q, saKey, sa, org, subject, "h-sa-ok", "inference", nil)
	mustFail(t, db, q, "", `INSERT INTO {{S}}.service_accounts (public_id, name, organization_id) VALUES ('sa_bad', 'Bad Name', $1)`, org)
	mustFail(t, db, q, "", `INSERT INTO {{S}}.service_accounts (public_id, name, organization_id) VALUES ('sa_dup', 'ci-bot', $1)`, org)
	mustExec(t, db, q, `UPDATE {{S}}.service_accounts SET deleted_at = now() WHERE id = $1`, sa)
	mustExec(t, db, q, `INSERT INTO {{S}}.service_accounts (public_id, name, organization_id) VALUES ('sa_dup', 'ci-bot', $1)`, org)
	mustFail(t, db, q, "immutable", `UPDATE {{S}}.api_keys SET service_account_id = NULL, user_id = $1 WHERE hash = 'h-sa-ok'`, user)
}

func TestIdentityEvents(t *testing.T) {
	db, _, q := openMigrationTestDB(t)
	org, user, _ := seedOrg(t, db, q, "evt")
	kinds := func() string {
		return strings.Join(mustStrings(t, db, q, `SELECT kind FROM {{S}}.identity_events WHERE organization_id = $1`, org), ",")
	}
	if kinds() != "" {
		t.Fatalf("events before any membership: %s", kinds())
	}
	mustExec(t, db, q, `INSERT INTO {{S}}.memberships (organization_id, user_id, role_name) VALUES ($1, $2, 'member')`, org, user)
	mustExec(t, db, q, `UPDATE {{S}}.memberships SET role_name = 'admin' WHERE organization_id = $1 AND user_id = $2`, org, user)
	mustExec(t, db, q, `UPDATE {{S}}.memberships SET deleted_at = now() WHERE organization_id = $1 AND user_id = $2`, org, user)
	if got, want := kinds(), "membership.added,membership.removed,membership.role_changed"; got != want {
		t.Fatalf("events = %s, want %s", got, want)
	}
	if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.identity_events e JOIN {{S}}.users u ON u.id = e.user_id WHERE e.user_public_id = u.public_id`); n != 3 {
		t.Fatalf("events with matching user_public_id = %d, want 3", n)
	}
}

func TestInviteAndSyncConstraints(t *testing.T) {
	db, _, q := openMigrationTestDB(t)
	_, user, _ := seedOrg(t, db, q, "inv")
	mustFail(t, db, q, "", `INSERT INTO {{S}}.invite_requests (id, email, status, team_ids) VALUES ('inv_bad_shape', 'fixture@example.invalid', 'pending', '{}'::jsonb)`)
	mustExec(t, db, q, `INSERT INTO {{S}}.invite_requests (id, email, status, team_ids) VALUES ('inv_ok', 'fixture@example.invalid', 'pending', '[1,2]'::jsonb)`)
	mustExec(t, db, q, `UPDATE {{S}}.users SET disabled_at = now(), disabled_source = 'idp_sync' WHERE id = $1`, user)
	mustFail(t, db, q, "", `UPDATE {{S}}.users SET disabled_source = 'nope' WHERE id = $1`, user)
	if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.organizations WHERE is_personal`); n != 0 {
		t.Fatalf("organizations default to personal: %d", n)
	}
}

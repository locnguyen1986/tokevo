# tokevo-services/services/auth/internal/infrastructure/database: tests

## baseline_test.go

These tests run the real runner against a scratch schema and assert what PostgreSQL itself enforces, not the words in the SQL file. They skip without TOKEVO_AUTH_TEST_DB_DSN.

### `seedOrg`

seedOrg creates an organization and a user and returns their ids.

### `TestFreshInstall`

TestFreshInstall applies the baseline to an empty schema through the runner: every table and function exists, the seed rows a fresh install needs are present, the run is recorded, and a second run is a no-op.

- `"users": 0, "organizations": 0, "memberships": 0, "api_keys": 0,`: Everything else starts empty.
- `` if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.rbac_meta WHERE schema_version = 14 AND team_derivati... ``: The team-derivation cutoff and the binding watermark are stamped at install time, so keys minted after this point are never read as legacy.
- `if err := applySQLMigrations(context.Background(), db, schema); err != nil {`: Idempotent boot: the runner skips the recorded baseline.

### `TestBaselineDown`

TestBaselineDown applies the down file to a fresh install: no table or function is left (schema_migrations stays, it belongs to the runner), and the baseline applies cleanly again afterwards.

- `if err := applyMigrationFile(t, db, q, googleLinksDown); err != nil {`: Forward migrations come down first, newest first.

### `TestRBACSeedIntegrity`

TestRBACSeedIntegrity checks the catalog, role definitions and grants a fresh install ships with.

- `` if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.rbac_role_grants g ``: Every grant joins a system role to a permission of the same scope kind.
- `` got := mustStrings(t, db, q, `SELECT scope_kind || ':' || name FROM {{S}}.rbac_role_definitions`) ``: Seeded roles are the fixed set; no retired role is among them.
- `for _, name := range []string{`: Permissions that are not enforced, and legacy project-style ones, are not in the catalog.
- `for _, perm := range []string{"org.agents.manage", "org.providers.manage", "org.usage_limits.manage"} {`: Owner/admin only: agents, providers (bring your own key), usage limits.
- `for _, role := range []string{"owner", "admin", "member", "billing_admin"} {`: Outcome reporting is wide; verification is owner/admin only.
- `if g := grants("org", "billing_admin"); has(g, "org.delete") || has(g, "org.members.invite") || !has(g, "or...`: Billing admin sees and manages billing and nothing destructive.
- `for _, role := range []string{"admin", "member", "billing_admin"} {`: Only the owner can delete the organization or transfer ownership.
- `if has(grants("team", "admin"), "team.transfer_ownership") || !has(grants("team", "owner"), "team.transfer_...`: Team owners alone can transfer a team.
- `` if n := mustInt(t, db, q, `SELECT count(DISTINCT public_id) FROM {{S}}.rbac_permission_catalog`); n != 27 { ``: Public ids are generated per install and unique.
- `` mustFail(t, db, q, "rbac_permission_catalog_scope_kind_check", `INSERT INTO {{S}}.rbac_permission_catalog (... ``: The scope vocabulary is closed: platform, org and team only.
- `` mustExec(t, db, q, `INSERT INTO {{S}}.rbac_permission_catalog (public_id, name, description, scope_kind, re... ``: Sequences continue past the seed so new rows do not collide.

### `TestAPIKeyBindingConstraints`

TestAPIKeyBindingConstraints covers the fail-closed organization binding: the database refuses an unbound key after cutover, a malformed subject, an organization delete that would orphan a bound key, and any rebinding.

- `` mustFail(t, db, q, "", `INSERT INTO {{S}}.api_keys (user_id, name, prefix, suffix, hash, expires_at) VALUES... ``: No binding, no intent: refused (PB-4).
- `mustFail(t, db, q, "ck_auth_api_keys_binding_pair", insertKey, user, org, "org_bad", "h-badshape")`: The binding columns move together and the subject has the BS-1 shape.
- `mustExec(t, db, q, insertKey, user, org, subject, "h-ok")`: A well-formed bound key is accepted.
- `org2, _, subject2 := seedOrg(t, db, q, "bind2")`: Rebinding is refused whether to another organization or a blank payer.
- `` mustFail(t, db, q, "", `DELETE FROM {{S}}.organizations WHERE id = $1`, org) ``: Deleting the organization may not un-bind its keys.
- `` mustExec(t, db, q, `INSERT INTO {{S}}.org_provisioning_intents (owner_user_id, state, deadline_at) VALUES (... ``: One live or org-bearing provisioning intent per user.

### `TestAPIKeyClassAndDisable`

TestAPIKeyClassAndDisable covers key kind, reversible disable and the attribution rules of service-account (agent) keys.

- `` mustExec(t, db, q, `UPDATE {{S}}.api_keys SET disabled_at = now(), disabled_reason = 'org_membership_disabl... ``: Disable is reversible and separate from the terminal revoked_at; a reason needs a disabled instant.
- `` mustFail(t, db, q, "ck_api_keys_default_team", `INSERT INTO {{S}}.api_keys (user_id, organization_id, billi... ``: Default team: a positive id, immutable once set.
- `var sa int64`: Service-account (agent) keys: inference only, unclassified, slug names.
- `` mustFail(t, db, q, "immutable", `UPDATE {{S}}.api_keys SET service_account_id = NULL, user_id = $1 WHERE ha... ``: A key cannot move between containers.

### `TestIdentityEvents`

TestIdentityEvents checks the trigger-written change feed: membership add/role-change/remove and user suspension each leave one event, written in the same transaction as the change.

- `` if n := mustInt(t, db, q, `SELECT count(*) FROM {{S}}.identity_events e JOIN {{S}}.users u ON u.id = e.user... ``: The feed carries the user's public id and a monotone cursor.

### `TestInviteAndSyncConstraints`

TestInviteAndSyncConstraints covers the remaining CHECKs worth guarding: invite team selections must be a JSON array, and a user's disabled_source is a closed set.

## migrate_on_conn_test.go

### `TestRunMigrationsOnPinnedSession`

RunMigrationsOn applies every migration on the one session it is given.

- `if err := RunMigrationsOn(ctx, conn, schema); err != nil {`: Idempotent on the same session.

### `TestRunMigrationsOnFailsWhenTheSessionIsLost`

When the session (and with it any session lock its caller holds) is lost, the migration fails: nothing runs on another connection.

## migrate_test.go

### `localCredentialsUp`

localCredentialsUp/Down is the first forward migration (Tokevo Lite's local password directory). It adds three tables: local_credentials, local_bootstrap and local_install.

### `secondFactorsUp`

`TestBaselineDown` takes 000007 down first, because its CHECK allows one key more than the baseline knows.

### `openMigrationTestDB`

openMigrationTestDB provisions a throwaway schema, runs the real auth migrations into it, and returns the handle plus the schema name and its quoted form. Skipped when TOKEVO_AUTH_TEST_DB_DSN is unset, so `go test ./...` needs no infrastructure.

### `openEmptySchema`

openEmptySchema returns a handle and the name of a schema that does not exist yet; it is dropped at the end of the test.

### `applyMigrationFile`

applyMigrationFile runs one migration file with {{SCHEMA}} substituted the way the runner does, inside the caller's single statement batch.

### `TestMigrationsStartAtTheBaselineWithoutGaps`

TestMigrationsStartAtTheBaselineWithoutGaps: the baseline comes first, later migrations are numbered consecutively, and each has a down file.

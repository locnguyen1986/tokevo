# tokevo-services/services/auth/migrations

## 000001_baseline.down.sql

- `DROP TABLE IF EXISTS {{SCHEMA}}.api_key_agent_revisions CASCADE;`: 000001 down: remove everything the auth baseline created.

  DESTRUCTIVE: drops every auth table (users, organizations, memberships, API keys, RBAC, sessions, SSO, identity events...) and its data. It leaves the schema and schema_migrations in place so the runner can re-apply the baseline. Use only to reset a development or test database.

  Tables go first (CASCADE removes their triggers, sequences and indexes), then the trigger and helper functions.

## 000001_baseline.up.sql

- `SET LOCAL check_function_bodies = false;`: 000001: auth baseline.

  One-time squash of the historical auth chain (000001..000048) into a single schema for the open-source release. Applying this file to an empty schema yields the same tables, constraints, indexes, trigger functions, triggers, comments and seed rows that the full chain produced.

  Seed rows kept (a fresh install cannot function without them):

  ```text
  rbac_permission_catalog, rbac_role_definitions, rbac_role_grants,
  rbac_meta, api_key_binding_policy, identity_event_floor.
  ```

  public_id values of catalog/role rows are generated per install, as before. Rows the old chain only ever moved around (backfills of existing orgs, users, keys, assignments) are not reproduced: there is no data to backfill.

  The runner wraps this file in one transaction and substitutes {{SCHEMA}}. pg_dump emitted check_function_bodies = false so a function may name a table created later in the file.

## 000002_local_credentials.down.sql

- `DROP TABLE IF EXISTS {{SCHEMA}}.local_install;`: 000002 down: remove local password credentials, the bootstrap record and the installation claim.

  DESTRUCTIVE: every local password is lost; the users themselves remain.

## 000002_local_credentials.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000002: local password credentials (Tokevo Lite).

  A deployment whose auth service runs with TOKEVO_AUTH_PASSWORD_DIRECTORY=local (config key PASSWORD_DIRECTORY) signs people in with an email and password that Tokevo verifies itself, instead of asking Keycloak. One row per user that has such a password; the account itself is the ordinary users row, so memberships, RBAC, API keys and sessions are unchanged. Deployments that use Keycloak never write this table.

  Only an argon2id PHC string is stored, never the password. failed_attempts and locked_until carry the per-account lockout that Keycloak's brute-force protection provides elsewhere.

  local_bootstrap tracks the installer's one-time first-administrator bootstrap (auth-local-user bootstrap-admin). It holds at most one row. The row is written as 'pending', bound to the account's user_id and to a fingerprint of the credential bootstrap provisioned (sha256 of the stored PHC string, never the password), in the same transaction that provisions that credential; an interrupted run is resumed only for that address, user and credential. It becomes 'complete' only after approval and the platform Owner grant succeeded; once complete, bootstrap never runs again, even if every local account is later removed. user_id carries no foreign key on purpose: removing the account must neither be blocked by nor erase the record that bootstrap already happened.

  Locks (R6): both tables are new, but the foreign key from local_credentials to the EXISTING users table takes a SHARE ROW EXCLUSIVE lock on users, which conflicts with user writes. Auth migrates at boot on every deployment, including Keycloak ones, so the wait is bounded: a busy users table makes this migration fail fast and the transaction roll back, and the next boot reruns it (every statement is idempotent).
- `CREATE TABLE IF NOT EXISTS {{SCHEMA}}.local_install (`: local_install binds this database to the Tokevo Lite installation that first claimed it: the fingerprint of the launcher's keyring (the secrets it generated). At most one row, written once (INSERT ... ON CONFLICT DO NOTHING by auth-local-user claim-keyring); a launcher whose keyring does not match learns that the database belongs to another installation instead of treating it as fresh. Only a fingerprint is stored, never a secret.

## 000005_api_key_allowed_ips.down.sql

Drops the lists. Every key then accepts any address again.

## 000005_api_key_allowed_ips.up.sql

Adds `allowed_ips` to `api_keys`. A constant default does not rewrite the table, and the lock timeout makes a busy table fail the migration quickly instead of blocking every sign-in.

## 000006_sessions_end_access.down.sql

Forgets which refresh tokens belong together, because the constraint it restores refuses ids that have no row in `sessions`. People stay signed in; access tokens then last until they expire.

## 000006_sessions_end_access.up.sql

`refresh_tokens.session_id` now holds the id shared by all refresh tokens of one sign-in. The column came with the baseline and was never written; its foreign key pointed at `sessions`, a table nothing writes. The index serves the check on every request that carries an access token.

## 000007_second_factors.down.sql

DESTRUCTIVE: every authenticator and recovery code is lost, and the override of the administrator requirement with them. Passwords alone sign people in again.

## 000007_second_factors.up.sql

One row per account that started to set up an authenticator, and one row per recovery code. `confirmed_at` is null until the person has entered a code, and such a row changes nothing at sign-in. `secret` is encrypted with the auth encryption secret, because a code cannot be computed from a hash. `code_hash` is an HMAC with a key derived from the same secret.

`last_step` is the last time step that was accepted. It only grows, which is what makes a code work once.

`signin_settings` gets the key `admin_second_factor`. The CHECK is replaced under the lock timeout; the table has a handful of rows.

## migrations.go

### `FS`

FS contains tokevo-auth owned SQL migrations.

The Auth service may point at the same physical Postgres instance as Core during the cutover, but these migrations only write to TOKEVO_AUTH_DB_SCHEMA. That keeps schema ownership clear and lets operators move the DSN to a physically separate database without changing application code.

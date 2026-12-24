# ee/services/billing/internal/infrastructure/database

## migrate.go

Package database owns the tokevo-billing schema lifecycle: the embedded SQL migration runner, and the schema-initialization check behind /readyz.

Mirrors services/auth/internal/infrastructure/database so the two peer services keep identical migration semantics (search_path-bound connection, {{SCHEMA}} templating, one transaction per file, versions recorded in \<schema>.schema_migrations). It diverges from auth in one deliberate way: auth's readiness is a connection ping and an empty DSN is a silent pass, because auth has a DB-less core-compat mode. Billing has none, so an empty DSN is an error and readiness additionally proves the configured schema was migrated (see CheckReady).

### `DefaultSchema`

DefaultSchema is the schema tokevo-billing owns when TOKEVO_BILLING_DB_SCHEMA is unset.

### `migrationTable`

migrationTable is the per-schema ledger of applied versions. Its presence is what readiness treats as "this schema is initialized".

### `migrationAdvisoryLockKey`

migrationAdvisoryLockKey is the cluster-wide key the migration runner serialises on. Chosen once and never changed: two processes computing different keys for the same schema would each think they held the lock.

It is a session-level `pg_advisory_lock`, not a transaction-level one, because the sequence it guards spans MANY transactions (one per file) plus the reads between them, and a transaction-scoped lock would be released after the first file.

### `RunMigrations`

RunMigrations applies every embedded .up.sql not yet recorded in \<schema>.schema_migrations, one transaction per file, under a cluster-wide advisory lock.

The lock is the B1 review's ruling, delivered here because B2 is the PR that makes it necessary. Without it, two replicas booting concurrently both read `schema_migrations`, both see version N as unapplied, and both try to apply it. For B1's single bootstrap file that was survivable: the per-file transaction plus the `schema_migrations` primary key meant the loser failed its INSERT and the process exited non-zero rather than corrupting anything. It stops being survivable the moment a migration carries a data backfill over a money table, where a partially applied duplicate is not self-correcting — so the lock lands in the same PR as the first financial migration, not after it.

- `bound, berr := dbutil.WithSearchPath(cfg.DSN, schema)`: Bind the migration connection to the target schema via search_path so unqualified table refs inside migration SQL resolve correctly. An unbindable DSN is refused rather than opened: a migration run whose search_path silently did not stick creates the money tables in `public`.
- `conn, err := db.Conn(ctx)`: The lock is taken on ONE dedicated connection held for the whole sequence. Taking it through the pool would be wrong twice over: `pg_advisory_lock` is session-scoped, so a pool that handed the unlock to a different connection would leave the lock held until the process exited, and a pool that reassigned the connection mid-sequence would run part of the migration without it.
- `if _, uerr := conn.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", migrationAdvisoryLockKey); uerr != nil {`: Unlock explicitly rather than relying on the connection closing: db.Conn returns the connection to the pool, where the session — and therefore the lock — would survive.
- `_ = uerr`: Not fatal: the session ends with the process, and the lock with it.

### `CheckReady`

CheckReady is the readiness probe's backing check. A bare connection ping is not enough: billing that can reach Postgres but whose schema was never migrated would report ready and then fail every real query. So the check is deliberately three-part —

1. a DSN must be configured at all (an empty DSN is a failure, never a silent pass — billing has no meaningful DB-less mode),
2. the connection must be live,
3. \<schema>.schema_migrations must exist AND carry at least one applied version, which is only true after the boot migrations have run against the schema this process is configured for. That also catches the misconfiguration where TOKEVO_BILLING_DB_SCHEMA points at a schema nobody migrated.

### `checkSchemaInitialized`

checkSchemaInitialized verifies the migration ledger exists in the configured schema and records at least one applied version.

Existence and row count are two round-trips on purpose. Folding them into one statement (e.g. `CASE WHEN to_regclass(...) IS NULL THEN ... ELSE (SELECT count(*) FROM <table>) END`) does not work: PostgreSQL resolves every relation in the statement at parse/plan time, so a missing table raises "relation does not exist" before the CASE is ever evaluated. The guard has to complete before the count is even submitted.

- `var exists bool`: Existence comes from the catalog rather than to_regclass('schema.table'). to_regclass parses its argument as an SQL identifier, so an unquoted mixed-case name is down-folded: PgIdentRE permits uppercase, and the migration runner creates the schema quoted (case-preserving), so a schema like "Billing_X" would exist as Billing_X while to_regclass looked for billing_x and returned NULL — migrations succeeding while readiness stayed 503 forever. pg_namespace.nspname / pg_class.relname hold the exact stored names and are compared here as literal parameters, so no folding happens.
- `var applied int`: Safe to interpolate: normalizeIdentifier validated the schema against PgIdentRE and migrationTable is a package constant; both are quoted.

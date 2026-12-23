# tokevo-services/services/core/internal/infra/database/migrationtest

## harness.go

Package migrationtest provides a test harness that applies real migration files from services/migrations against a live PostgreSQL database, so up and down migrations are tested as regular Go tests in CI.

Each test calls New(t) to get a Harness on its own clean schema, then drives the migrator forward and back via MigrateTo / MigrateDown, asserting on the resulting database state.

Tests skip cleanly when TOKEVO_TEST_DATABASE_URL is unset, mirroring the existing repository-level integration-test convention.

### `baselineVersion`

baselineVersion is the one and only migration version: 000001_baseline is the squash of the former migration chain, so every test that wants "the current schema" migrates to it.

### `DSNEnv`

DSNEnv is the environment variable that holds the test-database DSN. It must point at an isolated database — the harness drops and recreates the target schema on every New().

### `SchemaEnv`

SchemaEnv lets a test environment override the schema the harness installs into. Defaults to the production schema name so existing tests keep working without ceremony.

### `SchemaName`

SchemaName is the schema used by the application and managed by the migrate driver's MigrationsTable. Sourced from $TOKEVO_CORE_DB_SCHEMA when set so the same harness exercises a non-default schema in CI.

### `SkipIfNoDSN`

SkipIfNoDSN skips the calling test when DSNEnv is unset and returns the DSN otherwise.

### `BoundDSN`

BoundDSN returns the test DSN with the harness's schema bound into its search_path, skipping the test when no DSN is configured.

Five repository suites open their OWN \*gorm.DB against the same database, and each has to bind the schema the same way New() does. The search_path travels in the DSN rather than in a SET statement because gorm pools connections: a SET on one of them does not bind the others, and an unqualified table name then resolves differently depending on which connection served the query.

It is a helper rather than five copies because WithSearchPath REFUSES a schema name it cannot safely interpolate, and an error return handled five times is four more places for the handling to differ.

### `Harness`

Harness owns the \*sql.DB and \*migrate.Migrate for a single test. The schema is reset to empty on construction so tests start from a known version=0 state.

### `Harness.Conn`

Conn is the ONE connection every migration runs on, handed to the migrate driver by New. It is exposed so a test can set a session GUC on the connection the migrator will use (a database-level ALTER DATABASE SET would not reach it, because it started before the setting existed).

### `New`

New opens a connection to the test database, drops + recreates the llm_api schema (so version=0), and returns a ready Harness. Cleanup closes both the migrate driver and the underlying \*sql.DB.

- `if _, err := conn.ExecContext(context.Background(),`: Bind the migration connection to the target schema so unqualified table references inside migration SQL resolve to {{SCHEMA}}.
- `srcErr, dbErr := m.Close()`: migrate.Close() closes the underlying driver (and thus the dedicated conn) and the source.

### `Harness.MigrateTo`

MigrateTo applies up migrations until the database is at the requested version. ErrNoChange is treated as success.

### `Harness.MigrateDown`

MigrateDown rolls back exactly one migration step.

### `Harness.Version`

Version returns the current applied version, or 0 if no migrations have been applied.

### `Harness.Exec`

Exec runs a single SQL statement against the test database.

### `Harness.ExecExpectError`

ExecExpectError runs a statement that MUST fail, and asserts the failure names `want`.

It exists because the interesting half of a CHECK, a trigger or a unique index is what it REFUSES, and a test that only inserts legal rows proves nothing about it. Matching on a substring of the message rather than merely on "an error happened" is what stops the test passing for the wrong reason — a typo in the column list also produces an error.

### `Stmt`

Stmt is one statement inside a multi-statement transaction. See ExecTx.

### `S`

S builds a Stmt. Sugar, so a transaction reads as a list of statements rather than as a list of struct literals.

### `Harness.ExecTx`

ExecTx runs several statements inside ONE transaction and commits it.

It exists because statement-at-a-time autocommit cannot express an invariant that spans statements, and the schema adds one: a settlement resolution requires exactly one SEALED token_usage row, enforced by a DEFERRABLE INITIALLY DEFERRED constraint trigger. The real settle transaction writes the resolution FIRST and seals the usage row after it, which is legal because the check runs at COMMIT. Run those same two statements through Exec and each becomes its own transaction, so the check fires at the end of the first one and correctly refuses a resolution nothing has settled.

A test that seeds a settlement therefore has to seed it the way the system writes it. That is not test ceremony — it is the test agreeing with the rule.

### `Harness.ExecTxExpectError`

ExecTxExpectError runs a transaction that MUST fail, and asserts the failure names `want`. The failure may come from a statement or from COMMIT — a DEFERRED constraint speaks only at COMMIT, and a test that could not observe that would be blind to the half of the guard that matters.

### `Harness.QueryInt`

QueryInt runs a query that returns a single int column and returns its value. Used by the seeded-down tests to count rows before/after.

### `Harness.QueryStr`

QueryStr runs a query that returns a single text column and returns its value, or "(missing)" when the query matched no row.

A distinguishable sentinel rather than a Fatalf: half the assertions that want a rendered value ("which day did this bucket land on") are meaningful when there is NO bucket, and t.Fatalf inside a helper reports the helper's line rather than the missing bucket.

### `Harness.HasColumn`

HasColumn reports whether the given column exists on the given table in the llm_api schema.

### `Harness.HasTable`

HasTable reports whether the given table exists in the llm_api schema.

### `Harness.HasIndex`

HasIndex reports whether the given index exists in the llm_api schema.

### `Harness.SchemaSnapshot`

SchemaSnapshot returns a deterministic, line-oriented fingerprint of the columns, indexes, constraints, and enum labels that live in the llm_api schema. Used by up_down_up tests to assert the schema converges.

The snapshot intentionally excludes oids and other volatile identifiers so two runs against the same schema produce byte-identical output.

### `Harness.DeriveRollups`

DeriveRollups builds the 5-minute and daily buckets for every token_usage row that has none, the way CreateBatchWithRollups does in production.

It exists because the schema RETIRED the AFTER INSERT rollup triggers. Before that, a raw `INSERT INTO token_usage` in a test produced its buckets as a side effect, and a great many tests in this package were written against that. After it, the buckets are the Go batch writer's job — so a raw insert leaves a row with no bucket, and every guard that requires one (the settlement cost-correction, most of the schema seals) fails on a condition production never reaches.

The alternative was to reshape every seed into the batch writer's exact statement, which would couple these migration tests to a repository they are not testing. This does what the retired triggers did, under the declaration the schema requires, and leaves each test's seed readable as the row it means.

IT GROUPS ON ALL EIGHT KEY COLUMNS, api_key_id included. Grouping on seven — which it did until the schema widened uk_token_usage_5min — collapsed rows that the real schema keeps apart, so a test seeding two api keys got ONE bucket and any assertion about per-key behaviour was answered by a shape production never has. A helper that derives a different key than the table it derives into is worse than no helper.

- `var keyed bool`: THE HELPER FOLLOWS THE SCHEMA IT IS CALLED AGAINST. api_key_id joined the rollup key in the schema, and this is called by tests pinned both before and after that — so the column list is decided by asking the catalog rather than by assuming a version. Hard-coding it either way breaks half the callers: with the column, everything below the schema fails "column does not exist"; without it, everything above collapses rows the real key keeps apart, which is the quieter and worse failure.

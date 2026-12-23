# tokevo-services/services/core/internal/infra/database

## database.go

### `DB`

DB is the main application pool. Health checks and pool metrics read it, so only the main database provider assigns it; other pools must not.

### `Config`

Config holds database configuration

### `Connect`

Connect creates a new database connection with the given configuration. Callers must have already injected the target schema into the DSN's `search_path` runtime option (see dbutil.WithSearchPath). All TableName() implementations return unqualified names and rely on the connection-level search_path to resolve to the configured schema.

- `if otelTracingEnabled() {`: DB query spans via the gorm OTel plugin. Gated on OTEL_ENABLED so it is only wired when runtime.startTracerProvider has installed a real TracerProvider. WithoutMetrics: we export traces only (no meter provider is configured), so skip the plugin's metric instrumentation.

### `otelTracingEnabled`

otelTracingEnabled mirrors serviceruntime.BoolEnv for the database package (which takes no cross-service dependency). Kept local and tiny.

### `NewDB`

NewDB creates a new database connection using DSN

## migrate.go

### `AutoMigrate`

AutoMigrate applies all pending SQL migrations bundled with the service into the given schema. The schema is created if missing, the schema_migrations bookkeeping table lives inside it, and the literal "{{SCHEMA}}" inside any migration file is replaced with the (validated) schema identifier before the SQL is handed to the migration runner.

- `if err := gormDB.Exec(fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", schema)).Error; err != nil {`: Ensure target schema exists before running migrations
- `versions := migrationVersions(entries)`: The versions that actually have a migration file, ascending. Both the dirty recovery and the orphan check below resolve against this set rather than against arithmetic on the recorded number.
- `version, dirty, err := migrator.Version()`: Check current version and dirty state
- `prev, hasPrev := previousMigrationVersion(versions, version)`: If the database is dirty, force back to the newest version that ACTUALLY EXISTS below the dirty one, so the failed migration is retried rather than skipped.

  This deliberately does not decrement. `version-1` is a real version only when the numbering is contiguous, and this tree has gaps - 000070, 000072 and 000073 are retired (see TestNoUnclaimedVersionGaps). Decrementing into a gap turns a legible failure into a permanent one: the pointer then names a version with no file, and every later boot dies on "no migration found for version N" instead of on the migration that actually failed. That is exactly how dev stayed down for 24 hours - a failure at 000074 was "recovered" to 000073, which does not exist.

  Below the first migration there is no version to return to, so that case goes back to "nothing applied" and only when the schema is empty. A recorded 0 is the same state: no migration has that number.
- `if !dirty && version > 0 && len(versions) > 0 && !hasMigrationVersion(versions, version) {`: A pointer at a version with no migration file cannot be resolved by the runner: Up() must locate the current version in the source to know what comes next. golang-migrate reports only "no migration found for version N", which names neither the cause nor the fix. Say both, and fail with that rather than with a message that sends the reader to the wrong place.

### `resetFirstMigration`

resetFirstMigration records "no version" (NilVersion, not 0) so the first migration runs again. Migrations run in one transaction each, so one that failed leaves the schema empty. Anything found there means it may have been committed without being recorded, or that the objects belong to somebody else; neither can be told from here, so the operator decides.

### `migrationVersions`

migrationVersions returns every version that has an up migration in entries, ascending and deduplicated.

### `previousMigrationVersion`

previousMigrationVersion returns the highest version strictly below target. target itself need not exist - that is the point: the recorded pointer may name a version this tree no longer carries.

### `nextMigrationVersion`

nextMigrationVersion returns the lowest version strictly above target.

## migrate_template_fs.go

### `SchemaTemplateFS`

SchemaTemplateFS wraps an io/fs.FS containing SQL migration files and replaces the literal "{{SCHEMA}}" with the configured schema identifier at read time. The migration runner sees post-substitution bytes and is unaware that the underlying files are templated.

The schema field must already be validated against pgIdentRE — this type performs no quoting of its own. Substitution happens only when reading regular files; directory listings pass through unchanged.

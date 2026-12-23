package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	migratedb "github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	iofs "github.com/golang-migrate/migrate/v4/source/iofs"
	"gorm.io/gorm"

	"tokevo/contract/dbutil"
	"tokevo/core/internal/infra/logger"
	"tokevo/core/migrations"
)

// AutoMigrate applies all pending SQL migrations bundled with the service
// into the given schema. The schema is created if missing, the
// schema_migrations bookkeeping table lives inside it, and the literal
// "{{SCHEMA}}" inside any migration file is replaced with the (validated)
// schema identifier before the SQL is handed to the migration runner.
func AutoMigrate(gormDB *gorm.DB, schema string) (err error) {
	log := logger.GetLogger()

	schema = strings.TrimSpace(schema)
	if !dbutil.PgIdentRE.MatchString(schema) {
		return fmt.Errorf("invalid db schema %q", schema)
	}

	// List migration files
	log.Info().Msg("Scanning migration files...")
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("read migration directory: %w", err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			log.Info().Str("file", entry.Name()).Msg("Found migration file")
		}
	}

	if err := validateMigrationPairs(entries); err != nil {
		return err
	}

	sqlDB, err := gormDB.DB()
	if err != nil {
		return fmt.Errorf("retrieve sql db: %w", err)
	}

	// Ensure target schema exists before running migrations
	if err := gormDB.Exec(fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", schema)).Error; err != nil {
		log.Warn().Err(err).Str("schema", schema).Msg("Failed to create schema, may already exist")
	} else {
		log.Info().Str("schema", schema).Msg("Created schema")
	}

	conn, err := sqlDB.Conn(context.Background())
	if err != nil {
		return fmt.Errorf("acquire dedicated connection: %w", err)
	}

	driver, err := postgres.WithConnection(context.Background(), conn, &postgres.Config{
		MigrationsTable: "schema_migrations",
		SchemaName:      schema,
	})
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("initialize postgres driver: %w", err)
	}
	defer func() {
		if closeErr := driver.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("close migration connection: %w", closeErr)
		}
	}()

	source, err := iofs.New(SchemaTemplateFS{Base: migrations.FS, Schema: schema}, ".")
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	defer func() {
		if closeErr := source.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("close migration source: %w", closeErr)
		}
	}()

	migrator, err := migrate.NewWithInstance("iofs", source, "postgres", driver)
	if err != nil {
		return fmt.Errorf("create migrator: %w", err)
	}

	// The versions that actually have a migration file, ascending. Both the
	// dirty recovery and the orphan check below resolve against this set rather
	// than against arithmetic on the recorded number.
	versions := migrationVersions(entries)

	// Check current version and dirty state
	version, dirty, err := migrator.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		log.Warn().Err(err).Msg("Error getting migration version")
	} else if errors.Is(err, migrate.ErrNilVersion) {
		log.Info().Msg("No migrations have been applied yet")
	} else {
		log.Info().Uint("version", version).Bool("dirty", dirty).Msg("Current migration state")
	}

	// If the database is dirty, force back to the newest version that ACTUALLY
	// EXISTS below the dirty one, so the failed migration is retried rather than
	// skipped.
	//
	// This deliberately does not decrement. `version-1` is a real version only
	// when the numbering is contiguous, and this tree has gaps - 000070, 000072
	// and 000073 are retired (see TestNoUnclaimedVersionGaps). Decrementing into
	// a gap turns a legible failure into a permanent one: the pointer then names
	// a version with no file, and every later boot dies on "no migration found
	// for version N" instead of on the migration that actually failed. That is
	// exactly how dev stayed down for 24 hours - a failure at 000074 was
	// "recovered" to 000073, which does not exist.
	//
	// Below the first migration there is no version to return to, so that case
	// goes back to "nothing applied" and only when the schema is empty. A
	// recorded 0 is the same state: no migration has that number.
	prev, hasPrev := previousMigrationVersion(versions, version)
	switch {
	case err == nil && !hasPrev && (dirty || version == 0):
		if resetErr := resetFirstMigration(conn, migrator, schema, version, dirty); resetErr != nil {
			return resetErr
		}
		log.Warn().Msg("The first migration did not finish and left nothing behind; applying it again")
		version, dirty = 0, false
	case dirty:
		targetVersion := int(prev)

		log.Warn().
			Uint("version", version).
			Int("target_version", targetVersion).
			Msg("Database is in dirty state, forcing the previous existing version...")
		if forceErr := migrator.Force(targetVersion); forceErr != nil {
			return fmt.Errorf("force version %d to clear dirty state: %w", targetVersion, forceErr)
		}
		log.Info().Msg("Dirty state cleared")

		version, dirty = uint(targetVersion), false
	}

	// A pointer at a version with no migration file cannot be resolved by the
	// runner: Up() must locate the current version in the source to know what
	// comes next. golang-migrate reports only "no migration found for version N",
	// which names neither the cause nor the fix. Say both, and fail with that
	// rather than with a message that sends the reader to the wrong place.
	if !dirty && version > 0 && len(versions) > 0 && !hasMigrationVersion(versions, version) {
		return fmt.Errorf(
			"schema_migrations records version %d, but no migration file has that version "+
				"(this tree carries %06d..%06d; nearest present below is %s, above is %s). "+
				"A recorded version must exist in the migration set. This normally means a "+
				"migration that was applied to this database was later renumbered or removed, "+
				"or a dirty state was forced onto a retired number. Repair the pointer to the "+
				"version whose schema this database actually has - verify the schema first, "+
				"because the number alone does not prove what was applied",
			version, versions[0], versions[len(versions)-1],
			formatMigrationVersion(previousMigrationVersion(versions, version)),
			formatMigrationVersion(nextMigrationVersion(versions, version)),
		)
	}

	log.Info().Msg("Applying migrations...")
	err = migrator.Up()
	if err != nil {
		if errors.Is(err, migrate.ErrNoChange) {
			log.Info().Msg("No new migrations to apply")
		} else {
			log.Error().Err(err).Msg("Failed to apply migrations")
			return fmt.Errorf("apply migrations: %w", err)
		}
	} else {
		log.Info().Msg("Migrations applied successfully")
	}

	// Get final version
	finalVersion, _, versionErr := migrator.Version()
	if versionErr == nil {
		log.Info().Uint("version", finalVersion).Msg("Current migration version")
	}

	return nil
}

// resetFirstMigration records "no version" (NilVersion, not 0) so the first
// migration runs again. Migrations run in one transaction each, so one that
// failed leaves the schema empty. Anything found there means it may have been
// committed without being recorded, or that the objects belong to somebody
// else; neither can be told from here, so the operator decides.
func resetFirstMigration(conn *sql.Conn, migrator *migrate.Migrate, schema string, version uint, dirty bool) error {
	var objects int
	var example sql.NullString
	if err := conn.QueryRowContext(context.Background(), `
SELECT count(*), min(name) FROM (
    SELECT c.oid, c.relname::text AS name, 'pg_class'::regclass AS cat
      FROM pg_class c
     WHERE c.relnamespace = $1::regnamespace
       AND c.relname NOT IN ('schema_migrations', 'schema_migrations_pkey')
    UNION ALL
    SELECT p.oid, p.proname::text, 'pg_proc'::regclass
      FROM pg_proc p WHERE p.pronamespace = $1::regnamespace
    UNION ALL
    SELECT t.oid, t.typname::text, 'pg_type'::regclass
      FROM pg_type t
     WHERE t.typnamespace = $1::regnamespace AND t.typtype IN ('d', 'e', 'm', 'r')
) o
WHERE NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = o.cat AND d.objid = o.oid AND d.deptype = 'e')`,
		schema).Scan(&objects, &example); err != nil {
		return fmt.Errorf("check schema %s before retrying the first migration: %w", schema, err)
	}
	if objects > 0 {
		return fmt.Errorf(
			"schema_migrations in schema %[1]s records version %[2]d (dirty=%[3]t), so the first migration did not finish, "+
				"but the schema already holds %[4]d object(s), for example %[5]q. Nothing was changed. "+
				"If this is a new installation with no data to keep, run "+
				"DROP SCHEMA %[1]s CASCADE; and start again. "+
				"Otherwise back up the database, find out which migration the schema matches, and only then record it with "+
				"TRUNCATE %[1]s.schema_migrations; INSERT INTO %[1]s.schema_migrations (version, dirty) VALUES (<version>, false);",
			schema, version, dirty, objects, example.String)
	}
	if err := migrator.Force(migratedb.NilVersion); err != nil {
		return fmt.Errorf("clear the unfinished first migration: %w", err)
	}
	return nil
}

var migrationVersionRE = regexp.MustCompile(`^(\d+)_`)

// migrationVersions returns every version that has an up migration in entries,
// ascending and deduplicated.
func migrationVersions(entries []fs.DirEntry) []uint {
	seen := make(map[uint]struct{})
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".up.sql") {
			continue
		}
		match := migrationVersionRE.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		parsed, convErr := strconv.ParseUint(match[1], 10, 64)
		if convErr != nil {
			continue
		}
		seen[uint(parsed)] = struct{}{}
	}

	out := make([]uint, 0, len(seen))
	for version := range seen {
		out = append(out, version)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func hasMigrationVersion(versions []uint, target uint) bool {
	for _, version := range versions {
		if version == target {
			return true
		}
	}
	return false
}

// previousMigrationVersion returns the highest version strictly below target.
// target itself need not exist - that is the point: the recorded pointer may
// name a version this tree no longer carries.
func previousMigrationVersion(versions []uint, target uint) (uint, bool) {
	var found uint
	var ok bool
	for _, version := range versions {
		if version >= target {
			break
		}
		found, ok = version, true
	}
	return found, ok
}

// nextMigrationVersion returns the lowest version strictly above target.
func nextMigrationVersion(versions []uint, target uint) (uint, bool) {
	for _, version := range versions {
		if version > target {
			return version, true
		}
	}
	return 0, false
}

func formatMigrationVersion(version uint, ok bool) string {
	if !ok {
		return "none"
	}
	return fmt.Sprintf("%06d", version)
}

func validateMigrationPairs(entries []fs.DirEntry) error {
	upBases := make(map[string]struct{})
	downBases := make(map[string]struct{})

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		switch {
		case strings.HasSuffix(name, ".up.sql"):
			upBases[strings.TrimSuffix(name, ".up.sql")] = struct{}{}
		case strings.HasSuffix(name, ".down.sql"):
			downBases[strings.TrimSuffix(name, ".down.sql")] = struct{}{}
		}
	}

	var missingDown []string
	for base := range upBases {
		if _, ok := downBases[base]; !ok {
			missingDown = append(missingDown, base+".down.sql")
		}
	}

	var missingUp []string
	for base := range downBases {
		if _, ok := upBases[base]; !ok {
			missingUp = append(missingUp, base+".up.sql")
		}
	}

	sort.Strings(missingDown)
	sort.Strings(missingUp)

	if len(missingDown) == 0 && len(missingUp) == 0 {
		return nil
	}

	if len(missingDown) > 0 && len(missingUp) > 0 {
		return fmt.Errorf(
			"migration pair validation failed: missing up files: %s; missing down files: %s",
			strings.Join(missingUp, ", "),
			strings.Join(missingDown, ", "),
		)
	}

	if len(missingDown) > 0 {
		return fmt.Errorf(
			"migration pair validation failed: missing down files: %s",
			strings.Join(missingDown, ", "),
		)
	}

	return fmt.Errorf(
		"migration pair validation failed: missing up files: %s",
		strings.Join(missingUp, ", "),
	)
}

package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"tokevo/billing/migrations"
	"tokevo/contract/dbutil"
)

const DefaultSchema = "tokevo_billing"

const migrationTable = "schema_migrations"

type Config struct {
	DSN    string
	Schema string
}

const migrationAdvisoryLockKey int64 = 7268140502110001

func RunMigrations(ctx context.Context, cfg Config) error {
	if strings.TrimSpace(cfg.DSN) == "" {
		return fmt.Errorf("billing db dsn is required")
	}
	schema, err := normalizeIdentifier(cfg.Schema, DefaultSchema)
	if err != nil {
		return err
	}

	bound, berr := dbutil.WithSearchPath(cfg.DSN, schema)
	if berr != nil {
		return berr
	}
	db, err := sql.Open("pgx", bound)
	if err != nil {
		return fmt.Errorf("open billing db: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(30 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping billing db: %w", err)
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire billing migration connection: %w", err)
	}
	defer func() {
		if _, uerr := conn.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", migrationAdvisoryLockKey); uerr != nil {
			_ = uerr
		}
		_ = conn.Close()
	}()
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", migrationAdvisoryLockKey); err != nil {
		return fmt.Errorf("take billing migration advisory lock: %w", err)
	}

	return applySQLMigrations(ctx, conn, schema)
}

func CheckReady(ctx context.Context, cfg Config) error {
	if strings.TrimSpace(cfg.DSN) == "" {
		return errors.New("billing db dsn is not configured")
	}
	schema, err := normalizeIdentifier(cfg.Schema, DefaultSchema)
	if err != nil {
		return err
	}
	bound, berr := dbutil.WithSearchPath(cfg.DSN, schema)
	if berr != nil {
		return berr
	}
	db, err := sql.Open("pgx", bound)
	if err != nil {
		return fmt.Errorf("open billing db: %w", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping billing db: %w", err)
	}
	return checkSchemaInitialized(ctx, db, schema)
}

func checkSchemaInitialized(ctx context.Context, db *sql.DB, schema string) error {
	var exists bool
	if err := db.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1
  FROM pg_catalog.pg_class c
  JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = $1
    AND c.relname = $2
    AND c.relkind IN ('r', 'p')
)`, schema, migrationTable).Scan(&exists); err != nil {
		return fmt.Errorf("inspect billing schema %q: %w", schema, err)
	}
	if !exists {
		return fmt.Errorf("billing schema %q has no %s table; migrations have not run", schema, migrationTable)
	}
	var applied int
	if err := db.QueryRowContext(ctx, fmt.Sprintf(
		"SELECT count(*) FROM %s.%s", quoteIdent(schema), quoteIdent(migrationTable),
	)).Scan(&applied); err != nil {
		return fmt.Errorf("count applied billing migrations in %q: %w", schema, err)
	}
	if applied == 0 {
		return fmt.Errorf("billing schema %q records no applied migrations", schema)
	}
	return nil
}

func applySQLMigrations(ctx context.Context, db *sql.Conn, schema string) error {
	quotedSchema := quoteIdent(schema)
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS "+quotedSchema); err != nil {
		return fmt.Errorf("create billing schema: %w", err)
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`
CREATE TABLE IF NOT EXISTS %s.schema_migrations (
  version TEXT PRIMARY KEY,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`, quotedSchema)); err != nil {
		return fmt.Errorf("create billing schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("read billing migrations: %w", err)
	}
	for _, name := range migrationNames(entries) {
		applied, err := migrationApplied(ctx, db, quotedSchema, name)
		if err != nil {
			return err
		}
		if applied {
			continue
		}
		body, err := migrations.FS.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read billing migration %s: %w", name, err)
		}
		sqlBody := strings.ReplaceAll(string(body), "{{SCHEMA}}", quotedSchema)
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin billing migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, sqlBody); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply billing migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("INSERT INTO %s.schema_migrations (version) VALUES ($1)", quotedSchema), name); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record billing migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit billing migration %s: %w", name, err)
		}
	}
	return nil
}

func migrationApplied(ctx context.Context, db *sql.Conn, quotedSchema, name string) (bool, error) {
	var exists bool
	err := db.QueryRowContext(ctx,
		fmt.Sprintf("SELECT EXISTS (SELECT 1 FROM %s.schema_migrations WHERE version = $1)", quotedSchema),
		name,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check billing migration %s: %w", name, err)
	}
	return exists, nil
}

func migrationNames(entries []fs.DirEntry) []string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".up.sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names
}

func normalizeIdentifier(value, fallback string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = fallback
	}
	if !dbutil.PgIdentRE.MatchString(value) {
		return "", fmt.Errorf("invalid postgres identifier %q", value)
	}
	return value, nil
}

func quoteIdent(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

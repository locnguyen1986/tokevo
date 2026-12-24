package migrationtest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	iofs "github.com/golang-migrate/migrate/v4/source/iofs"
	_ "github.com/lib/pq"

	"tokevo/contract/dbutil"
	"tokevo/core/internal/infra/database"
	"tokevo/core/migrations"
)

const baselineVersion uint = 1

const DSNEnv = "TOKEVO_TEST_DATABASE_URL"

const SchemaEnv = "TOKEVO_CORE_DB_SCHEMA"

var SchemaName = func() string {
	v := strings.TrimSpace(os.Getenv(SchemaEnv))
	if v == "" {
		return "llm_api"
	}
	if !dbutil.PgIdentRE.MatchString(v) {
		panic(fmt.Sprintf("%s=%q is not a valid Postgres identifier", SchemaEnv, v))
	}
	return v
}()

func SkipIfNoDSN(t *testing.T) string {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv(DSNEnv))
	if dsn == "" {
		t.Skipf("%s is not set; skipping migration test", DSNEnv)
	}
	return dsn
}

func BoundDSN(t *testing.T) string {
	t.Helper()
	bound, err := dbutil.WithSearchPath(SkipIfNoDSN(t), SchemaName)
	if err != nil {
		t.Fatalf("bind search_path: %v", err)
	}
	return bound
}

type Harness struct {
	DB   *sql.DB
	M    *migrate.Migrate
	Conn *sql.Conn
}

func New(t *testing.T) *Harness {
	t.Helper()
	dsn := SkipIfNoDSN(t)

	bound, err := dbutil.WithSearchPath(dsn, SchemaName)
	if err != nil {
		t.Fatalf("bind search_path: %v", err)
	}
	db, err := sql.Open("postgres", bound)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	if _, err := db.ExecContext(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", SchemaName)); err != nil {
		_ = db.Close()
		t.Fatalf("drop schema: %v", err)
	}
	if _, err := db.ExecContext(context.Background(), fmt.Sprintf("CREATE SCHEMA %s", SchemaName)); err != nil {
		_ = db.Close()
		t.Fatalf("create schema: %v", err)
	}
	conn, err := db.Conn(context.Background())
	if err != nil {
		_ = db.Close()
		t.Fatalf("conn: %v", err)
	}
	if _, err := conn.ExecContext(context.Background(),
		fmt.Sprintf("SET search_path TO %s, public", SchemaName)); err != nil {
		_ = conn.Close()
		_ = db.Close()
		t.Fatalf("set search_path: %v", err)
	}
	drv, err := postgres.WithConnection(context.Background(), conn, &postgres.Config{
		MigrationsTable: "schema_migrations",
		SchemaName:      SchemaName,
	})
	if err != nil {
		_ = conn.Close()
		_ = db.Close()
		t.Fatalf("driver: %v", err)
	}
	src, err := iofs.New(database.SchemaTemplateFS{Base: migrations.FS, Schema: SchemaName}, ".")
	if err != nil {
		_ = drv.Close()
		_ = db.Close()
		t.Fatalf("source: %v", err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "postgres", drv)
	if err != nil {
		_ = drv.Close()
		_ = db.Close()
		t.Fatalf("migrate: %v", err)
	}

	h := &Harness{DB: db, M: m, Conn: conn}
	t.Cleanup(func() {
		srcErr, dbErr := m.Close()
		if srcErr != nil {
			t.Logf("close migrate source: %v", srcErr)
		}
		if dbErr != nil {
			t.Logf("close migrate driver: %v", dbErr)
		}
		_ = db.Close()
	})
	return h
}

func (h *Harness) MigrateTo(t *testing.T, version uint) {
	t.Helper()
	if err := h.M.Migrate(version); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("migrate to %d: %v", version, err)
	}
}

func (h *Harness) MigrateDown(t *testing.T) {
	t.Helper()
	if err := h.M.Steps(-1); err != nil {
		t.Fatalf("migrate down one step: %v", err)
	}
}

func (h *Harness) Version(t *testing.T) uint {
	t.Helper()
	v, _, err := h.M.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		return 0
	}
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	return v
}

func (h *Harness) Exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := h.DB.ExecContext(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

func (h *Harness) ExecExpectError(t *testing.T, sql, want string, args ...any) {
	t.Helper()
	_, err := h.DB.ExecContext(context.Background(), sql, args...)
	if err == nil {
		t.Fatalf("exec %q succeeded; expected a failure naming %q", sql, want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("exec %q failed with %v; expected the error to name %q", sql, err, want)
	}
}

type Stmt struct {
	SQL  string
	Args []any
}

func S(sql string, args ...any) Stmt { return Stmt{SQL: sql, Args: args} }

func (h *Harness) ExecTx(t *testing.T, stmts ...Stmt) {
	t.Helper()
	if err := h.execTx(stmts); err != nil {
		t.Fatalf("tx: %v", err)
	}
}

func (h *Harness) ExecTxExpectError(t *testing.T, want string, stmts ...Stmt) {
	t.Helper()
	err := h.execTx(stmts)
	if err == nil {
		t.Fatalf("transaction committed; expected a failure naming %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("transaction failed with %v; expected the error to name %q", err, want)
	}
}

func (h *Harness) execTx(stmts []Stmt) error {
	tx, err := h.DB.BeginTx(context.Background(), nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	for _, s := range stmts {
		if _, err := tx.ExecContext(context.Background(), s.SQL, s.Args...); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec %q: %w", s.SQL, err)
		}
	}
	if err := tx.Commit(); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func (h *Harness) QueryInt(t *testing.T, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := h.DB.QueryRowContext(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return n
}

func (h *Harness) QueryStr(t *testing.T, query string, args ...any) string {
	t.Helper()
	var s string
	err := h.DB.QueryRowContext(context.Background(), query, args...).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return "(missing)"
	}
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return s
}

func (h *Harness) HasColumn(t *testing.T, table, column string) bool {
	t.Helper()
	return h.QueryInt(t, `
		SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2 AND column_name = $3`,
		SchemaName, table, column) > 0
}

func (h *Harness) HasTable(t *testing.T, table string) bool {
	t.Helper()
	return h.QueryInt(t, `
		SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = $1 AND table_name = $2`,
		SchemaName, table) > 0
}

func (h *Harness) HasIndex(t *testing.T, index string) bool {
	t.Helper()
	return h.QueryInt(t, `
		SELECT COUNT(*) FROM pg_indexes
		WHERE schemaname = $1 AND indexname = $2`,
		SchemaName, index) > 0
}

func (h *Harness) SchemaSnapshot(t *testing.T) string {
	t.Helper()
	var b strings.Builder

	dump := func(header, q string, args ...any) {
		b.WriteString(header)
		b.WriteString("\n")
		rows, err := h.DB.QueryContext(context.Background(), q, args...)
		if err != nil {
			t.Fatalf("snapshot query %q: %v", header, err)
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatalf("snapshot scan: %v", err)
			}
			parts := make([]string, len(cols))
			for i, c := range cols {
				parts[i] = fmt.Sprintf("%s=%v", c, vals[i])
			}
			b.WriteString("  ")
			b.WriteString(strings.Join(parts, ","))
			b.WriteString("\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("snapshot rows: %v", err)
		}
	}

	dump("-- columns --", `
		SELECT table_name, column_name, data_type, is_nullable, column_default
		FROM information_schema.columns
		WHERE table_schema = $1
		ORDER BY table_name, column_name`, SchemaName)

	dump("-- indexes --", `
		SELECT tablename, indexname, indexdef
		FROM pg_indexes
		WHERE schemaname = $1
		ORDER BY tablename, indexname`, SchemaName)

	dump("-- constraints --", `
		SELECT conrelid::regclass::text AS table_name, conname, pg_get_constraintdef(oid) AS def
		FROM pg_constraint
		WHERE connamespace = ($1::text)::regnamespace
		ORDER BY table_name, conname`, SchemaName)

	dump("-- enums --", `
		SELECT n.nspname AS schema, t.typname AS type, e.enumlabel AS label
		FROM pg_type t
		JOIN pg_enum e ON t.oid = e.enumtypid
		JOIN pg_namespace n ON n.oid = t.typnamespace
		WHERE n.nspname = $1
		ORDER BY t.typname, e.enumsortorder`, SchemaName)

	return b.String()
}

func (h *Harness) DeriveRollups(t *testing.T) {
	t.Helper()

	var keyed bool
	if err := h.DB.QueryRowContext(context.Background(), `
		SELECT EXISTS (
		    SELECT 1 FROM information_schema.columns
		     WHERE table_schema = $1 AND table_name = 'token_usage_5min'
		       AND column_name = 'api_key_id')`, SchemaName).Scan(&keyed); err != nil {
		t.Fatalf("derive rollups: probe api_key_id: %v", err)
	}
	keyCol, keyExpr, groupBy := "", "", "GROUP BY 1, 2, 3, 4, 5, 6, 7"
	if keyed {
		keyCol = "api_key_id,"
		keyExpr = "COALESCE(u.api_key_id, '00000000-0000-0000-0000-000000000000'::uuid),"
		groupBy = "GROUP BY 1, 2, 3, 4, 5, 6, 7, 8"
	}

	tx, err := h.DB.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("derive rollups: begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(context.Background(), `SET LOCAL TIME ZONE 'UTC'; SET LOCAL tokevo.usage_rollup_write = 'on'`); err != nil {
		t.Fatalf("derive rollups: declare: %v", err)
	}
	derive := fmt.Sprintf(`
INSERT INTO token_usage_5min (
    bucket_time, user_id, project_id, model, provider, organization_id, team_id,
    %s
    total_prompt_tokens, total_completion_tokens, total_tokens,
    request_count, estimated_cost_usd, updated_at)
SELECT date_trunc('hour', u.created_at)
           + (floor(extract(minute FROM u.created_at) / 5) * interval '5 minutes'),
       u.user_id, COALESCE(u.project_id, ''), u.model, u.provider,
       COALESCE(u.organization_id, 0), COALESCE(u.team_id, 0),
       %s
       SUM(u.prompt_tokens), SUM(u.completion_tokens), SUM(u.total_tokens),
       COUNT(*), SUM(COALESCE(u.estimated_cost_usd, 0)), NOW()
FROM token_usage u
%s
ON CONFLICT DO NOTHING;

INSERT INTO token_usage_daily (
    usage_date, user_id, project_id, model, provider, organization_id, team_id,
    %s
    total_prompt_tokens, total_completion_tokens, total_tokens,
    request_count, estimated_cost_usd, updated_at)
SELECT DATE(u.created_at), u.user_id, COALESCE(u.project_id, ''), u.model, u.provider,
       COALESCE(u.organization_id, 0), COALESCE(u.team_id, 0),
       %s
       SUM(u.prompt_tokens), SUM(u.completion_tokens), SUM(u.total_tokens),
       COUNT(*), SUM(COALESCE(u.estimated_cost_usd, 0)), NOW()
FROM token_usage u
%s
ON CONFLICT DO NOTHING;`, keyCol, keyExpr, groupBy, keyCol, keyExpr, groupBy)
	if _, err := tx.ExecContext(context.Background(), derive); err != nil {
		t.Fatalf("derive rollups: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("derive rollups: commit: %v", err)
	}
}

package main

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/analytics/pricing"
	"tokevo/core/internal/domain/tokenusage"
)

// The two columns that decide what the backfill may touch: a settled row is
// sealed by the database, and a deleted model no longer has a price.
func TestBackfillSkipsSettledRowsAndDeletedModelsPostgres(t *testing.T) {
	dsn := os.Getenv("TOKEVO_CORE_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TOKEVO_CORE_TEST_DB_DSN not set")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	ctx := t.Context()
	schema := "costbackfill_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, strings.ReplaceAll(query, "{{S}}", schema), args...)
		require.NoError(t, err)
	}
	exec(`CREATE SCHEMA {{S}}`)
	t.Cleanup(func() { _, _ = db.Exec(fmt.Sprintf(`DROP SCHEMA %s CASCADE`, schema)) })
	exec(`CREATE TABLE {{S}}.provider_models (model_public_id text, pricing jsonb, active bool, deleted_at timestamptz)`)
	exec(`CREATE TABLE {{S}}.token_usage (id bigint PRIMARY KEY, source text, model text,
		prompt_tokens int, completion_tokens int, cache_creation_tokens int, cache_read_tokens int,
		estimated_cost_usd numeric(24,12), settled_at timestamptz, created_at timestamptz DEFAULT now())`)
	exec(`CREATE FUNCTION {{S}}.sealed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'sealed'; END $$`)
	exec(`CREATE TRIGGER sealed BEFORE UPDATE ON {{S}}.token_usage FOR EACH ROW WHEN (OLD.settled_at IS NOT NULL) EXECUTE FUNCTION {{S}}.sealed()`)
	price := func(micro int) string {
		return fmt.Sprintf(`{"lines":[{"unit":"per_1k_prompt_tokens","amount_micro_usd":%d,"currency":"USD"}]}`, micro)
	}
	exec(`INSERT INTO {{S}}.provider_models VALUES ('m', $1, true, now()), ('m', $2, true, NULL)`, price(9_000_000), price(1_000_000))
	exec(`INSERT INTO {{S}}.token_usage VALUES (1, 'proxy', 'm', 1000, 0, 0, 0, 7, now()), (2, 'proxy', 'm', 1000, 0, 0, 0, 7, NULL)`)

	calc := tokenusage.NewCostCalculatorWith(pricing.AsPriceLookup(pricing.NewDBSource(sqlProviderModelLookup{db: db, schema: schema}, 0)))
	stats := runBackfill(ctx, db, schema, 10, time.Time{}, false, calc)
	require.EqualValues(t, 1, stats.scanned)
	require.EqualValues(t, 1, stats.updated)

	for id, want := range map[int]string{1: "7", 2: "1"} {
		var cost decimal.Decimal
		require.NoError(t, db.QueryRowContext(ctx, fmt.Sprintf(`SELECT estimated_cost_usd FROM %s.token_usage WHERE id = $1`, schema), id).Scan(&cost))
		require.True(t, cost.Equal(decimal.RequireFromString(want)), "row %d costs %s, want %s", id, cost, want)
	}
}

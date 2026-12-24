package migrationtest

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

const insertUsageSQL = `
	INSERT INTO token_usage
	    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
	     api_key_id, organization_id, team_id,
	     estimated_cost_usd, execution_id, source, created_at, settled_at)
	VALUES ($1, 'gpt-5', 'openai', 10, 5, 15, $2, $3, $4, $5, $6, 'proxy', $7, $8)`

func bucketCostMicros(t *testing.T, h *Harness, table, user, apiKey string) int64 {
	t.Helper()
	var micros sql.NullInt64
	q := fmt.Sprintf(`
		SELECT (estimated_cost_usd * 1000000)::bigint
		  FROM %s
		 WHERE user_id = $1 AND api_key_id = $2`, table)
	err := h.DB.QueryRow(q, user, apiKey).Scan(&micros)
	if errors.Is(err, sql.ErrNoRows) {
		return -1
	}
	require.NoError(t, err)
	if !micros.Valid {
		return -1
	}
	return micros.Int64
}

func functionDef(t *testing.T, h *Harness, sig string) string {
	t.Helper()
	var def string
	require.NoError(t, h.DB.QueryRow(fmt.Sprintf(
		`SELECT pg_get_functiondef(%s.usage_maintenance_guard_oid($1))`, SchemaName),
		sig).Scan(&def))
	return def
}

func Test000087_AnAdoptedRowCorrectsTheAggregateWithoutDoubleCounting(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	const (
		user   = "b2adopt"
		key    = "aaaaaaaa-3333-4000-8000-000000000001"
		exec   = "cccccccc-3333-4000-8000-000000000001"
		charge = "dddddddd-3333-4000-8000-000000000001"
		when   = "2026-03-12T05:22:00Z"
	)

	h.Exec(t, insertUsageSQL, user, key, 7, 3, 0.4, exec, when, nil)
	h.DeriveRollups(t)
	require.Equal(t, int64(400000),
		bucketCostMicros(t, h, "token_usage_5min", user, key))

	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "2.000000000000")
	h.ExecTx(t,
		S(resolutionInsertSQL, exec, charge, 1.75, 1.75, 2),
		S(`UPDATE token_usage SET estimated_cost_usd = 1.75, settled_at = now()
		   WHERE execution_id = $1`, exec))

	require.Equal(t, int64(1750000),
		bucketCostMicros(t, h, "token_usage_5min", user, key),
		"the bucket must end at the customer charge, not at charge + estimate")
	require.Equal(t, int64(1750000),
		bucketCostMicros(t, h, "token_usage_daily", user, key))
	require.Equal(t, int64(1), h.QueryInt(t,
		`SELECT request_count FROM token_usage_5min WHERE user_id = $1`, user),
		"one request, counted once: the adoption is a correction and not a second row")
	require.Equal(t, int64(15), h.QueryInt(t,
		`SELECT total_tokens FROM token_usage_daily WHERE user_id = $1`, user))
	require.Equal(t, int64(1), h.QueryInt(t,
		`SELECT count(*) FROM token_usage_daily WHERE user_id = $1`, user))

	require.Equal(t, int64(0), h.QueryInt(t, `
		SELECT count(*) FROM settled_usage_rollup_shortfall(
		    '2026-03-01T00:00:00Z'::timestamptz, '2026-04-01T00:00:00Z'::timestamptz)
		 WHERE user_id = $1`, user))
}

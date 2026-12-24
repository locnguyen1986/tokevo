package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func (f *fixture) overlaps() int {
	f.t.Helper()
	var n int
	require.NoError(f.t, f.db.QueryRow(`
		SELECT (SELECT count(*) FROM offering_costs a JOIN offering_costs b
		          ON a.provider_model_id = b.provider_model_id AND a.source = b.source AND a.id < b.id
		         WHERE tstzrange(a.effective_from, a.superseded_at) && tstzrange(b.effective_from, b.superseded_at))
		     + (SELECT count(*) FROM model_sell_prices a JOIN model_sell_prices b
		          ON a.model_catalog_id = b.model_catalog_id AND COALESCE(a.provider_model_id, 0) = COALESCE(b.provider_model_id, 0)
		         AND a.organization_id IS NULL AND b.organization_id IS NULL AND a.id < b.id
		         WHERE tstzrange(a.effective_from, a.superseded_at) && tstzrange(b.effective_from, b.superseded_at))`).Scan(&n))
	return n
}

func TestBackfillRefusesAVersionBeforeClosedHistoryEndsPostgres(t *testing.T) {
	for _, kind := range []string{"cost", "sell"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t)
			c := f.catalog("acme/closed-later", true)
			o := f.row(0, "acme/closed-later", c, price(perRequest(100)), "synced", true)
			switch kind {
			case "cost":
				f.exec(`INSERT INTO offering_costs (provider_model_id, price, source, reason, effective_from, superseded_at)
					VALUES ($1, $2::jsonb, 'legacy', 'earlier', now() - interval '1 hour', now() + interval '1 hour')`, o, price(perRequest(50)))
			case "sell":
				f.exec(`INSERT INTO model_sell_prices (model_catalog_id, price, reason, effective_from, superseded_at)
					VALUES ($1, $2::jsonb, 'earlier', now() - interval '1 hour', now() + interval '1 hour')`, c, price(perRequest(50)))
			}

			var out bytes.Buffer
			_, err := run(context.Background(), f.db, options{schema: f.schema}, &out)
			require.Zero(t, f.overlaps(), "the backfill wrote a version overlapping closed history: %s", out.String())
			require.Error(t, err, "the backfill must refuse a version that starts before the key's history ends")
			require.Nil(t, f.position(o), "the refused key's transaction committed")
		})
	}
}

func TestBackfillStartsAfterAVersionClosedWhileItWaitedPostgres(t *testing.T) {
	for _, kind := range []string{"cost", "sell"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t)
			f.db.SetMaxOpenConns(4)
			c := f.catalog("acme/closed-meanwhile", true)
			o := f.row(0, "acme/closed-meanwhile", c, price(perRequest(100)), "synced", true)
			var parent, closeOpen string
			switch kind {
			case "cost":
				f.exec(`INSERT INTO offering_costs (provider_model_id, price, source, reason, effective_from)
					VALUES ($1, $2::jsonb, 'legacy', 'earlier', now() - interval '1 hour')`, o, price(perRequest(50)))
				parent = `SELECT id FROM provider_models WHERE id = $1 FOR KEY SHARE`
				closeOpen = `UPDATE offering_costs SET superseded_at = clock_timestamp()
					WHERE provider_model_id = $1 AND superseded_at IS NULL`
			case "sell":
				f.exec(`INSERT INTO model_sell_prices (model_catalog_id, price, reason, effective_from)
					VALUES ($1, $2::jsonb, 'earlier', now() - interval '1 hour')`, c, price(perRequest(50)))
				parent = `SELECT id FROM model_catalogs WHERE id = $1 FOR KEY SHARE`
				closeOpen = `UPDATE model_sell_prices SET superseded_at = clock_timestamp()
					WHERE model_catalog_id = $1 AND provider_model_id IS NULL AND superseded_at IS NULL`
			}
			target := o
			if kind == "sell" {
				target = c
			}

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			conn, err := f.db.Conn(ctx)
			require.NoError(t, err)
			defer conn.Close()
			var pid int
			require.NoError(t, conn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid))
			wtx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
			require.NoError(t, err)
			defer func() { _ = wtx.Rollback() }()
			_, err = wtx.ExecContext(ctx, parent, target)
			require.NoError(t, err)

			done := make(chan error, 1)
			var out bytes.Buffer
			go func() {
				_, err := run(ctx, f.db, options{schema: f.schema}, &out)
				done <- err
			}()
			waitBlockedBy(t, f.db, pid)

			res, err := wtx.ExecContext(ctx, closeOpen, target)
			require.NoError(t, err)
			n, err := res.RowsAffected()
			require.NoError(t, err)
			require.EqualValues(t, 1, n)
			require.NoError(t, wtx.Commit())

			select {
			case err := <-done:
				require.NoError(t, err, out.String())
			case <-ctx.Done():
				t.Fatal("the backfill did not finish within 60s")
			}
			require.Zero(t, f.overlaps(), "the backfill's version overlaps the version closed while it waited: %s", out.String())
			require.NotNil(t, f.position(o), "the backfill did not process the key")
			switch kind {
			case "cost":
				require.Equal(t, []string{"legacy:" + f.jsonb(price(perRequest(100)))}, f.costs(o))
			case "sell":
				require.Equal(t, f.jsonb(price(perRequest(100))), f.sell(c, 0))
			}
		})
	}
}

func TestBackfillReconcileKeepsAnIndependentManualCostPostgres(t *testing.T) {
	for _, reason := range []string{"negotiated rate", "reconcile", "backfill"} {
		t.Run(reason, func(t *testing.T) {
			f := newFixture(t)
			c := f.catalog("acme/negotiated", true)
			o := f.row(0, "acme/negotiated", c, price(perRequest(100)), "synced", true)
			other := f.catalog("acme/other", true)
			o2 := f.row(0, "acme/other", other, price(perRequest(50)), "synced", true)
			f.run(options{})
			require.Equal(t, []string{"legacy:" + f.jsonb(price(perRequest(100)))}, f.costs(o))

			f.exec(`INSERT INTO offering_costs (provider_model_id, price, source, reason)
				VALUES ($1, $2::jsonb, 'manual', $3)`, o, price(perRequest(25)), reason)
			f.exec(`UPDATE provider_models SET pricing = $1::jsonb WHERE id = $2`, price(perRequest(60)), o2)

			_, out := f.run(options{reconcile: true})
			require.Equal(t, []string{
				"legacy:" + f.jsonb(price(perRequest(100))),
				"manual:" + f.jsonb(price(perRequest(25))),
			}, f.costs(o), "the manual cost was replaced: %s", out)
			require.Contains(t, out, fmt.Sprintf("refused: acme/negotiated: offering %d has an open manual cost", o))
			require.Equal(t, f.jsonb(price(perRequest(100))), f.sell(c, 0), "the sell price is unchanged")
			require.Equal(t, []string{"legacy:" + f.jsonb(price(perRequest(60)))}, f.costs(o2), "the other offering is still reconciled")
		})
	}
}

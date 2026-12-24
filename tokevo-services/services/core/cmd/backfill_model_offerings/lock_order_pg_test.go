package main

import (
	"bytes"
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func waitBlockedBy(t *testing.T, db *sql.DB, blocker int) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		var n int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))`, blocker).Scan(&n))
		if n > 0 {
			return
		}
		require.True(t, time.Now().Before(deadline), "no backend blocked on pid %d within 30s", blocker)
		time.Sleep(20 * time.Millisecond)
	}
}

func TestBackfillAndAdminSellEditDoNotDeadlockPostgres(t *testing.T) {
	db, schema := newBackfillDB(t)
	db.SetMaxOpenConns(4)
	f := &fixture{t: t, db: db, schema: schema}
	require.NoError(t, db.QueryRow(`INSERT INTO providers (public_id, display_name, kind) VALUES ('prov_lock', 'prov_lock', 'custom') RETURNING id`).Scan(&f.provider[0]))
	cat := f.catalog("acme/lock", true)
	offering := f.row(0, "acme/lock", cat, price(perRequest(100)), "synced", true)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	admin, err := db.Conn(ctx)
	require.NoError(t, err)
	defer admin.Close()
	var adminPID int
	require.NoError(t, admin.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&adminPID))
	adminTx, err := admin.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = adminTx.Rollback() }()
	_, err = adminTx.ExecContext(ctx, `SELECT id FROM model_catalogs WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, cat)
	require.NoError(t, err)

	done := make(chan error, 1)
	var out bytes.Buffer
	go func() {
		_, err := run(ctx, db, options{schema: schema}, &out)
		done <- err
	}()
	waitBlockedBy(t, db, adminPID)

	_, err = adminTx.ExecContext(ctx, `INSERT INTO model_sell_prices (model_catalog_id, provider_model_id, price, reason)
		VALUES ($1, $2, $3::jsonb, 'admin edit')`, cat, offering, price(perRequest(120)))
	require.NoError(t, err)
	_, err = adminTx.ExecContext(ctx, `UPDATE provider_models SET pricing = $1::jsonb, pricing_source = 'manual' WHERE id = $2`,
		price(perRequest(120)), offering)
	require.NoError(t, err, "the admin edit deadlocked with the backfill")
	require.NoError(t, adminTx.Commit())

	select {
	case err := <-done:
		require.NoError(t, err, out.String())
	case <-ctx.Done():
		t.Fatal("the backfill did not finish within 60s")
	}
	require.NotNil(t, f.position(offering), "the backfill did not process the key")
	require.Equal(t, f.jsonb(price(perRequest(120))), f.str(`SELECT pricing::text FROM provider_models WHERE id = $1`, offering))
}

func TestBackfillRetriesAKeyWhoseRowChangedModelPostgres(t *testing.T) {
	db, schema := newBackfillDB(t)
	db.SetMaxOpenConns(4)
	f := &fixture{t: t, db: db, schema: schema}
	require.NoError(t, db.QueryRow(`INSERT INTO providers (public_id, display_name, kind) VALUES ('prov_move', 'prov_move', 'custom') RETURNING id`).Scan(&f.provider[0]))
	from := f.catalog("acme/move", true)
	to := f.catalog("acme/move-target", true)
	offering := f.row(0, "acme/move", from, price(perRequest(100)), "synced", true)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := db.Conn(ctx)
	require.NoError(t, err)
	defer admin.Close()
	var adminPID int
	require.NoError(t, admin.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&adminPID))
	adminTx, err := admin.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = adminTx.Rollback() }()
	_, err = adminTx.ExecContext(ctx, `SELECT id FROM model_catalogs WHERE id = $1 FOR UPDATE`, to)
	require.NoError(t, err)
	_, err = adminTx.ExecContext(ctx, `UPDATE provider_models SET model_catalog_id = $1 WHERE id = $2`, to, offering)
	require.NoError(t, err)

	done := make(chan error, 1)
	var out bytes.Buffer
	go func() {
		_, err := run(ctx, db, options{schema: schema}, &out)
		done <- err
	}()
	waitBlockedBy(t, db, adminPID)
	require.NoError(t, adminTx.Commit())

	select {
	case err := <-done:
		require.NoError(t, err, out.String())
	case <-ctx.Done():
		t.Fatal("the backfill did not finish within 60s")
	}
	require.Contains(t, out.String(), "acme/move: a row changed model while the key was being locked; retrying")
	require.NotNil(t, f.position(offering))
	require.Equal(t, f.jsonb(price(perRequest(100))), f.sell(to, 0), "the retried key priced the row's new model")
}

func TestBackfillDryRunLocksModelsInOneGlobalOrderPostgres(t *testing.T) {
	db, schema := newBackfillDB(t)
	db.SetMaxOpenConns(4)
	f := &fixture{t: t, db: db, schema: schema}
	require.NoError(t, db.QueryRow(`INSERT INTO providers (public_id, display_name, kind) VALUES ('prov_dry', 'prov_dry', 'custom') RETURNING id`).Scan(&f.provider[0]))
	require.NoError(t, db.QueryRow(`INSERT INTO providers (public_id, display_name, kind) VALUES ('prov_dry2', 'prov_dry2', 'custom') RETURNING id`).Scan(&f.provider[1]))
	m1 := f.catalog("acme/m1", true)
	m2 := f.catalog("acme/m2", true)
	require.Less(t, m1, m2)
	a := f.row(0, "acme/a", m2, price(perRequest(100)), "synced", true)
	f.row(0, "acme/b", m1, price(perRequest(100)), "synced", true)
	f.row(1, "acme/b", m2, price(perRequest(100)), "synced", true)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := db.Conn(ctx)
	require.NoError(t, err)
	defer admin.Close()
	var adminPID int
	require.NoError(t, admin.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&adminPID))
	adminTx, err := admin.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = adminTx.Rollback() }()
	_, err = adminTx.ExecContext(ctx, `SELECT id FROM model_catalogs WHERE id = $1 FOR UPDATE`, m1)
	require.NoError(t, err)

	done := make(chan error, 1)
	var out bytes.Buffer
	go func() {
		_, err := run(ctx, db, options{schema: schema, dryRun: true}, &out)
		done <- err
	}()
	waitBlockedBy(t, db, adminPID)

	_, err = adminTx.ExecContext(ctx, `SELECT id FROM model_catalogs WHERE id = $1 FOR UPDATE`, m2)
	require.NoError(t, err, "the admin edit deadlocked with the dry run")
	require.NoError(t, adminTx.Commit())

	select {
	case err := <-done:
		require.NoError(t, err, out.String())
	case <-ctx.Done():
		t.Fatal("the dry run did not finish within 60s")
	}
	require.Nil(t, f.position(a), "a dry run writes nothing")
}

func TestBackfillDryRunNeverWaitsOnAModelCreatedSinceItsGlobalLockPostgres(t *testing.T) {
	db, schema := newBackfillDB(t)
	db.SetMaxOpenConns(6)
	f := &fixture{t: t, db: db, schema: schema}
	require.NoError(t, db.QueryRow(`INSERT INTO providers (public_id, display_name, kind) VALUES ('prov_new', 'prov_new', 'custom') RETURNING id`).Scan(&f.provider[0]))
	m := f.catalog("acme/a", true)
	a := f.row(0, "acme/a", m, price(perRequest(100)), "synced", true)
	f.row(0, "acme/b", 0, price(perRequest(100)), "synced", true)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	begin := func() (*sql.Tx, int) {
		conn, err := db.Conn(ctx)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		var pid int
		require.NoError(t, conn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid))
		tx, err := conn.BeginTx(ctx, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = tx.Rollback() })
		return tx, pid
	}
	rowHolder, rowPID := begin()
	_, err := rowHolder.ExecContext(ctx, `SELECT id FROM provider_models WHERE id = $1 FOR UPDATE`, a)
	require.NoError(t, err)

	done := make(chan error, 1)
	var out bytes.Buffer
	go func() {
		_, err := run(ctx, db, options{schema: schema, dryRun: true}, &out)
		done <- err
	}()
	waitBlockedBy(t, db, rowPID)

	created := f.catalog("acme/b", true)
	modelHolder, _ := begin()
	_, err = modelHolder.ExecContext(ctx, `SELECT id FROM model_catalogs WHERE id = $1 FOR UPDATE`, created)
	require.NoError(t, err)
	require.NoError(t, rowHolder.Commit())

	select {
	case err := <-done:
		require.Error(t, err, out.String())
		require.Contains(t, err.Error(), "55P03", "the dry run must fail with lock_not_available, not wait or deadlock")
	case <-ctx.Done():
		t.Fatal("the dry run waited on the new model's lock")
	}
	_, err = modelHolder.ExecContext(ctx, `SELECT id FROM provider_models WHERE id = $1 FOR UPDATE`, a)
	require.NoError(t, err)
	require.NoError(t, modelHolder.Commit())
}

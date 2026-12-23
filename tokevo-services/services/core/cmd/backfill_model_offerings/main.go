package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"sort"

	_ "github.com/lib/pq"

	"tokevo/contract/dbutil"
)

type options struct {
	schema    string
	dryRun    bool
	reconcile bool
}

type stats struct {
	keys             int
	processed        int
	skipped          int
	partial          int
	writes           int
	noRoutablePriced int
}

func main() {
	dsn := flag.String("dsn", "", "Postgres DSN (or set BACKFILL_DSN)")
	schema := flag.String("schema", "llm_api", "core database schema")
	dryRun := flag.Bool("dry-run", false, "print the planned writes and roll back")
	reconcile := flag.Bool("reconcile", false, "also pick up rows created or repriced since the first run")
	flag.Parse()

	if *dsn == "" {
		*dsn = os.Getenv("BACKFILL_DSN")
	}
	if *dsn == "" {
		log.Fatal("either -dsn or BACKFILL_DSN required")
	}
	if !dbutil.PgIdentRE.MatchString(*schema) {
		log.Fatalf("invalid schema name %q (must match %s)", *schema, dbutil.PgIdentRE.String())
	}

	ctx := context.Background()
	db, err := sql.Open("postgres", *dsn)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		log.Fatalf("ping: %v", err)
	}

	st, err := run(ctx, db, options{schema: *schema, dryRun: *dryRun, reconcile: *reconcile}, os.Stdout)
	if err != nil {
		log.Fatalf("backfill: %v", err)
	}
	mode := "applied"
	if *dryRun {
		mode = "DRY RUN (rolled back)"
	}
	log.Printf("backfill %s: keys=%d processed=%d skipped=%d needs_reconcile=%d writes=%d no_routable_priced_models=%d",
		mode, st.keys, st.processed, st.skipped, st.partial, st.writes, st.noRoutablePriced)
}

func run(ctx context.Context, db *sql.DB, opts options, out io.Writer) (stats, error) {
	var st stats
	t := tables{schema: opts.schema}
	ex := executor{db: db, t: t}
	if opts.dryRun {
		tx, err := beginTx(ctx, db)
		if err != nil {
			return st, err
		}
		defer func() { _ = tx.Rollback() }()
		if err := lockAllCatalogs(ctx, tx, t); err != nil {
			return st, fmt.Errorf("lock models: %w", err)
		}
		ex.dry = tx
	}
	keys, err := modelKeys(ctx, db, t)
	if err != nil {
		return st, err
	}
	models := map[catalogRef]modelPricing{}
	st.keys = len(keys)
	for _, key := range keys {
		res, err := processKey(ctx, ex, t, key, opts, out)
		if err != nil {
			return st, fmt.Errorf("model %q: %w", key, err)
		}
		switch res.outcome {
		case outcomeProcessed:
			st.processed++
		case outcomePartial:
			st.partial++
		default:
			st.skipped++
		}
		st.writes += res.writes
		for ref, m := range res.report.models {
			prior := models[ref]
			models[ref] = modelPricing{priced: prior.priced || m.priced, routablePriced: prior.routablePriced || m.routablePriced}
		}
	}
	var unpriced []string
	for ref, m := range models {
		if m.priced && !m.routablePriced {
			unpriced = append(unpriced, ref.String())
		}
	}
	sort.Strings(unpriced)
	st.noRoutablePriced = len(unpriced)
	for _, name := range unpriced {
		fmt.Fprintf(out, "note: %s has priced offerings but no routable one; no default sell price\n", name)
	}
	if opts.reconcile {
		n, err := ex.inTx(ctx, func(tx *sql.Tx) ([]op, error) {
			return planLifecycles(ctx, tx, t)
		}, out)
		if err != nil {
			return st, fmt.Errorf("lifecycles: %w", err)
		}
		st.writes += n
	}
	return st, nil
}

func modelKeys(ctx context.Context, db *sql.DB, t tables) ([]string, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(
		`SELECT DISTINCT model_public_id FROM %s WHERE deleted_at IS NULL ORDER BY 1`, t.pm()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

type outcome int

const (
	outcomeSkipped outcome = iota
	outcomeProcessed
	outcomePartial
)

type keyResult struct {
	outcome outcome
	writes  int
	report  keyReport
}

const keyAttempts = 5

func processKey(ctx context.Context, ex executor, t tables, key string, opts options, out io.Writer) (keyResult, error) {
	for attempt := 1; ; attempt++ {
		res, err := processKeyOnce(ctx, ex, t, key, opts, out)
		if !errors.Is(err, errCatalogsMoved) || ex.dry != nil || attempt == keyAttempts {
			return res, err
		}
		fmt.Fprintf(out, "note: %s: a row changed model while the key was being locked; retrying\n", key)
	}
}

func processKeyOnce(ctx context.Context, ex executor, t tables, key string, opts options, out io.Writer) (keyResult, error) {
	var res keyResult
	n, err := ex.inTx(ctx, func(tx *sql.Tx) ([]op, error) {
		k, err := loadKey(ctx, tx, t, key, ex.dry != nil)
		if err != nil {
			return nil, err
		}
		switch {
		case k.unprocessed():
			res.outcome = outcomeProcessed
			return planKey(ctx, tx, t, k, "backfill", &res.report, out)
		case k.processed() && !opts.reconcile:
			return nil, nil
		case !opts.reconcile:
			res.outcome = outcomePartial
			fmt.Fprintf(out, "note: %s has rows added after the backfill; run with -reconcile\n", key)
			return nil, nil
		default:
			res.outcome = outcomeProcessed
			return planKey(ctx, tx, t, k, "reconcile", &res.report, out)
		}
	}, out)
	res.writes = n
	return res, err
}

type op struct {
	desc  string
	sql   string
	args  []any
	price func(w *priceWriter) error
}

func beginTx(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	return db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

type executor struct {
	db  *sql.DB
	t   tables
	dry *sql.Tx
}

func (ex executor) inTx(ctx context.Context, plan func(*sql.Tx) ([]op, error), out io.Writer) (int, error) {
	tx := ex.dry
	if tx == nil {
		var err error
		if tx, err = beginTx(ctx, ex.db); err != nil {
			return 0, err
		}
		defer func() { _ = tx.Rollback() }()
	}
	ops, err := plan(tx)
	if err != nil {
		return 0, err
	}
	for _, o := range ops {
		fmt.Fprintln(out, o.desc)
	}
	var w *priceWriter
	for _, o := range ops {
		var err error
		switch {
		case o.price == nil:
			_, err = tx.ExecContext(ctx, o.sql, o.args...)
		case w == nil:
			if w, err = newPriceWriter(ctx, tx, ex.t); err == nil {
				err = o.price(w)
			}
		default:
			err = o.price(w)
		}
		if err != nil {
			return 0, fmt.Errorf("%s: %w", o.desc, err)
		}
	}
	if ex.dry != nil {
		return len(ops), nil
	}
	return len(ops), tx.Commit()
}

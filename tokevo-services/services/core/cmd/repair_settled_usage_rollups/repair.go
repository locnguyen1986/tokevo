package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"strings"
	"time"

	"tokevo/contract/dbutil"
)

type Options struct {
	Schema  string
	From    time.Time
	To      time.Time
	SetRole string
	Apply   bool
}

type Shortfall struct {
	Rollup       string
	BucketStart  time.Time
	UserID       string
	ProjectID    string
	Model        string
	Provider     string
	OrgID        int64
	TeamID       int64
	APIKeyID     string
	SettledRows  int64
	MissingCost  string
	MissingReqs  int64
	MissingTotal int64
}

type Report struct {
	Before    []Shortfall
	Repaired  int64
	Remaining []Shortfall
}

func (o Options) Validate() error {
	if !dbutil.PgIdentRE.MatchString(o.Schema) {
		return fmt.Errorf("invalid schema name %q (must match %s)", o.Schema, dbutil.PgIdentRE.String())
	}
	if o.SetRole != "" && !dbutil.PgIdentRE.MatchString(o.SetRole) {
		return fmt.Errorf("invalid role name %q (must match %s)", o.SetRole, dbutil.PgIdentRE.String())
	}
	if o.From.IsZero() {
		return fmt.Errorf("-from is required: the verbs take a half-open window [from, to)")
	}
	if !o.To.After(o.From) {
		return fmt.Errorf("-to (%s) must be after -from (%s)", o.To.Format(time.RFC3339), o.From.Format(time.RFC3339))
	}
	return nil
}

func Run(ctx context.Context, db *sql.DB, opts Options) (Report, error) {
	var out Report
	if err := opts.Validate(); err != nil {
		return out, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return out, fmt.Errorf("acquire connection: %w", err)
	}
	defer conn.Close()

	if opts.SetRole != "" {
		if _, err := conn.ExecContext(ctx, `SET ROLE `+quoteIdent(opts.SetRole)); err != nil {
			return out, fmt.Errorf("SET ROLE %s: %w", opts.SetRole, err)
		}
	}
	out.Before, err = listShortfall(ctx, conn, opts)
	if err != nil {
		return out, err
	}
	if !opts.Apply {
		return out, nil
	}
	if err := conn.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s.repair_settled_usage_rollups($1, $2)`, quoteIdent(opts.Schema)),
		opts.From, opts.To).Scan(&out.Repaired); err != nil {
		return out, fmt.Errorf("repair_settled_usage_rollups: %w", err)
	}
	out.Remaining, err = listShortfall(ctx, conn, opts)
	if err != nil {
		return out, err
	}
	return out, nil
}

func listShortfall(ctx context.Context, conn *sql.Conn, opts Options) ([]Shortfall, error) {
	rows, err := conn.QueryContext(ctx, fmt.Sprintf(`
SELECT rollup, bucket_start, user_id, project_id, model, provider, organization_id,
       team_id, api_key_id::text, settled_rows, missing_cost::text, missing_requests, missing_total
  FROM %s.settled_usage_rollup_shortfall($1, $2)
 ORDER BY rollup, bucket_start, user_id, project_id, model, provider, organization_id, team_id, api_key_id`,
		quoteIdent(opts.Schema)), opts.From, opts.To)
	if err != nil {
		return nil, fmt.Errorf("settled_usage_rollup_shortfall: %w", err)
	}
	defer rows.Close()
	var out []Shortfall
	for rows.Next() {
		var s Shortfall
		if err := rows.Scan(&s.Rollup, &s.BucketStart, &s.UserID, &s.ProjectID, &s.Model, &s.Provider,
			&s.OrgID, &s.TeamID, &s.APIKeyID, &s.SettledRows, &s.MissingCost, &s.MissingReqs,
			&s.MissingTotal); err != nil {
			return nil, fmt.Errorf("scan shortfall: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func Print(w io.Writer, opts Options, r Report) {
	mode := "DRY RUN (nothing written)"
	if opts.Apply {
		mode = "APPLIED"
	}
	fmt.Fprintf(w, "settled-usage rollup repair — %s — window [%s, %s) schema %s\n",
		mode, opts.From.Format(time.RFC3339), opts.To.Format(time.RFC3339), opts.Schema)
	printList(w, "shortfall before", r.Before)
	if opts.Apply {
		fmt.Fprintf(w, "repair_settled_usage_rollups touched %d bucket(s)\n", r.Repaired)
		printList(w, "shortfall remaining", r.Remaining)
		if len(r.Remaining) > 0 {
			fmt.Fprintln(w, "WARNING: a shortfall remains after the repair; the verb adds a positive delta "+
				"and a second pass should compute zero — read the rows above before running again")
		}
	}
}

func printList(w io.Writer, title string, list []Shortfall) {
	fmt.Fprintf(w, "%s: %d key group(s)\n", title, len(list))
	for _, s := range list {
		fmt.Fprintf(w, "  %-16s %s user=%s model=%s provider=%s org=%d team=%d key=%s "+
			"sealed_rows=%d missing_cost=%s missing_requests=%d missing_tokens=%d\n",
			s.Rollup, s.BucketStart.UTC().Format(time.RFC3339), s.UserID, s.Model, s.Provider,
			s.OrgID, s.TeamID, strings.TrimSpace(s.APIKeyID), s.SettledRows, s.MissingCost,
			s.MissingReqs, s.MissingTotal)
	}
}

func quoteIdent(name string) string { return `"` + name + `"` }

# tokevo-services/services/core/cmd/repair_settled_usage_rollups

## main.go

### `parseWindow`

parseWindow turns the two flags into a half-open window. An empty -to is "now", so the ordinary call is "everything since \<from>".

## repair.go

Package main is the operator's way to run the settled-usage repair verb.

Since the schema only a fold maintains token_usage_5min and token_usage_daily, and until the schema the settlement's own row never folded — so every database that settled a request before that schema change carries buckets short of their sealed source rows: charges the customer sees once, in the request list, and never in the Spend total. The schema ships two SQL verbs for that damage, settled_usage_rollup_shortfall(from, to) (read-only) and repair_settled_usage_rollups(from, to) (adds the shortfall back, idempotent), and the reconciler now reports the condition as a B2 inconsistency. This tool is how a human runs the verbs, because after the usage-maintenance boundary is installed the runtime cannot touch a bucket and neither verb is a route.

```text
go run ./cmd/repair_settled_usage_rollups \
    -dsn "postgres://..." -schema llm_api \
    -from 2026-01-01T00:00:00Z [-to 2026-03-01T00:00:00Z] \
    [-set-role tokevo_usage_maintenance] [-apply]
```

DRY RUN BY DEFAULT: without -apply it lists every shortfall in the window and writes nothing. With -apply it runs the repair, then re-reads the window and prints what remains, which must be nothing — the verb adds a positive delta and a second pass computes zero.

RUN IT AS THE MAINTENANCE OWNER once the boundary is installed. The repair verb is SECURITY INVOKER and revoked from PUBLIC, and after install_usage_maintenance_boundary the runtime role holds no rollup DML — so either connect as the owner, or connect as a role that is a MEMBER of it and pass -set-role, which issues SET ROLE before anything runs. Before the boundary the single deployment role can run it directly. See ee/docs/billing-activation-runbook.md §2.5.

### `Options`

Options is one run.

### `Shortfall`

Shortfall is one row of settled_usage_rollup_shortfall.

### `Report`

Report is what a run found and did.

### `Options.Validate`

Validate refuses a window or a schema the verbs would misread.

### `Run`

Run executes one pass on an open connection. Everything happens on ONE connection so a SET ROLE applies to the verbs that follow it.

- `` if _, err := conn.ExecContext(ctx, `SET ROLE `+quoteIdent(opts.SetRole)); err != nil { ``: SET ROLE is authorized against the session user's memberships, which is exactly the arrangement the runbook describes: a DBA role that is a member of the maintenance owner, becoming it for the duration of the repair.

### `Print`

Print renders a report for a human. Money is printed as the decimal string the database rendered, never as a float.

### `quoteIdent`

quoteIdent double-quotes an identifier that Options.Validate has already matched against dbutil.PgIdentRE, so the quoting is belt-and-braces rather than the defence: a name that could carry a quote never reaches it.

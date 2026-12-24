# ee/services/billing/migrations

## 000001_baseline.down.sql

Down migration for the billing baseline.

The runner is up-only (AGENTS.md R6); this file is the rehearsed rollback and is exercised by migrate_down_test.go. It drops every object the baseline creates. The schema and schema_migrations ledger are created by the runner before any file runs, so they are deliberately left in place.

## 000001_baseline.up.sql

Billing baseline (squashed from the former 23-file chain for the open-source release). Produces the schema the full chain produced: wallets, credit grants and allocations, the append-only ledger and its guards, deposits, disputes, freeze holds, refund orders, payment methods, auto top-up, provider customers and the delegation revocation list, plus the launch fee schedule. Generated from pg_dump of a fully migrated schema; the runner creates the schema and schema_migrations before this file runs and wraps it in one transaction.

- `SET LOCAL check_function_bodies = false;`: Functions are created before the tables they name (pg_dump order), so body validation is off for this transaction only.
- `DO $mig$`: fee_schedules_no_overlap needs btree_gist (GiST has no built-in text equality opclass). The extension is database-scoped and marked trusted from PostgreSQL 13, so it is installed once per database, preferably in public so it outlives any single billing schema, falling back to the billing schema when the role cannot create in public. Its actual schema is then discovered so the opclass is named where it lives. {{SCHEMA}} arrives from the runner already quoted and is spliced as a literal (quote_ident or %I would quote it twice).
- `INSERT INTO {{SCHEMA}}.fee_schedules (`: Seed data a fresh install needs: the launch fee schedule (plan D4).

## 000002_dispute_write_off.down.sql

- `SET LOCAL lock_timeout = '5s';`: Development only: production never relies on a down-migration.

## 000002_dispute_write_off.up.sql

- `SET LOCAL lock_timeout = '5s';`: 000002: the operator verb that decides who bears a chargeback's written-off credit (dispute_write_off) may write its audit row.

  Locks: swapping the check takes a brief exclusive lock on an operator table. The new list only adds a value, so every stored row passes and the check is added without reading them; VALIDATE then reads them under a lock that lets writes through. Rerunning the file is safe.

## migrations.go

### `FS`

FS contains tokevo-billing owned SQL migrations.

The Billing service points at the same physical Postgres instance as Core and Auth today, but these migrations only write to TOKEVO_BILLING_DB_SCHEMA. That keeps schema ownership clear and lets operators move the DSN to a physically separate database — which the money tables will eventually want — without changing application code.

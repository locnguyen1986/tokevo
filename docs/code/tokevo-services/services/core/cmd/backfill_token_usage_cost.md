# tokevo-services/services/core/cmd/backfill_token_usage_cost

## main.go

Package main is an offline backfill tool that recomputes estimated_cost_usd for proxy-source token_usage rows using the current (cache-aware) estimate. OTLP-sourced rows are left alone because their cost is the upstream provider's billed amount, which the in-process calculator can't reconstruct. Settled rows are left alone too: they record what a customer was charged, and the database refuses to change them.

Usage:

```text
go run ./cmd/backfill_token_usage_cost \
    -dsn "postgres://..."             \
    -schema "tokevo_core"            \
    -batch 5000 [-dry-run] [-since 2025-01-01]
```

The tool prices exactly like the running service: from the DB-backed catalog (provider_models.pricing JSONB, admin-edited), the source data_initializer.go registers at boot. There is no other price table; a model the catalog does not price is recomputed at the $3/$6 per 1M fallback, so check the catalog before running against a stale dump.

It is legacy-only: with PRICE_SOURCE=offerings it refuses to run (refuseUnlessLegacy), since provider_models.pricing is then only a projection of the sell prices, not the versions rows were charged at.

### `main`

- `src := pricing.NewDBSource(sqlProviderModelLookup{db: db, schema: *schema}, 0)`: Price from the same catalog data_initializer.go registers at boot. The 5-minute DBSource cache is irrelevant for a one-shot tool but harmless.

### `sqlProviderModelLookup`

sqlProviderModelLookup implements pricing.ProviderModelLookup over the raw \*sql.DB handle this offline tool already holds, so the DB-backed price source runs without the GORM service stack. Semantics mirror ProviderModelService.FindByModelKey: exact match on the trimmed public id; soft-deleted rows are left out here, and DBSource itself filters inactive rows and empty pricing.

### `runBackfill`

- `var maxID int64`: Snapshot the highest id once so we don't chase rows inserted while we run.
- `if lastID > afterID {`: Advance cursor using lastID (which tracks the highest scanned row, including unchanged ones) rather than max over batch, to avoid re-scanning unchanged tail rows.
- `if len(batch) == 0 {`: Advance afterID even when the batch was all-unchanged so we don't loop.

## price_source.go

### `priceSourceFromEnv`

priceSourceFromEnv is the deployment's PRICE_SOURCE as core reads it.

### `refuseUnlessLegacy`

refuseUnlessLegacy keeps this tool legacy-only: it prices rows from provider_models.pricing, which under PRICE_SOURCE=shadow is still what admission charges but under PRICE_SOURCE=offerings is only a compatibility projection of the sell prices, not the versions a row was charged at. Recomputing after the cutover would overwrite estimates with a price nobody charged, so it refuses; an unknown value runs as legacy, as core does.

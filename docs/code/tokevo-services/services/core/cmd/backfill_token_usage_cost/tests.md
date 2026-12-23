# tokevo-services/services/core/cmd/backfill_token_usage_cost: tests

## main_pg_test.go

### `TestBackfillSkipsSettledRowsAndDeletedModelsPostgres`

The two columns that decide what the backfill may touch: a settled row is sealed by the database, and a deleted model no longer has a price.

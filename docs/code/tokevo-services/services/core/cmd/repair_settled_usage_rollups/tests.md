# tokevo-services/services/core/cmd/repair_settled_usage_rollups: tests

## repair_test.go

### `TestRepairToolListsThenRepairsThenFindsNothing`

TestRepairToolListsThenRepairsThenFindsNothing drives the tool against a database whose settlement never reached the rollups — the damage this tool exists for — through the migration harness. Dry run names the two short buckets and writes nothing; apply repairs both and the re-read finds nothing; a second apply is a no-op.

- `` h.Exec(t, `ALTER TABLE token_usage DISABLE TRIGGER trg_token_usage_settled_rollup_fold`) ``: A sealed settlement row. The settlement fold normally writes both buckets itself, so the historical damage (a settlement whose charge never reached the aggregates) is recreated by switching that one trigger off for the insert.
- `h.ExecTx(t,`: The resolution and the sealed row go in ONE transaction, the way C2 commits them: the seal is refused without a resolution, and the resolution is refused without exactly one sealed row (AT-17, AT-30).

# tokevo-services/services/core/internal/infra/providerrekey

## rekey.go

Package providerrekey performs the offline, bounded legacy provider-key job. It never touches auth-owned keys, Claude Pool records or financial tables.

### `Run`

Run validates every selected record before committing any changes. Dry runs use a read-only transaction. An operator must rerun while writes are paused; a concurrent credential update causes the compare-and-swap to abort the batch.

- `defer func() { _ = tx.Rollback(context.Background()) }()`: a no-op once committed

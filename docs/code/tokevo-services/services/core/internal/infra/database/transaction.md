# tokevo-services/services/core/internal/infra/database/transaction

## database.go

### `Database.WithinTransaction`

WithinTransaction runs fn inside a single Postgres transaction. Repos reached via GetTx(ctx) automatically participate because the transaction handle is threaded via the context. If fn returns an error the tx is rolled back, otherwise it commits. Nested calls reuse the outer tx (gorm already supports SAVEPOINT-based nesting under the hood).

This is the preferred way to compose multi-write sequences that must stay atomic.

- `return fn(ctx)`: Already inside a transaction — reuse it. gorm.Transaction would open a savepoint, but for our use case (composing services that each may or may not be tx-aware) flat reuse is simpler and still rolls back atomically on error.

# tokevo-services/services/core/internal/infra/catalog

## audit_sink.go

### `AuditSink`

AuditSink writes catalog admin entries to the admin audit log. Like the logger it wraps, it is best-effort: a failed write is logged, never returned.

### `NewAuditSink`

NewAuditSink adapts the admin audit logger.

### `AuditSink.Log`

Log records the entry. The actor's email comes from the request context when it carries the authorized request.

## sync_tx.go

### `syncLockTimeout`

Lock budget of a catalog transaction it owns (inbox sync, catalog admin). The startup sync runs with no deadline of its own, so a write blocked behind an admin's lock must fail and roll back rather than hang boot's sync; an admin request blocked behind sync fails the same way.

### `SyncTx`

SyncTx runs one model's share of an inbox-mode provider sync in one database transaction.

### `NewSyncTx`

NewSyncTx wraps the transaction-aware database handle.

### `SyncTx.Do`

Do runs fn in one transaction. A transaction it starts is READ COMMITTED whatever the server's default, with a 5 s lock_timeout and a 30 s statement_timeout set locally. An outer transaction in ctx is reused only when it is READ COMMITTED (otherwise ErrCatalogTxIsolation, before fn runs); it keeps its owner's timeouts. A lock or statement timeout comes back wrapped in ErrCatalogBusy, after the rollback.

### `readCommitted`

readCommitted is the catalog transaction rule shared by SyncTx and UnitOfWork: it joins an outer READ COMMITTED transaction (another level is ErrCatalogTxIsolation, before fn runs), or starts a READ COMMITTED one with the lock budget above; a lock or statement timeout is ErrCatalogBusy.

### `busy`

busy wraps a lock_timeout (55P03) or statement_timeout (57014) failure in ErrCatalogBusy. A cancelled or expired ctx also surfaces as 57014; that is the caller giving up, not the budget, and is returned as it is.

## unit_of_work.go

Package catalog adapts infrastructure to the catalog admin ports.

### `UnitOfWork`

UnitOfWork runs a catalog admin write in one database transaction. The repositories act in it through the context, as every transaction-aware repository does.

### `NewUnitOfWork`

NewUnitOfWork wraps the transaction-aware database handle.

### `UnitOfWork.Do`

Do runs fn in one transaction, by the same rule as an inbox sync transaction (readCommitted): a transaction it starts is READ COMMITTED, which the price version writes and the re-reads under the model locks rely on, with a 5 s lock_timeout and a 30 s statement_timeout set locally. An outer transaction is reused only when it is READ COMMITTED; another level is an internal error, before fn runs. A write that ran out of its lock or statement budget comes back, after the rollback, as a conflict to retry (409), not a hang or a server error.

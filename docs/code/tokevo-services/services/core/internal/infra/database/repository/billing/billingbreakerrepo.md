# tokevo-services/services/core/internal/infra/database/repository/billing/billingbreakerrepo

## repository.go

Package billingbreakerrepo implements the ADR-0001 AZ-29 overage-breaker port for PostgreSQL.

### `PostgresRepository`

PostgresRepository is the durable breaker store.

### `NewPostgresRepository`

NewPostgresRepository binds the repository to the transaction-aware handle.

### `PostgresRepository.Trip`

Trip records an overage against a triple.

ONE STATEMENT, and that is not a micro-optimisation. Two settlements can exceed their ceilings on the same triple concurrently, and a read-then-write would have both read `overages = 3`, both write 4, and lose one — understating how bad a mispricing is, in the counter an operator uses to decide how urgent it is. The UPSERT makes the increment atomic and lets the database resolve the race, and the RETURNING clause hands back the row that actually resulted rather than the one the caller hoped for.

tripped_at is set only on INSERT. On conflict it is deliberately absent from the SET list: it is write-once (the schema's trigger enforces the same rule where a repair command cannot route around it), because the first overage is when the mispricing started and overwriting it destroys the only record of duration.

A previously CLEARED row is re-tripped by this statement, and that is right: a new overage after a review means the review's conclusion was wrong, or the mispricing came back. The clear provenance is dropped from the live columns (cleared_at/cleared_by return to NULL) because the row is tripped again, and the trigger's un-clear guard permits it here precisely because a NEW overage is the only lawful way to re-arm.

### `PostgresRepository.Get`

Get reads one key. A missing row is a normal answer.

### `PostgresRepository.ListTripped`

ListTripped returns the currently-tripped breakers, newest first.

### `PostgresRepository.Clear`

Clear records a human review.

The predicate includes `cleared_at IS NULL`, so clearing an already-cleared or never-tripped key reports false rather than pretending to have done something. An operator who cleared the wrong triple needs to be told.

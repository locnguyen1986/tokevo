# tokevo-services/services/core/internal/infra/database/repository/billing/billingsettlerepo

## breakerwork.go

The failed-interaction breaker work (AT-14 + AZ-29)

A provider interaction that failed AFTER doing work still cost the platform money, and if it alone exceeded the hold its own (route, provider, pricing_version) triple is mispriced. The trip is a core-owned safety control — a projection of `billing_attempt_providers` rather than a ledger entry — and it went through two wrong shapes before this one.

Attempting it INSIDE the settle transaction made the customer's authorization the retry lease for somebody else's route protection: while the breaker write kept failing the route kept serving anyway, so holding their credit bought no safety and could hold it indefinitely. Attempting it AFTER the commit was at-most-once — a crash between the two loses the trip with no log, because the crash comes first.

So the WORK commits with the settlement and the DOING of it is drained afterwards.

### `PostgresRepository.Enqueue`

Enqueue appends the owed trips in the caller's ambient transaction.

IT IS IDEMPOTENT ON (execution_id, child_seq), which is what makes a settlement safe to retry: one failed interaction owes one trip however many times the settlement is attempted, and a second Enqueue must not reset a backoff the drain has already advanced or resurrect a completed row.

### `PostgresRepository.ClaimPending`

ClaimPending returns due, undischarged work, oldest first.

It is a READ rather than a claim: two workers may see the same row, and Discharge decides which of them records the trip.

### `PostgresRepository.Discharge`

Discharge closes one row and runs trip in the same transaction. Closing it first takes the row lock, so a second worker waits and then finds nothing to do, and a failed trip leaves the row owed.

### `PostgresRepository.Defer`

Defer records a failure and backs the row off.

### `PostgresRepository.PendingCount`

PendingCount is the standing depth of owed trips.

EVERY ROW IS A ROUTE THAT MAY BE MISPRICED AND IS STILL SERVING, which is why it is a gauge rather than a log line: the per-row page fires when a trip fails, and the depth is what says whether the backlog is draining.

### `maxWorkReason`

maxWorkReason matches `billing_breaker_work.last_error`'s practical width. The reason is a diagnostic, and truncating it here is the right way round: a message too long for the column would roll back the settlement that recorded the work.

### `gormExprIncrement`

gormExprIncrement is `attempts + 1` as an expression, so two drains racing cannot lose a count by writing a value they each read.

## evidence.go

### `PostgresRepository.Remember`

- `req.Attempt = nil`: Do not archive a stale fence or mutable lifecycle state with the evidence.
- `` if err := r.conn(ctx).Raw(`INSERT INTO billing_settlement_evidence AS kept (execution_id,payload) ``: Only a provisional observation may be replaced; a final one stands.
- `return r.Recall(ctx, id)`: A competing insert may commit after our statement snapshot. A separate SELECT sees that winner while preserving first-observation semantics.

## repository.go

Package billingsettlerepo implements the ADR-0002 settlement ports for PostgreSQL: the AT-18 resolution, the AT-4 shadow observation, the audited operator repairs and the reconciliation cursor.

Every write joins the caller's ambient transaction. AT-17 makes the settlement ONE transaction, and a writer on its own connection would leave a settled attempt with no resolution after a rollback — or a resolution for a settlement that rolled back, which is a financial statement for a charge that never happened.

Resolutions (AT-18, AT-35, AT-38)

The reconciliation cursor and its reads

### `PostgresRepository`

PostgresRepository implements every settlement-side port.

One type for four ports rather than four types, because they share one handle and one transaction and are always wired together — and because the ports stay SEPARATE in the domain, which is where the separation earns its keep: the settler holds Observations without holding Outbox, so "a shadow attempt is never debited" is a property of what it can reach.

### `NewPostgresRepository`

NewPostgresRepository binds the repository to the transaction-aware handle.

### `PostgresRepository.Insert`

Insert writes the resolution in the caller's transaction.

A DUPLICATE ON execution_id IS ErrAlreadySettled. AT-35 makes uniqueness structural — "two resolutions for one attempt MUST be impossible, not merely unlikely" — and the primary key IS that enforcement, so a second insert is a writer that lost a race rather than a broken database. The settle transaction answers it by aborting and reading back the winner's resolution (AT-38).

### `PostgresRepository.Get`

Get returns the stored resolution, or (nil, nil) when there is none.

- `return nil, nil`: An unsettled attempt has no resolution. That is a legitimate answer, so it is not an error — the caller distinguishes it (the reconciler reports an absent one on a SETTLED attempt as AT-I3).

### `PostgresRepository.Record`

Record writes the shadow counterfactual.

ON CONFLICT DO NOTHING and no error on a duplicate, which is the opposite of the resolution's behaviour and for a reason: the observation is EVIDENCE rather than a financial statement, its uniqueness is a convenience rather than an invariant anybody reasons from, and a redelivered shadow settlement should be a no-op rather than a failure that leaves a SETTLED shadow attempt looking unresolved.

### `PostgresRepository.Audit`

Audit appends the operator's record in the caller's transaction.

It is append-only in the database (the schema's trigger), so there is no Update and no Delete here: a repair log an operator can edit is not a log.

- `` before = []byte(`{}`) ``: The column is NOT NULL and jsonb, so an empty snapshot has to be a well-formed empty object rather than nothing. An absent snapshot is also worth being able to tell from an empty one, which is why the caller always marshals something.

### `PostgresRepository.Watermark`

Watermark reads the forward cursor.

- `return time.Time{}, nil, nil`: The migration seeds the singleton, so an absent row means somebody deleted it. Starting from the beginning of time is the safe answer: the pass is larger than it needed to be, and nothing is skipped.

### `PostgresRepository.AdvanceWatermark`

AdvanceWatermark moves the cursor and records what the pass saw.

THE UPDATE IS CONDITIONAL ON NOT MOVING BACKWARDS. Two replicas can run a pass concurrently, and the slower one would otherwise rewind the cursor to where its own batch ended — which does not merely re-check rows (harmless) but can then skip FORWARD past a row the faster pass had already flagged, because the flag lives in the cursor's position rather than on the row.

- `res := r.conn(ctx).`: The counters are recorded unconditionally — they describe THIS pass — while the cursor only moves forward.

### `PostgresRepository.HistoricalPage`

HistoricalPage claims the singleton cursor with SKIP LOCKED. The row lock, page read, callback and cursor write share a transaction, so another replica cannot scan this page and a failed pass cannot advance the cursor.

- `return nil`: Another replica or the forward pass owns the cursor.

### `PostgresRepository.SettledSince`

SettledSince returns settled attempts forward from the watermark, joined to everything core can check them against.

ONE QUERY WITH FOUR LEFT JOINS, and the joins are LEFT because the ABSENCES are what the checks are about: a settled attempt with no resolution (AT-I3), a billable resolution with no envelope (AT-I11), a shadow settlement with no observation (AT-4), a settlement with no usage row (EX-3). An inner join would make every one of those disappear from the result set — the reconciler would go green precisely on the rows it exists to find.

The token_usage count is a correlated subquery rather than a fifth join, because the check is on the COUNT (both zero and two are violations, and they are different ones) and a join would multiply the outer row instead.

The cursor is the PAIR (state_changed_at, execution_id): two attempts can settle in the same microsecond, and a timestamp-only cursor would either re-check one forever or skip one silently.

- `EnvelopeChargeEventID    *string`: Read out of the stored PAYLOAD, not off the row's scalar index columns — see billingsettle.SettledRow for why comparing the index against itself would report green while the wire message moved money somewhere else.

### `PostgresRepository.UndeliveredEnvelopeCount`

UndeliveredEnvelopeCount and DeadLetteredCount are the outstanding-money figures for the report. They are separate because the remedies differ: the first drains on its own, the second needs a human.

### `PostgresRepository.DeadLetteredCount`

DeadLetteredCount is the standing DLQ depth.

### `stringOrEmpty`

stringOrEmpty reads a nullable text column. Absent is the empty string, which the checks treat as "no opinion" rather than as a mismatch: a shadow settlement has no envelope at all, and comparing its absent fields would flag the correct state.

### `canonicalOrEmpty`

canonicalOrEmpty renders an amount the way the protocol compares it.

The two sides come from different places — `numeric(24,12)::text` from the resolution and a decimal STRING out of the stored envelope json — and Postgres renders numeric(24,12) with all twelve digits, which is exactly what billingsettle.Canonical produces. So they are directly comparable, and a difference is a real one rather than a rendering artefact. An absent value stays empty and is not compared.

### `intOrZero`

intOrZero reads a nullable integer column. Absent is zero, which for the envelope version is itself a violation the checker reports — a stored payload with no `v` is one no build can safely deliver.

### `idOrEmpty`

idOrEmpty renders a nullable uuid column. Absent is the empty string, which the checks report as a missing required field rather than silently skipping.

### `parseEnvelopeEpoch`

parseEnvelopeEpoch reads the payload's instant, answering nil for anything it cannot read.

It is Go rather than a SQL cast because a malformed value has to become a FINDING about one row instead of an error that aborts the batch — one corrupted envelope must not blind reconciliation for every row behind it. The raw text travels alongside so the finding can quote what the payload actually said.

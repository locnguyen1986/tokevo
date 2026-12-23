# ee/services/billing/internal/app/ledgerjobs

## ledgerjobs.go

Package ledgerjobs runs the background work that concerns wallets rather than payments: writing off credit whose term has elapsed, and re-deriving each wallet's invariants from its rows. It runs whether or not a payment provider is configured, because credit lapses either way.

### `expiryLimit`

expiryLimit and reconcileLimit bound one pass, so a backlog drains over several passes instead of holding a lease for as long as it takes.

### `Store`

Store is what the jobs need from the ledger. Every write goes through the typed ExpireGrant operation.

### `Leaser`

Leaser is the ShedLock surface: one replica runs a pass at a time.

### `Runner`

Runner holds the two jobs.

### `Runner.writeOff`

writeOff is TOKEVO_BILLING_CREDIT_EXPIRY_WRITEOFF. Off, the expiry job only publishes how much credit has lapsed.

### `Runner.reconcileAfter`

reconcileAfter is where the next reconcile pass resumes. It is in memory: a restart starts the rotation again, which costs only repeated reads.

### `New`

New builds the runner.

### `Runner.Start`

Start launches one goroutine per job and returns. They stop when ctx is done.

### `Runner.runCycle`

runCycle runs one pass under the job's lease. A panic is contained to the pass: these goroutines share a process with every payment job.

- `atMostFor := interval * 2`: The pass ends before its lease does, so two replicas never overlap.

### `Runner.expireOnce`

expireOnce writes off lapsed lots when the operator asked for it, then publishes what is still lapsed and on the books.

### `Runner.writeOffLapsed`

- `r.metrics.expiries.WithLabelValues("deferred").Inc()`: A hold, a refund or a freeze arrived after the list was read. Nothing was written, so a later pass picks the lot up again.

### `deferred`

deferred reports whether ExpireGrant refused a lot because of its state right now, having written nothing. Any other refusal is a fault to report.

### `Runner.reconcileOnce`

reconcileOnce re-derives the invariants of the next page of wallets. It only reads: a divergence is reported for a person, never repaired here.

# tokevo-services/services/core/internal/infra/database/repository/limits/trafficlimitrepo: tests

## hotpath_bench_test.go

The capacity transaction's cost on the hot path.

Both run against a real Postgres (TOKEVO_CORE_TEST_DB_DSN) and skip without one:

```text
TOKEVO_CORE_TEST_DB_DSN=postgres://... go test -run TestAcquireStatementCount -v ./internal/infra/database/repository/limits/trafficlimitrepo/
TOKEVO_CORE_TEST_DB_DSN=postgres://... go test -run '^$' -bench BenchmarkAcquireRelease ./internal/infra/database/repository/limits/trafficlimitrepo/
```

The benchmark runs the pre-B13 statement-per-bucket Acquire (legacy) and the set-based one side by side, and reports p50/p95 per acquire as custom metrics, with several goroutines sharing the organization bucket so the advisory lock is actually contended (which is where fewer round trips under the lock pay).

### `statementCounter`

statementCounter is a gorm logger that counts every statement gorm runs. BEGIN and COMMIT are not traced by gorm, so callers add them.

### `TestAcquireStatementCount`

TestAcquireStatementCount pins how many statements one admission costs. The number is the whole point of B13, so a regression shows up as a test failure rather than as a slower p95 nobody measures.

### `BenchmarkAcquireRelease`

- `buckets := hotPathBuckets(n, fmt.Sprintf("w%d", w))`: Every worker shares the organization bucket (index 0), so its advisory lock is contended; the rest are its own.

### `maxAcquireStatements`

maxAcquireStatements is the ceiling TestAcquireStatementCount enforces.

## repository_test.go

### `TestSwitchesSuppressTheRefusalButNotTheAccounting`

TestSwitchesSuppressTheRefusalButNotTheAccounting is the test that matters for the kill switches: an operator throws one mid-incident and needs traffic to flow, but the counters must keep telling the truth so that turning it back on resumes against real state rather than a blind spot.

- `err = repo.Acquire(ctx, uuid.NewString(), []trafficlimit.Bucket{{Key: key}}, 0, time.Minute)`: The cooldown row is untouched, so flipping the switch back refuses again immediately — no window where the parked scope is forgotten.
- `var active int64`: The lease was still recorded. If it were not, the limit would look satisfiable the moment the switch went back on.
- `bucket := trafficlimit.Bucket{`: The likeliest real mistake: reaching for the cooldown switch during a 429 storm and accidentally lifting our own limits too.

## setbased_equivalence_test.go

The set-based Acquire against the statement-per-bucket one it replaced. Both run the same randomized sequence of admissions, releases, cooldowns and lease expiries, each on its own schema, and every step must give the same answer (admitted, or the same refusal code) and leave the same leases and windows behind.

### `legacyAcquire`

legacyAcquire is the pre-B13 Acquire, verbatim but for its name: six statements per bucket under the sorted advisory locks.

- `if !b.Enforcement.DisableCooldown && state.Cooldown > 0 {`: The three switches suppress the REFUSAL only. Every counter above was still read and every write below still happens, so a scope admitted while a switch is off is fully accounted for and turning the switch back on takes effect against real current state.
- `` if err := tx.Exec(`DELETE FROM inference_capacity_leases WHERE scope_key=? AND expires_at<=clock_timestamp(... ``: Prune only the scopes we hold, avoiding a global cleanup lock on every call.

### `awayFromMinuteBoundary`

awayFromMinuteBoundary waits out the end of the database's current minute when less than a second of it is left. RPM and TPM windows are keyed on date_trunc('minute', now()), and each step runs the legacy acquire and then the set-based one: a minute ending between the two puts them in different windows, so one refuses what the other admits with no bug in either. Both schemas share one server clock, so starting the pair clear of the boundary keeps them in the same window.

### `awayFromCooldownEnd`

awayFromCooldownEnd waits out cooldowns about to end. The two schemas get theirs a moment apart and are asked a moment apart, so one that ends between the two acquires refuses in one and admits in the other with no bug in either.

### `TestSetBasedAcquireMatchesTheStatementPerBucketOne`

- `case op == 8:`: cooldown one scope, now and then
- `default:`: a crashed replica: expire one held lease in both

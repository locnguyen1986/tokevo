# tokevo-services/services/core/internal/domain/billing/billingbreaker: tests

## breaker_test.go

### `fakeStore`

fakeStore is an in-memory Repository with the same semantics the Postgres one implements: idempotent on the KEY, write-once tripped_at, accumulating counters.

### `fakeStore.Trip`

- `st.LastOverageAt = at`: tripped_at is NOT moved. A later overage on the same mispricing must not destroy the record of when it started.

### `mustTripped`

mustTripped asserts the breaker could answer, and returns the answer.

Tripped returns (bool, error) because "not tripped" and "I could not find out" are different answers and only the first may admit. These tests are about the first; the UNKNOWN case has its own test, which asserts the error rather than going through here.

### `newBreaker`

- `return billingbreaker.New(store, clock, time.Nanosecond, zerolog.New(io.Discard))`: A zero TTL means "use the default"; these tests want no caching at all so each assertion reads the store, so the clock is advanced past the TTL where that matters and a 1ns TTL is used here.

### `TestBreaker_FirstOverageTripsAndSubsequentAdmissionsAreRefused`

TestBreaker_FirstOverageTripsAndSubsequentAdmissionsAreRefused is AZ-29 read literally: the FIRST overage on a triple invalidates that pricing version.

- `other := key()`: A DIFFERENT pricing version on the same route and provider is NOT tripped. That is the whole point of content-addressing the version: correcting the mispriced row produces a new triple, and fixing the price IS the review.
- `otherProvider := key()`: A different provider serving the same route is not tripped either: taking both offline because one was mispriced removes capacity for no reason.

### `TestBreaker_TrippedAtIsWriteOnce`

TestBreaker_TrippedAtIsWriteOnce. "When did this start" is the first question an investigation asks, and an overwritten answer destroys it.

### `TestBreaker_RefusesToTripOnANonPositiveExcess`

TestBreaker_RefusesToTripOnANonPositiveExcess is AZ-28j. The breaker is keyed on a GENUINE ceiling overage; a malformed record that stayed under its ceiling must trip nothing, because taking a route offline over a formatting error is a self-inflicted outage with no pricing defect behind it.

### `TestBreaker_RefusesAPartialKey`

TestBreaker_RefusesAPartialKey. A key missing a component is not a wildcard: one reading trips capacity that was never mispriced, the other trips nothing while looking like it worked.

- `_, err = b.Tripped(ctx, k)`: Tripped ERRORS on a partial key rather than answering false. A caller bug is not an absence of state, and answering "not tripped" would make the check silently pass forever for whoever built the bad key.

### `TestBreaker_ClearRequiresAnActorAndKeepsTheRow`

TestBreaker_ClearRequiresAnActorAndKeepsTheRow. AZ-29's "until reviewed" is a statement about a person, and the row is the only durable evidence that a platform loss had a cause.

- `cleared, err = b.Clear(ctx, key(), "ops@example.com")`: Clearing again reports false rather than pretending: an operator who cleared the wrong triple needs to be told.
- `now = now.Add(time.Millisecond)`: A NEW overage re-trips it, which is the only lawful way to re-arm.

### `TestBreaker_AbsenceAdmitsButUnknownFailsClosed`

TestBreaker_AbsenceAdmitsButUNKNOWNFailsClosed is the distinction that is easy to get wrong, and the two halves need opposite answers.

AN UNCONFIGURED STORE ADMITS. With no store, no triple has ever been tripped, so there is nothing to fail closed about — and answering "tripped" would refuse every ENFORCED admission in a deployment that simply has not enabled the feature, an outage to protect against a mispricing nobody has observed.

AN UNREADABLE STORE FAILS CLOSED. Here the state is UNKNOWN, and AZ-29's "subsequent ENFORCED admissions MUST fail closed until reviewed" cannot be honoured by a reader that treats "I don't know" as "no". It is also the same answer every other unknown in this PR gives: an unresolvable activation state, an unusable status lease and an uncheckable grant all refuse.

The TRIP fails closed in both cases: AZ-29a makes it a returned obligation, and a trip with nowhere to record it must be reported rather than swallowed.

### `TestBreaker_CachesTheAnswer`

TestBreaker_CachesTheAnswer keeps the hot-path read off the database. The asymmetry is deliberate: a stale NOT-TRIPPED answer costs a few more requests through a mispriced route (each bounded by its own ceiling), while a per-request query is on the p99 budget of every admission.

- `now = now.Add(2 * time.Minute)`: Past the TTL the answer is re-read.
- `_, err := b.Trip(ctx, key(), decimal.RequireFromString("1"), "overage")`: A trip refreshes the cache immediately rather than waiting out the TTL: the process that recorded the overage must not keep admitting against it.

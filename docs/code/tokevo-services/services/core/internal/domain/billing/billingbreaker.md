# tokevo-services/services/core/internal/domain/billing/billingbreaker

## breaker.go

Package billingbreaker is the automated overage circuit breaker of ADR-0001 §8 (AZ-29).

WHAT IT IS FOR. A credit authorization bounds one request's exposure. It does not bound a MISPRICED ROUTE: if a (route, provider, pricing_version) triple under-prices what the provider charges, then every request through it settles above its ceiling, AT-28d caps the customer debit at the ceiling, and the difference becomes platform loss — silently, request after request, for as long as nobody looks at a dashboard. The breaker is what turns that from an unbounded bleed into a bounded one: the FIRST genuine overage on a triple invalidates that pricing version, and subsequent ENFORCED admissions on it fail closed until a human has looked.

THREE PROPERTIES THAT ARE NOT NEGOTIABLE, each of which is a defect if dropped:

1. THE TRIP IS DURABLE. AZ-29 says subsequent admissions fail closed "until reviewed". An in-memory breaker un-trips on the next deploy, and a deploy is exactly what an operator does while investigating — so the mechanism would reliably disarm itself at the worst moment. Hence a table.
2. THE TRIP IS KEYED ON A REAL OVERAGE AND NOTHING ELSE (AZ-28j). The obligation arrives from billingcontract.SettlementObligations.TripOverageBreaker, which is set only when rated_actual > authorized_amount. A malformed or misclassified settlement that stayed under its ceiling must trip nothing: taking a route offline over a formatting error is a self-inflicted outage with no pricing defect behind it.
3. THE ADMISSION CHECK IS ON THE TRIPPED TRIPLE ONLY. A trip is not an org suspension and not a provider outage. It invalidates one pricing version of one producer on one provider, so an org can keep serving through a correctly-priced route, and correcting the catalog produces a new pricing_version (billingceiling content-addresses it) which is not tripped — fixing the price IS the review AZ-29 asks for, and the tripped row stays as the audit record.

It is a domain package: ports here, Postgres in infra (R1).

### `Key`

Key is the AZ-29 triple. All three parts are required: a key missing any of them would trip more than the defect it describes.

### `Key.Producer`

Producer is the route classification's stable producer key rather than a path, for the same reason the attempt row carries it: a route rename must not re-arm a tripped breaker.

### `Key.Provider`

Provider is the provider whose price was wrong. It is part of the key because two providers serving the same model are two different prices, and taking both offline because one was mispriced removes capacity for no reason.

### `Key.PricingVersion`

PricingVersion is the catalog version the ceiling was computed at.

### `Key.Valid`

Valid reports whether the key names all three parts.

### `ErrIncompleteKey`

ErrIncompleteKey means a caller tried to trip or query a partial key.

It is an error rather than a lenient wildcard because both lenient readings are wrong: treating a missing provider as "all providers" trips capacity that was never mispriced, and treating it as "no providers" makes the trip a no-op that looks like it worked.

### `State`

State is one breaker row.

### `State.TrippedAt`

TrippedAt is when the first overage on this triple landed. It is WRITE-ONCE: a later overage bumps Overages and LastOverageAt but never moves TrippedAt, because "when did this start" is the question an investigation asks first.

### `State.Overages`

Overages counts the genuine ceiling overages recorded against the triple.

### `State.LastOverageAt`

LastOverageAt is the most recent one.

### `State.ExcessTotal`

ExcessTotal is the running sum of (rated_actual - authorized_amount) over the recorded overages: the platform loss this mispricing has already caused.

It is a sum of REALIZED excesses, never of exposure bounds. Adding a ceiling here would overstate the loss for an outcome nobody has evidence for, which must not happen.

### `State.Reason`

Reason is the first overage's description, kept verbatim.

### `State.ClearedAt`

ClearedAt and ClearedBy record a human review. A cleared row stays in the table: it is the audit trail, and deleting it would lose the fact that the triple was ever wrong.

### `State.Tripped`

Tripped reports whether this state currently refuses admissions.

### `Repository`

Repository is the durable store. Implemented in infra over Postgres (R1).

### `Repository.Trip`

Trip records an overage. It is idempotent on the KEY, not on the call: the first call inserts, later calls increment the counters and add to the excess total without moving TrippedAt.

It returns the resulting state so the caller can log the trip that actually happened rather than the one it asked for — the difference matters when two settlements race.

### `Repository.Get`

Get reads one key. A missing row is (State{}, false, nil): never tripped is a normal answer, not an error.

### `Repository.ListTripped`

ListTripped returns every currently-tripped breaker, newest first, for the ops surface.

### `Repository.Clear`

Clear records a human review. Clearing a key that is not tripped is a no-op that reports false, so an operator clearing the wrong triple is told so.

### `Breaker`

Breaker is the admission-facing service: a durable store plus a short read cache, because the check is on the hot path of every ENFORCED admission.

### `DefaultCacheTTL`

DefaultCacheTTL bounds how long a tripped-or-not answer is reused.

It is short, and the asymmetry is deliberate: the cost of a stale NOT-TRIPPED answer is a few more requests through a mispriced route (bounded by their own ceilings), while the cost of a per-request database read is on the p99 budget of every admission. Five seconds keeps the read off the hot path without letting a trip take visibly long to bite.

### `New`

New builds the breaker. A nil repository yields a breaker that refuses to trip and reports nothing tripped — see Tripped for why that is the right degradation.

### `Breaker.Trip`

Trip discharges the AZ-29a obligation.

It is a METHOD THAT RETURNS AN ERROR, and the caller must handle it, because AZ-29a is explicit that the trip is a returned obligation rather than a predicate somebody may consult: a dropped trip leaves a mispriced route bleeding, and a silent failure here is indistinguishable from a route that was never mispriced.

`excess` is the REALIZED excess (rated_actual - authorized_amount) and must be positive. A non-positive excess is refused rather than recorded as zero: AZ-28j keys the breaker on a genuine overage, so a call with nothing over the ceiling is a caller bug, and accepting it would let a formatting error take a route offline.

### `TripEvent`

TripEvent is the stable log event name an alert rule keys on.

### `Breaker.Tripped`

Tripped reports whether admissions on this key must fail closed.

IT RETURNS AN ERROR, and the error is the whole point of the second return value: "this triple is not tripped" and "I could not find out whether this triple is tripped" are different answers, and only the first one may admit.

An earlier version collapsed them and answered false for both, on the argument that the breaker bounds platform loss rather than protecting a customer, so a table read failure should not become a full stop. The review that rejected that was right, and for a reason that generalises: EVERY OTHER UNKNOWN IN THIS PR FAILS CLOSED. An unresolvable activation state is 503, an unusable status lease is 503, a grant core cannot check is 503 — because the thing being protected is a money decision and an unverified one must not be made. A breaker whose state is unknown is the same shape of unknown, and AZ-29's "subsequent ENFORCED admissions MUST fail closed until reviewed" cannot be honoured by a reader that treats "I don't know" as "no".

The UNCONFIGURED case is genuinely different and still answers (false, nil): if no store exists, no triple has ever been tripped, so there is nothing to fail closed about. Answering error there would refuse every ENFORCED admission in a deployment that simply has not enabled the feature — an outage to protect against a mispricing nobody has observed. The fail-closed direction that matters for an unconfigured store is the TRIP, and Trip refuses rather than silently succeeding when there is nowhere to record the obligation (AZ-29a).

- `return false, fmt.Errorf("%w: got %s", ErrIncompleteKey, k)`: A partial key is a caller bug, not an absence of state. Reporting "not tripped" would make the check silently pass forever for whoever built it.

### `Breaker.Clear`

Clear records a human review.

- `return false, fmt.Errorf("billingbreaker: clearing a tripped breaker requires an actor; " +`: AZ-29's "until reviewed" is a statement about a person. An unattributed clear is a re-arm nobody owns.

### `Breaker.ListTripped`

ListTripped is the ops surface: what is currently refusing admissions.

### `Breaker.Invalidate`

Invalidate drops the read cache. Used by the ops clear path in another replica and by tests; a per-replica cache means a clear elsewhere is visible within DefaultCacheTTL anyway.

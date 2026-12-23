# tokevo-services/services/core/internal/domain/billing/billingcharge

## dispatcher.go

### `Resolver`

Resolver delivers one envelope to billing.

IT RETURNS NIL ONLY ON A BILLING 2xx. Anything else — a 4xx refusal, a 5xx, a timeout — is an error, and the distinction matters more here than on the lifecycle outbox. ADR-0001 makes every 4xx a statement ABOUT THE MESSAGE (`fenced_out`, `authorization_semantics_conflict`, `unknown_authorization`), and a dispatcher that treated one as delivery would mark a resolution delivered that billing explicitly did not apply — leaving a hold standing or a charge untaken with a row that says otherwise.

### `PermanentRefusal`

PermanentRefusal marks a peer answer that will never succeed however many times it is re-sent.

It exists because retrying one is worse than useless: a `noncanonical_payload` or a `capture_conflict` is a statement about the stored envelope, and the envelope is immutable (AT-19a), so every retry produces the identical refusal forever. Those rows go straight to the dead-letter queue where a human sees them, instead of consuming the backoff schedule and hiding behind a lag metric that only counts age.

A transport failure or a 5xx is emphatically NOT permanent — that is the case retries exist for — so the transport marks only the codes it can prove are terminal, and everything unrecognised keeps retrying.

### `DeliveryGate`

DeliveryGate reports whether this deployment can reach the billing peer at all.

IT IS "IS THERE A PEER", NOT "IS BILLING SWITCHED ON", and an earlier version had it the other way round — gated on the activation ceiling, the same predicate the lifecycle outbox uses. The argument was that a DISABLED deployment never obtains an authorization, so a backlog it cannot deliver is harmless.

THAT ARGUMENT IS FALSE ACROSS A MODE CHANGE, which is the case that matters. An operator rolling billing back to DISABLED during an incident, or reverting a config, does so with authorizations already outstanding — and every one of them is a customer's credit reserved on the billing side waiting for the CAPTURE or RELEASE this outbox holds. Gating their delivery on the current mode strands all of them for as long as the rollback lasts, which is precisely when nobody is watching the billing dashboards.

So the gate asks the only question whose answer makes delivery impossible rather than merely unfashionable: is a peer configured. A deployment with no billing URL has nothing to send to; one that has a URL delivers what it already owes, whatever its activation ceiling now says.

### `Repository`

Repository is the durable store. Infra implements it over Postgres (R1).

### `Repository.Append`

Append writes one envelope, in the caller's ambient transaction.

### `Repository.ClaimBatch`

ClaimBatch atomically claims up to `limit` due rows for `owner` until `until`, and returns them.

It is a CLAIM rather than a query, for the reason the deposit inbox states: `FOR UPDATE SKIP LOCKED` alone serialises one PASS, and the pass ends when the transaction commits — so two replicas whose passes do not overlap will both pick up the same row and both send it. The claim is what makes the exclusion outlive the transaction, and it EXPIRES so a worker that dies mid-send does not park the row forever.

The claim is not the delivery guarantee. Exactly-once is billing's, from the idempotency of the resolution operation on charge_event_id; the claim only stops two workers doing the same work at the same time.

### `Repository.MarkDelivered`

MarkDelivered is FENCED on the claim generation the caller holds. A worker whose lease expired and was re-claimed by another matches zero rows and MUST NOT retry: its send may have been the losing duplicate, and marking the row delivered would tell the reconciler a message landed that this worker cannot prove landed.

### `Repository.RecordFailure`

RecordFailure advances the backoff and stores the reason, fenced the same way. It releases the claim so the next pass can pick the row up.

### `Repository.DeadLetter`

DeadLetter parks the row, fenced the same way.

### `Repository.Get`

Get reads one row, for the operator verbs and the reconciler.

### `Repository.Requeue`

Requeue moves a dead-lettered row back into the queue. It is the audited redrive, and the audit is written by the caller in the SAME transaction — see Ops.Redrive.

### `Repository.PendingCount`

PendingCount and OldestPendingAge feed the lag SLO. Two numbers rather than one because they answer different questions: a backlog of 10 000 young rows is a throughput problem, and a backlog of one row three hours old is a stuck resolution, and an alert that can only see the first will not fire on the second.

### `DispatcherConfig`

DispatcherConfig holds the drain knobs.

### `DispatcherConfig.ClaimLease`

ClaimLease is how long a claim is exclusive. It MUST comfortably exceed the resolve call's own timeout, or a worker's claim expires while its request is still in flight and a second worker sends the same envelope — harmless for correctness (billing is idempotent on charge_event_id) and pure waste.

### `DispatcherConfig.MaxAttempts`

MaxAttempts bounds the retry schedule before a row is dead-lettered. Zero disables the DLQ, which is NOT the safe default: a resolution that can never be delivered would then retry forever behind a lag metric, which is the "alert nobody looks at" failure in slow motion.

### `Dispatcher`

Dispatcher drains the charge outbox.

### `Clock`

Clock is injectable so the backoff and claim-expiry tests need no sleeping.

### `NewDispatcher`

NewDispatcher wires the drain loop.

### `UnknownCount`

"unknown" is a value here, and it is NOT zero

THE FIGURES BELOW ARE PUBLISHED ON GAUGES AN ALERT READS AS "MONEY IS OUTSTANDING", and an earlier version of observe() left them at their zero value when the query behind them failed. So one transient database error silently RESOLVED every one of those alerts: a deployment holding a thousand undelivered resolutions reported a pending count of nothing, an oldest age of nothing and a dead-letter depth of nothing, which is indistinguishable from a system that has finished all its work. It is the worst available failure mode for a money gauge — the alarm goes quiet at exactly the moment nobody can read the queue.

The fix is to make unknown UNREPRESENTABLE AS ZERO by giving it its own value. All three figures are counts or ages, so they are non-negative by construction, and a NEGATIVE reading cannot be confused with any real one.

The -1 sentinel rather than a per-figure `ok` flag, and the choice is not arbitrary: this codebase already publishes exactly this convention on `tokevo_billing_reconcile_inconsistent` ("-1 until the first pass runs, so 'never ran' is distinguishable from 'found nothing'"), and skipping the Set instead would leave the gauge holding its last HEALTHY value with nothing anywhere saying it is stale — so "the backlog is genuinely empty" and "nobody could read the backlog for the last hour" would again look identical on the dashboard. A sentinel is scrapable; a skipped write is not.

The alert contract that follows from it is `< 0 for 5m` on each series, and it is written down in ee/docs/billing-settlement-observability.md §1.1.

UnknownCount is a count whose query failed.

### `UnknownAge`

UnknownAge is an age whose query failed. It is a whole negative second rather than -1ns so the value an operator sees on the seconds-denominated gauge is exactly -1 and not -0.000000001.

### `BacklogUnreadableEvent`

BacklogUnreadableEvent is the stable log event name for a backlog figure that could not be read.

Every failed figure gets one — an earlier version logged only PendingCount, so a failure of the age or dead-letter query published a sentinel with no explanation anywhere. Alert by RATE on this event, not by finding it in a table scan.

### `DispatchResult`

DispatchResult reports one pass.

### `DispatchResult.Skipped`

Skipped is true when the gate refused, distinguished from "nothing to do" so a stuck deployment can be told from an idle one.

### `DispatchResult.Pending`

Pending, OldestPending and DLQDepth feed the lag SLO. Each is UnknownCount / UnknownAge when the query behind it failed — see the note above; a caller publishing them MUST pass the sentinel through rather than clamp it to zero.

### `unknownBacklog`

unknownBacklog is the starting value of every pass's figures.

It starts at "unknown" rather than at zero so that EVERY path out of DispatchPending which did not actually read the backlog reports unknown — the inert-dispatcher guard included, which previously returned a zero-valued result a caller would happily publish as an empty queue.

### `Dispatcher.DispatchPending`

DispatchPending drains one batch.

PER-ROW FAILURES DO NOT ABORT THE PASS. One subject's resolution failing must not stop every other subject's from being delivered, and the failure is durable on the row (attempts, next_attempt_at, last_error) rather than held in this worker's memory where a restart loses it.

- `out.Skipped = true`: NO PEER. The envelopes stay, and the backlog is still MEASURED — an earlier version returned here before observe(), so a deployment holding undeliverable money messages reported a pending count of zero and an oldest-age of zero. The one state that most needs an alarm looked identical to an idle system.
- `return out, fmt.Errorf("billingcharge: claim a dispatch batch: %w", err)`: The figures stay UNKNOWN on this path: nothing read the backlog, and a claim that failed is precisely when the queue is most likely to be growing.

### `Dispatcher.deliverOne`

deliverOne sends one envelope and records what happened, fenced on the claim generation this worker holds.

- `if err := row.Validate(); err != nil {`: VALIDATE BEFORE SENDING. A malformed envelope is not a transport problem and retrying it is not a recovery: the row is immutable, so every retry produces the identical refusal. It goes straight to the DLQ with the reason attached.
- `sendErr := d.resolver.Resolve(ctx, row.Envelope)`: The send runs on a context derived from the caller's, so a shutdown cancels it — but the CLAIM outlives the process either way, which is why the claim has an expiry rather than a release-on-defer.
- `d.log.Warn().Str("execution_id", row.ExecutionID.String()).`: FENCED OUT. Another worker re-claimed this row while the send was in flight, so this worker cannot prove its own send is the one that landed. Recording nothing is correct: the claim holder will send again and billing will answer with the stored result.

### `Dispatcher.park`

park dead-letters a row and pages once.

- `d.log.Error().`: ERROR LEVEL AND ONCE. Parking is a state, not a refusal in a loop: the page fires on ENTRY rather than on every pass, because an alert that repeats forever about a condition only a human can change is an alert that gets filtered. The standing depth is reported by the lag SLO instead.

### `DeadLetterEvent`

DeadLetterEvent is the stable log event name an alert rule keys on.

### `LagEvent`

LagEvent is the periodic backlog report.

### `Dispatcher.observe`

observe fills the SLO figures. A failure to read them must not turn a successful drain into a failed cycle — the backlog is observability, the delivery is correctness.

A FAILED FIGURE IS PUBLISHED AS THE SENTINEL, NEVER AS ZERO, and every one of the three is reported independently: they come from three separate queries, so two of them can succeed while the third fails, and an operator who is told only about the pending count cannot tell whether the age gauge they are looking at is a reading or a leftover.

### `Dispatcher.reportUnreadable`

reportUnreadable logs one unreadable figure under a stable event name.

### `Dispatcher.backoff`

backoff doubles from the base up to the cap.

DETERMINISTIC, because the schedule is stored on the row: a worker computing a random delay would write a next_attempt_at another worker cannot reason about, and the operator queue's "when will this retry" column would be a guess.

## envelope.go

Package billingcharge is the resolution outbox of ADR-0002 AT-19: the immutable envelope a settlement commits, and the dispatcher that delivers it to billing's `/internal/v1/authorizations/{id}/resolve`.

It is a separate package from billingsettle because the two have different lifetimes and different failure meanings. Settlement happens once, on the request path, inside one transaction. Delivery happens repeatedly, off the request path, with a claim, a backoff and a dead-letter queue — and the whole point of AT-19b is that delivery re-sends STORED BYTES and derives nothing, so the deliverer must not be able to reach the machinery that decided them.

It is a domain package: ports here, Postgres and HTTP in infra (R1).

MarshalJSON is not overridden and MUST NOT be: the stored bytes are the envelope, and a custom marshaller would give delivery a second chance to disagree with what was committed (AT-I11a).

### `ErrAlreadyQueued`

ErrAlreadyQueued means an envelope already exists for this attempt.

It is a sentinel because it is an ORDINARY outcome of a race rather than a failure: AT-I11 makes one envelope per attempt structural (the execution_id primary key), so a second Append is a writer that lost. The settle transaction answers it by aborting, which leaves the winner's envelope in place — the only answer that keeps "exactly one resolution reaches billing" true.

### `EnvelopeVersion`

EnvelopeVersion is the `v` field of AT-19's payload.

It is on the wire and it is checked on the way out, not just written on the way in: a redrive or a disaster replay may run against a build newer than the one that stored the row, and an envelope from a version this build does not understand must be refused rather than sent with fields it would silently drop.

### `supportedEnvelopeVersions`

supportedEnvelopeVersions is every version this system has EVER written, which is a different set from the one it writes NOW.

A delivered envelope is retained for the ADR-0001 AZ-11 replay window so it can be re-sent exactly as it was, so reconciliation has to be able to say "this was a valid message" about a payload it would no longer produce. The set is what makes that distinguishable from a payload carrying a version nobody has ever spoken — version 0, i.e. no `v` field at all — which is not history, it is corruption.

It has one member today, and the point of writing it as a set now is that the first version bump adds a line here rather than inventing the concept.

### `SupportedEnvelopeVersion`

SupportedEnvelopeVersion reports whether a stored envelope is one this system has ever written.

### `Envelope`

Envelope is the AT-19c resolution payload, byte-for-byte as it will be sent.

BOTH RESOLUTIONS CARRY THE SAME FIELD SET. AZ-6b/AT-19c are explicit about it, and the reason is that a field present on one and absent on the other is a field the protocol notices on a CAPTURE and ignores on a RELEASE. There is no justification for that asymmetry: `rated_actual` and `authorized_amount` are exactly as meaningful on a release — they are what the loss classification is computed from — and `release_reason`/`evidence_kind` are EMPTY on a capture rather than absent. One shape is what lets ADR-0001 §6's semantic core be one list instead of two that must be kept in sync.

Every amount is a DECIMAL STRING at the canonical 12-digit scale, never a JSON number. A JSON number is a float64 in most decoders, and ADR-0001 §6 compares operations as STRINGS — so a value rendered at a different scale is a different string, and a legitimate redelivery would be classified DIVERGENT and answered 409 with an alert (AZ-13): a paged incident manufactured by formatting.

### `Envelope.RatedActualKnown`

RatedActualKnown is AT-28l's explicit presence flag. "The provider reported zero cost" and "we never obtained a rated figure" are different facts that both leave rated_actual at zero, and conflating them let a known-zero result be dressed as a positive ESTIMATED loss.

### `Envelope.FenceToken`

FenceToken is the token the committing worker held (AT-25). It travels so billing can refuse a lower one, which is what makes fencing cross the process boundary — core-only fencing does not stop two finalizers from both reaching billing.

### `Envelope.OperationEpoch`

OperationEpoch is the operation's immutable creation instant, evaluated by billing's replay-horizon guard (AZ-18) before any payload comparison.

### `Envelope.OccurredAt`

OccurredAt is the SENDER's own timestamp, stored rather than derived at delivery. AT-19a makes the envelope immutable, so re-deriving it at receipt time would mean the stored envelope is not the one that was sent.

### `Envelope.OpID`

OpID is per-delivery transport identity and is deliberately OUTSIDE the semantic core (AZ-20d): a redelivery is a new op id of the same operation, and comparing it would make every redelivery look divergent.

It is stored with the envelope rather than minted per send, and that is the stricter reading of AT-19b's "every delivery of it is byte-identical" (AT-I11a). A fresh op id per attempt would still be protocol-legal, but it would make the envelope not byte-identical, and the property is cheaper to keep than to reason about each time somebody adds a delivery path.

### `Row`

Row is one outbox record: the envelope plus what the dispatcher needs to route and retry it without parsing json.

### `Row.Attempts`

Dispatch state, read-only to a caller that is not the dispatcher.

### `Row.Terminal`

Terminal reports whether the dispatcher is done with this row, either way.

### `Row.Validate`

Validate rejects a row the dispatcher must not be given.

Each check is a way a malformed row would produce a money message the protocol cannot answer, and every one of them is also a table constraint (migration the schema) — the constraint is what a repair command cannot route around, this is what gives a caller an error it can read.

- `return fmt.Errorf("billingcharge: an envelope needs its charge_event_id; a SHADOW or " +`: AT-22: only CREDIT_AUTHORIZED attempts produce CAPTURE/RELEASE. A row here with no charge event would be a shadow attempt about to be sent to an authorization endpoint, which AT-I10 forbids for its whole life.
- `return fmt.Errorf("billingcharge: an envelope needs a positive fence token (AT-19, AZ-22)")`: AZ-22/AT-19: a fence token is required on CAPTURE/RELEASE, and zero is the never-claimed value. Sending it would make billing's fence precedence compare against a token nobody held.

### `DecodeEnvelope`

DecodeEnvelope parses a stored envelope.

It exists so the one place that turns bytes back into a payload is also the one place that refuses an unknown version, rather than every reader having to remember to check.

# tokevo-services/services/core/internal/domain/people/authsync: tests

## event_test.go

### `TestAllEventKindsListsEveryDeclaredKind`

TestAllEventKindsListsEveryDeclaredKind is the first half of the EventKind exhaustiveness guard.

It parses this package's own source for every `Kind… EventKind = "…"` constant and asserts AllEventKinds() returns exactly that set. Declaring a new kind and forgetting the list fails here; the sender's route table is then proved total against the list by TestRouteCoversEveryEventKind in infra/auth. Together they make it impossible to add a kind that no translation point handles — which is the failure mode that would silently drop a lifecycle fact (billing subject contract BS-11: a dropped event is indistinguishable from one that never arrived).

### `parseDeclaredEventKinds`

parseDeclaredEventKinds returns constName -> value for every constant in this package's non-test files declared with the explicit type EventKind.

### `TestIsOrgLifecycleCoversExactlyTheLifecycleKinds`

TestIsOrgLifecycleCoversExactlyTheLifecycleKinds pins which kinds carry the BS-11a subject_version. A membership event must NOT be stamped (it has no subject to version) and a lifecycle event must be.

- `KindTeamOwnerUpsert:  false,`: main's team events: memberships within a team, so they have no billing subject to version. Same answer as the org membership events above, and for the same reason.

### `TestStampSubjectVersionIsStableUnderRedelivery`

TestStampSubjectVersionIsStableUnderRedelivery is the property BS-11a's "ignore anything not greater" relies on: the Nth delivery of one outbox row asserts the SAME version, so a redelivery is a no-op rather than a second application.

### `TestStampSubjectVersionOverwritesAStalePayloadValue`

TestStampSubjectVersionOverwritesAStalePayloadValue: nothing writes subject_version at enqueue, but if a future caller (or a hand-edited row) does, the dispatch-time value must win — otherwise the order-carrier could be forged by whatever produced the row.

### `TestRecorderEnqueuesEveryLifecycleKind`

TestRecorderEnqueuesEveryLifecycleKind proves the Recorder facade reaches each new kind with its payload intact.

- `var merged OrgMergedPayload`: The merge payload must name both sides — a consumer cannot infer the direction, and guessing leaves a merged-away org with a spendable wallet (BS-11b).

## service_test.go

### `fakeOutbox.lockUnavailable`

lockUnavailable simulates another replica holding the dispatch lock.

### `TestDispatchPending_OrderAndOutcomes`

TestDispatchPending_OrderAndOutcomes pins the dispatcher contract: events go out oldest-first; successes finalize; permanent rejections finalize with the error recorded and do NOT stall the queue.

### `TestDispatchPending_TransientStopsCycle`

TestDispatchPending_TransientStopsCycle pins ordering under failure: a transient error schedules a retry and ends the cycle, so newer events for the same aggregate can never overtake the failed one.

### `TestBackoffCapped`

TestBackoffCapped pins the retry schedule: exponential from the base, capped at the max.

### `TestRecorderPayloadContract`

TestRecorderPayloadContract pins the wire payloads against accidental field renames — auth's handlers parse these exact keys.

### `TestDrainStopsAtABackedOffEventInsteadOfSkippingIt`

TestDrainStopsAtABackedOffEventInsteadOfSkippingIt is the ordering guarantee the lifecycle payload's subject_version depends on.

Ending the cycle on a transient failure only preserved ordering WITHIN a cycle. Across cycles the backed-off event was excluded by its next_attempt_at while the events behind it stayed eligible, so the next tick delivered them FIRST. For org lifecycle facts that is a correctness failure, not a latency quirk: archive and unarchive are reversible toggles, so an older org.unarchived retried after a newer org.archived clears archived_at and makes an archived organization admissible again — and the receiver cannot defend itself, because it has nowhere to record the last-applied version.

- `if _, err := dispatcher.DispatchPending(ctx); err != nil {`: Cycle 1: event 1 fails transiently and the cycle ends before event 2.
- `outbox.events[0].NextAttemptAt = time.Now().Add(time.Minute)`: The next tick, while event 1's backoff is still in the future. It must NOT deliver event 2 ahead of event 1.
- `outbox.events[0].NextAttemptAt = time.Now().Add(-time.Second)`: Once the backoff elapses and event 1 succeeds, event 2 follows — in order.

### `TestDrainSkipsNothingWhenEverythingIsDue`

TestDrainSkipsNothingWhenEverythingIsDue guards the head-of-line rule against over-reach: a queue with no backoff must still drain in one cycle.

### `TestPermanentRejectionDoesNotBlockTheQueue`

TestPermanentRejectionDoesNotBlockTheQueue: the head-of-line rule applies to BACKOFF, not to refusals. A permanently-rejected event is finalized, so it must not wedge everything behind it.

### `TestDispatchPending_ReportsStallOnTransientFailure`

A transient failure returns a nil error by design, so the stall report is the ONLY signal that the queue is blocked. Without it, an auth service refusing every event (e.g. 401 from an unprovisioned service token) drains nothing for hours and logs nothing at all.

- `if res.Stalled.Attempts != 1 {`: Attempts is the count INCLUDING the failure just observed, so an operator reading the log sees how many times it has really been tried.

### `TestDispatchPending_NoStallWhenEverythingDelivers`

A clean cycle must not look stalled, or the warning it drives would fire forever once anything had ever failed.

### `TestDispatchPending_PermanentRejectionIsNotAStall`

A permanent rejection finalizes its event and the queue keeps moving, so it is explicitly NOT a stall — conflating the two would raise a "queue blocked" alarm for a queue that is draining fine.

### `TestDispatchPending_ReportsStallAcrossABackoffWindow`

THE REGRESSION THIS GUARDS: during a real outage most ticks break at a backed-off head WITHOUT re-calling Send, because backoff quickly exceeds the dispatcher's tick interval. Those cycles used to return a nil Stalled, which the job read as "recovered" — flapping WARN/false-INFO/WARN for the whole incident instead of warning once. Both cycles here must report the stall.

- `first, err := d.DispatchPending(ctx)`: Cycle 1: the head is due, Send is attempted and fails.
- `outbox.events[0].NextAttemptAt = time.Now().Add(time.Minute)`: Cycle 2: the head is still backed off, so the loop breaks before Send. The queue is fully wedged and must still be reported as such.
- `if second.Stalled.Attempts != 1 {`: Recorded count, not incremented: no new attempt was made this cycle.

### `TestDispatchPending_FutureEventWithNoAttemptsIsNotAStall`

A not-yet-due event that has NEVER been attempted is scheduled, not stalled. Reporting it would raise an outage alarm for a healthy queue.

### `TestDispatchPending_ReportsWhetherTheCycleRan`

A cycle that loses the dispatch lock attempted nothing, so its zero result must be distinguishable from a clean cycle — otherwise a multi-replica deployment logs a false all-clear mid-outage.

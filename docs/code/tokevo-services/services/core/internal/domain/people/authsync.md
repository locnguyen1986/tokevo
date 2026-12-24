# tokevo-services/services/core/internal/domain/people/authsync

## event.go

Payload shapes. Field names are the wire contract with auth's internal sync endpoints — change them only together with the auth handlers.

Team payloads. OrgID is carried so auth can denormalize organization_id onto the team-scope assignment, the same way it does for org membership.

### `EventKind`

EventKind enumerates the membership/tenancy facts core reports to the auth service. Auth is the single writer of RBAC state; core business flows enqueue one of these instead of writing rbac tables (the retired mirror).

### `KindOrgUpsert`

Org lifecycle facts (billing subject contract BS-16/BS-18, open question Q5). These are FACTS, not commands: a consumer applies them at-least-once and idempotently.

Why they exist even though org.upsert already carries archived_at: a financial consumer cannot infer a lifecycle transition from the \*shape\* of an upsert, and it certainly cannot infer a deletion from a missing upsert or from scope.purge (an RBAC-cleanup instruction with no ordering guarantee relative to the org row itself — BS-18).

### `KindOrgArchived`

KindOrgArchived — the org became reversibly non-admissible.

### `KindOrgUnarchived`

KindOrgUnarchived — the org became admissible again.

### `KindOrgDeleted`

KindOrgDeleted — terminal. The subject is tombstoned permanently (BS-7); a later re-create with identical attributes is a NEW subject.

### `KindOrgMerged`

KindOrgMerged — terminal for the absorbed ("from") subject. Never rekeys a financial row (BS-9): the payload names both sides so the consumer records an alias and moves residual value explicitly.

### `KindTeamOwnerUpsert`

Team events returned with the team RBAC scope. Owner is its own kind rather than a role on the member event because auth seeds it through SyncTeamOwner, which is the one write the owner floor (R8) lets into an ownerless scope.

### `AllEventKinds`

AllEventKinds is the single enumeration of every kind core can enqueue, in declaration order.

It is the first half of the exhaustiveness guard for EventKind. The second half is the sender's route table, which is proved total against this list by TestRouteCoversEveryEventKind in infra/auth. Declaring a new constant without adding it here fails TestAllEventKindsListsEveryDeclaredKind (which parses this file's own AST), and adding it here without routing it fails the infra test — so a new kind cannot be silently unhandled in either place.

- `KindTeamOwnerUpsert,`: main's team dimension. Listed in declaration order with the rest so the enumeration stays the single answer to "what can core enqueue" — the guard that caught their absence is the reason it is worth keeping so.

### `IsOrgLifecycle`

IsOrgLifecycle reports whether the kind is one of the org lifecycle facts that carry the monotone subject_version of BS-11a.

### `Event`

Event is one durable outbox row: a fact about membership/tenancy that must reach the auth service at least once, in enqueue order.

### `OrgUpsertPayload.IsPersonal`

IsPersonal mirrors organizations.is_personal so auth's switcher can flag the personal org without pattern-matching the slug (PP-8). Always sent, never omitempty: an older auth ignores the field, and a newer auth receiving a payload WITHOUT it falls back to the slug shape — so the absence must mean "older core", not "false".

### `OrgMemberUpsertPayload.Role`

Role is set on a ROLE fact and omitted on a STATE fact.

### `OrgMemberUpsertPayload.Disabled`

Disabled makes the fact a STATE fact: auth sets the per-organization disabled state and never touches the role, so a disable decided on an older read cannot write an older role back. A POINTER, omitted when nil: a role fact says nothing about the state and auth leaves it as it is, so a role change of a disabled member never re-enables them.

### `OrgMemberUpsertPayload.TeamIDs`

TeamIDs, on a STATE fact, are the ids of every team of the organization. Auth has no team table: it writes this organization onto those teams' grants that lack it, before its owner floor and disabled-membership filter read the column.

### `SubjectVersionField`

SubjectVersionField is the JSON key the monotone order-carrier of BS-11a travels under. It is stamped by the sender, not by the enqueuing business flow — see StampSubjectVersion for why.

### `OrgLifecyclePayload`

OrgLifecyclePayload is the wire shape of org.archived / org.unarchived / org.deleted.

BillingSubjectID is the core organizations.public_id (BS-1) — the only org identifier a financial row may carry. OrgID travels alongside it because auth's mirror is keyed on the numeric core id, and auth is the receiver of this event; a consumer that stores money MUST key on BillingSubjectID and ignore OrgID (BS-3).

SubjectVersion is zero on the enqueued row and stamped at dispatch — see StampSubjectVersion.

### `OrgLifecyclePayload.SubjectVersion`

SubjectVersion carries `omitempty` deliberately. It is stamped at dispatch, so at enqueue it is genuinely UNASSIGNED — and a stored payload reading `"subject_version": 0` would be a false statement to every later reader of the table (an operator, a manual replay, a CDC consumer). Absent is the truth; zero is a lie. A stamped value is never zero, because BIGSERIAL starts at 1.

### `OrgLifecyclePayload.Actor`

Actor is the principal that caused the fact. NOT `omitempty`: BS-16 lists it as a required payload field, and a silently absent key is indistinguishable from a producer that forgot it. An explicit empty string says "core could not attribute this", which is currently the truth on the archival path — ArchiveOrganization and the admin handler behind it do not thread the acting principal into the domain service, and core has no actor-from-context helper the domain layer may read. Threading it is a signature change across the org admin surfaces and is deliberately NOT done here; until it is, a consumer that requires a non-empty actor will reject these facts.

### `OrgMergedPayload`

OrgMergedPayload is the wire shape of org.merged. Two subjects, named explicitly so the direction can never be inferred wrongly: `from` is the LOSER (absorbed, becomes terminal MERGED_AWAY) and `into` is the WINNER (survives).

### `StampSubjectVersion`

StampSubjectVersion returns event.Payload with the BS-11a subject_version stamped from the outbox row's own BIGSERIAL id. Non-lifecycle kinds are returned unchanged.

\# WHY THE OUTBOX SERIAL, AND EXACTLY WHAT IT DOES AND DOES NOT GUARANTEE

Read the last paragraph before relying on this: it is a PARTIAL satisfaction of BS-11a, not a complete one.

BS-11a wants a version "monotonically increasing per subject and assigned by core at the moment the fact becomes durable". Core has no per-org counter to derive one from: organizations.permission_version and .policy_version exist but are RBAC/limits cache-busters bumped by unrelated writes, so they are neither monotone with respect to lifecycle facts nor advanced by them — and adding a column is a migration this change may not make.

auth_sync_outbox.id (BIGSERIAL) is used instead. It is a GLOBAL order-carrier rather than a per-subject counter. Sparseness is fine: a strictly increasing global sequence is strictly increasing on every subsequence, and BS-11a requires only "greater than the recorded one", never density.

WHAT HOLDS:

- STABLE UNDER REDELIVERY. The version is the row id, so the Nth redelivery of a row carries the same version as the first. A consumer applying BS-11a's "ignore anything not greater" treats a redelivery as a no-op, which is right: the row asserts one fact once. (This is safe only for a consumer that records the version in the SAME transaction as the state change it describes. One that records the version first and then crashes has lost the fact, and no producer-side scheme can fix that for it.)
- DELIVERY ORDER MATCHES ID ORDER. ListPending orders by id ascending and stops at the first row that is not yet due (see the head-of-line rule in Dispatcher.drainLocked), the dispatcher is single-writer under an advisory lock, and sends are sequential. So a lower id is never delivered after a higher one.

WHAT DOES NOT HOLD — the id is NOT "assigned at the moment the fact becomes durable":

```text
Sequence values are drawn at INSERT, not at COMMIT. A transaction can
allocate id 10, stay open, and commit after another transaction has
allocated AND committed id 11. The dispatcher only ever sees committed
rows, so it delivers 11 first and 10 later — an inversion that the
ordering rule above cannot see, because by the time 10 is visible, 11 is
already gone. The advisory lock serializes DISPATCHERS, not PRODUCERS.
```

```text
For a single subject this needs two concurrent lifecycle mutations of the
same org, at least one of them inside a long transaction. Service.setArchived
narrows it (it emits from the re-read state and skips no-ops) but does not
close it: it takes no row lock.
```

```text
THE FIX IS A MIGRATION AND IS NOT IN THIS CHANGE: a per-org lifecycle
counter column, incremented under a row lock in the same transaction as
the lifecycle write, with the resulting value written into the payload
before commit. Until then a consumer MUST treat
subject_version as a strong-but-not-total order and MUST NOT rely on it
as the sole guard for an irreversible effect.
```

The version is stamped at dispatch rather than at enqueue because the row id does not exist until the INSERT returns, and the enqueue joins the caller's business transaction (a second UPDATE to backfill it would widen that transaction). The consequence is that the STORED payload has no subject_version at all — see the field comment on OrgLifecyclePayload for why it is absent rather than zero.

## metrics.go

### `queueStalled`

Prometheus series for the auth-sync outbox. Registered explicitly by bootstrap/runtime/metrics.go (the repo deliberately avoids the global prometheus registerer); the collectors live here so the dispatcher can observe without importing bootstrap.

These exist so detecting a stalled queue does NOT depend on someone having wired log-based alerting to one specific WARN message. A stall is an outage of the whole membership/RBAC pipeline (see StalledEvent), so it needs a series an alert rule can key off directly.

queueStalled is the alertable signal: 1 while the head of the queue cannot be delivered, 0 once it drains. A gauge rather than a counter because "is it broken right now" is the question an operator asks.

### `stalledAgeSeconds`

stalledAgeSeconds is what separates a blip from an incident: an auth restart stalls the queue for seconds, a bad credential for hours. Alert on this crossing a threshold rather than on queueStalled alone.

### `eventsTotal`

eventsTotal separates a queue that is quiet from one that is wedged: queueStalled alone cannot tell you whether anything is flowing.

### `PrometheusCollectors`

PrometheusCollectors returns the auth-sync collectors for explicit registration by bootstrap.

### `ObserveDispatch`

ObserveDispatch records one dispatch cycle.

A cycle that did not run (another replica held the lock) is deliberately NOT observed: its zero result means "nothing attempted", and writing that to the gauges would clear a real stall reported by the replica that does hold the lock.

## service.go

### `ErrPermanent`

ErrPermanent wraps send failures that retrying cannot fix (auth rejected the event: validation error, owner-floor conflict). The dispatcher records them and moves on instead of blocking the queue.

### `Outbox`

Outbox is the durable queue. Implemented by the database repository.

### `Outbox.Enqueue`

Enqueue appends an event. Used by business services right after their own write commits.

### `Outbox.ListPending`

ListPending returns undispatched events oldest-first (by id), capped at limit.

It returns events whose next_attempt_at has NOT yet passed as well. That is deliberate and load-bearing: the dispatcher needs to SEE a backed-off event in order to stop at it (see drainLocked). Filtering it out in SQL is what let a later event overtake an earlier one across cycles, which for org lifecycle facts means an older archive/unarchive landing after a newer one.

### `Outbox.MarkDispatched`

MarkDispatched finalizes an event. A non-empty lastError records a permanent rejection for operators; the event will not be retried.

### `Outbox.MarkRetry`

MarkRetry schedules another attempt after a transient failure.

### `Outbox.WithDispatchLock`

WithDispatchLock runs fn while holding the cluster-wide dispatch lock, so at most one dispatcher across all core replicas drains the queue at a time. Returns false without running fn when another holder has the lock. ListPending/MarkDispatched/MarkRetry calls made inside fn share the lock's transaction; if fn errors, their writes roll back and the affected events are re-delivered next cycle (receivers are idempotent).

### `Sender`

Sender delivers one event to the auth service. Implemented by the HTTP client in infra. Transient failures return ordinary errors; rejections the dispatcher must not retry are wrapped with ErrPermanent.

### `Dispatcher`

Dispatcher drains the outbox in enqueue order. Single-writer by design: one dispatcher per core process, sequential sends, and a transient failure stops the cycle so per-aggregate ordering (e.g. member upsert before removal) is never violated by retries overtaking newer events.

### `StalledEvent`

StalledEvent describes the event a cycle stopped at because it cannot be delivered yet.

THE CANONICAL EXPLANATION OF WHY THIS TYPE EXISTS lives here; other files reference it rather than restating it.

The head-of-line rule below means a stuck head event blocks EVERY event behind it, so a head that keeps failing is a total membership/RBAC sync outage rather than one delayed fact. The transient path deliberately returns a nil error (the events are retried, not lost), which left the outage invisible at every log level. Seen in a development environment: auth refused every org.upsert with 401 from an unprovisioned service token for hours, and the only symptom anyone saw was newly created organizations missing from the switcher.

### `StalledEvent.Err`

Err is the transient failure from the most recent attempt.

### `StalledEvent.Age`

Age is how long the event has been waiting since it was enqueued. It is the number that separates "auth restarted a moment ago" from "this has been broken since yesterday".

### `DispatchResult`

DispatchResult reports one cycle's outcome.

### `DispatchResult.Stalled`

Stalled is non-nil when the cycle ended at a blocked head event — either it failed transiently this cycle, or it is still backed off from an earlier failure.

### `DispatchResult.Ran`

Ran reports whether this replica actually drained the queue.

It is false when another core replica held the dispatch lock, and it matters because in that case Sent, Rejected and Stalled are all zero for the sole reason that nothing was attempted — NOT because the queue is clean. A caller that cannot tell those apart will read a lost lock race as "the queue recovered", which in a multi-replica deployment is a false all-clear in the middle of an outage.

### `Dispatcher.DispatchPending`

DispatchPending sends due events oldest-first. A transient failure schedules a retry and ends the cycle early with a nil error and a non-nil Stalled — the next tick resumes from the same event. The whole cycle runs under the outbox dispatch lock so concurrent core replicas cannot double-deliver; a cycle that loses the lock race is a no-op and the next tick tries again.

### `Dispatcher.drainLocked`

drainLocked is DispatchPending's body; it must only run under the dispatch lock.

- `if event.NextAttemptAt.After(now) {`: HEAD-OF-LINE RULE. Stop at the first event that is not yet due instead of skipping past it.

  Ending the cycle on a transient failure only preserved ordering WITHIN a cycle. Across cycles the backed-off event was excluded by its next_attempt_at while the events behind it stayed eligible, so the next tick delivered them first — a silent reordering with a 5s-to-5m window.

  For org lifecycle facts that is a correctness failure, not a latency quirk: archive and unarchive are reversible toggles, so an older org.unarchived retried after a newer org.archived clears archived_at and makes an archived organization admissible again. The receiver cannot defend itself either, because it has nowhere to record the last-applied subject_version (that needs a migration).

  The cost is deliberate: one event failing transiently now delays every event behind it. That is the price of the ordering guarantee the payload's subject_version claims, and it is bounded by the same backoff cap. Permanent rejections do NOT block — they are marked dispatched and the queue moves on.
- `if event.Attempts > 0 {`: The head event is backed off from an EARLIER failure, so the queue is still wedged — report it rather than returning a bare nil Stalled.

  This branch is the common case during a real outage, not the rare one: backoff doubles past the dispatcher's tick interval after the second consecutive failure, so most ticks break here without re-calling Send. Leaving Stalled nil made those ticks indistinguishable from a drained queue, which flapped a false "recovered" line and then a fresh "new stall" warning for the whole duration of the incident.

  Attempts is the RECORDED count and is not incremented here: no new attempt was made this cycle. That differs from the transient branch below, where the failure just happened and is not yet persisted, so it adds one. Attempts == 0 means the event has never been tried — scheduled, not stalled — so it is not reported.
- `if err := d.outbox.MarkDispatched(ctx, event.ID, err.Error()); err != nil {`: Auth refused the event; retrying reproduces the refusal. Record it for operators and keep the queue moving.
- `delay := d.backoff(event.Attempts + 1)`: Transient (network, 5xx): back off and stop the cycle so later events for the same aggregate cannot overtake this one.
- `result.Stalled = &StalledEvent{`: Report the stall so the caller can make a blocked queue operator-visible. Attempts is the count BEFORE this failure, so +1 is the number of attempts actually made.

### `Recorder`

Recorder is the narrow enqueue facade business services depend on. It hides payload marshalling so call sites stay one-liners.

### `Recorder.wake`

wake carries "deliver now" hints to the dispatcher loop in this process (buffer 1: a pending hint already covers later ones).

### `Recorder.RequestDispatch`

RequestDispatch asks this process's dispatcher loop to drain the outbox now rather than at its next tick. Call it AFTER the transaction that enqueued the event committed — a drain that runs earlier cannot see the row. It never blocks and never fails: it is a latency hint, the tick still delivers.

### `Recorder.DispatchRequests`

DispatchRequests is the channel RequestDispatch signals; nil-safe.

### `Recorder.OrgMemberStateUpserted`

OrgMemberStateUpserted records a membership STATE fact (disable / re-enable). It carries no role: auth changes only the state.

### `OrgMemberStatePayload`

OrgMemberStatePayload builds a membership STATE fact: org, user and the disabled state, no role.

### `Recorder.OrgArchived`

OrgArchived records the org.archived lifecycle fact.

The four lifecycle recorders below take an already-built payload rather than loose arguments: the payload IS the wire contract with both auth and (later) billing, so a caller that forgets billing_subject_id should fail to compile its struct literal rather than pass an empty positional argument.

### `Recorder.OrgUnarchived`

OrgUnarchived records the org.unarchived lifecycle fact.

### `Recorder.OrgDeleted`

OrgDeleted records the org.deleted lifecycle fact (terminal, BS-7).

### `Recorder.OrgMerged`

OrgMerged records the org.merged lifecycle fact (terminal for `from`, BS-9).

### `DecodePayload`

DecodePayload unmarshals an event payload into out; helper for senders and tests so the json contract stays in one package.

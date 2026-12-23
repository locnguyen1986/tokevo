# tokevo-services/services/core/internal/domain/billing/billingoutbox

## dispatcher.go

### `Sender`

Sender delivers one lifecycle event to billing. Infra implements it over HTTP.

It returns nil ONLY on a billing 2xx. Anything else — a refusal, a 5xx, a timeout — is an error, because the event is a fact billing must eventually hold: an archived org that keeps admitting requests, or a deleted one whose wallet never froze, is the cost of dropping one.

### `DeliveryGate`

DeliveryGate reports whether lifecycle events may be delivered at all.

This is the DISABLED-mode gate, and it is a delivery gate rather than an emission gate on purpose. Emission stays unconditional so the outbox is a complete history from the moment this code ships: when an operator later enables billing, the backlog is the org lifecycle they need, and BS-16a's version check makes replaying it from the beginning safe. Gating EMISSION instead would leave a permanent hole for every org change that happened before activation — and no way to fill it, since core does not keep an org-change journal anywhere else.

### `Dispatcher`

Dispatcher drains the outbox.

### `DispatcherConfig`

DispatcherConfig holds the drain knobs.

### `NewDispatcher`

NewDispatcher wires the drain loop.

### `DispatchResult`

DispatchResult reports one pass.

### `DispatchResult.Skipped`

Skipped is true when the gate refused: billing is not enabled, so nothing was attempted. Distinguished from "nothing to do" so a stuck deployment can be told apart from an idle one.

### `DispatchResult.Pending`

Pending is the backlog after the pass, for the lag SLO.

### `Dispatcher.DispatchPending`

DispatchPending drains one batch.

Per-event failures do NOT abort the pass. One org's lifecycle event failing must not stop every other org's from being delivered, and the failure is durable on the row (attempts, next_attempt_at, last_error) rather than held in this worker.

There is no give-up-and-drop path. An event billing never learns leaves a subject in the wrong state indefinitely, so a permanently failing event stays in the backlog where the lag SLO can see it. That is deliberately noisier than a dead-letter queue: a lifecycle fact silently parked in a DLQ is the same wrong state with less visibility.

- `locked, err := d.repo.WithDispatchLock(ctx, func(txCtx context.Context) error {`: Serialize across replicas. Not a correctness requirement — delivery is at-least-once and billing applies idempotently (BS-17) — but two replicas racing the same batch doubles the consumer's work for nothing.
- `return fmt.Errorf("record delivery failure for %s: %w", e.EventID, recErr)`: A failure we cannot even record would spin: the row stays due, so the next pass retries it immediately. Aborting the pass is the lesser evil.
- `return out, nil`: Another replica holds the lock. Not an error and not a skip: there is simply nothing for this worker to do this tick.
- `d.log.Warn().Err(err).Msg("could not read the billing lifecycle backlog")`: The backlog figure is observability, not correctness. A failure to read it must not turn a successful drain into a failed cycle.

### `Dispatcher.backoff`

backoff doubles from the base up to the cap.

Deterministic, because the schedule is stored on the row: a worker computing a random delay would write a next_attempt_at another worker cannot reason about.

## event.go

Package billingoutbox emits the org lifecycle facts billing consumes (A0 §1.5, BS-16 … BS-18; plan question Q5).

These are FACTS, not commands (BS-17). Billing applies them at-least-once and idempotently, keyed on (kind, billing_subject_id, event_id), and derives no money movement from them beyond the explicitly audited merge pairs. A replayed org.deleted re-asserts the same terminal state and produces no new ledger effect — which is why an at-least-once dispatcher is sufficient here and none of the exactly-once machinery of the settlement path is needed.

WHY A SEPARATE OUTBOX FROM auth_sync_outbox. BS-16 leaves the choice to this PR. Four reasons, and all four are properties of the two consumers rather than preferences:

1. auth_sync_outbox tracks delivery with ONE dispatched_at and one attempts/next_attempt_at pair. Two independent consumers on one row need per-consumer cursors, which is a schema change to a live table plus a rewrite of the auth dispatcher's claim query — and it puts billing's retry state in the path of auth's.
2. The kind sets barely overlap. auth needs org.member.upsert, org.member.remove and scope.purge, which a financial consumer must never act on; billing needs org.created, org.renamed, org.delete_requested and org.delete_cancelled, none of which exist in the auth set (BS-18).
3. Billing's events carry a monotone subject_version (BS-11a) and auth's cannot. Adding a NOT NULL version to auth_sync_outbox would either backfill a meaningless value onto member events or make the column nullable, and a nullable ordering key is not an ordering key.
4. Retention differs by a large factor: auth-sync rows are prunable once delivered, financial events must survive the ADR-0001 AZ-11 disaster replay window.

The cost is a second dispatcher job, which is a thin adaptation of auth_sync_dispatcher_job and stays gated on activation mode until an operator enables it.

Typed constructors, one per BS-16 row

Each takes exactly the payload BS-16's table lists as the minimum. Anything billing needs that is missing here is a fact it cannot act on, and anything extra is a fact core has committed to keep producing.

### `EventKind`

EventKind is the closed set of BS-16 lifecycle facts.

### `KindOrgCreated`

KindOrgCreated provisions the wallet (state DISABLED) and sets the subject ACTIVE.

### `KindOrgRenamed`

KindOrgRenamed changes display metadata only and NEVER touches the key (BS-16, BS-13). BS-11d makes it legal from every state including the terminal ones — an org's name can be corrected after deletion for audit legibility — and it still advances the version, because a rename that did not would be indistinguishable from a replay and would be dropped.

### `KindOrgArchived`

KindOrgArchived refuses new admissions and keeps balances readable.

### `KindOrgUnarchived`

KindOrgUnarchived returns the subject to ACTIVE.

### `KindOrgDeleteRequested`

KindOrgDeleteRequested is the reversible PENDING_DELETE state (BS-10). It exists as a separate fact from org.deleted because both underlying needs are real: accidental deletion must be undoable without destroying a balance, and a terminal state must actually be terminal.

### `KindOrgDeleteCancelled`

KindOrgDeleteCancelled reverses a delete request.

### `KindOrgDeleted`

KindOrgDeleted is TERMINAL on the billing side: the wallet freezes and a residual-balance task opens. Any later "restore" produces a NEW subject with a fresh, empty wallet (BS-6, BS-10).

### `KindOrgMerged`

KindOrgMerged tombstones the FROM subject as MERGED_AWAY and records an alias. It never rekeys a financial row (BS-9, BS-13).

### `AllEventKinds`

AllEventKinds enumerates the closed set. It is the Go half of the pin against the schema's CHECK constraint: a kind declared here but refused by the column is an event core can never emit, and it would surface as a failed insert on a live org-lifecycle path rather than at review time.

### `EventKind.Valid`

Valid reports whether k is a known kind.

### `subjectShape`

subjectShape is A0 BS-2: an opaque, case-sensitive string of at most 64 bytes, validated at the ingress boundary and nowhere else parsed.

It is enforced here as well as in the database because BS-3 forbids a numeric org id from ever reaching a financial row, and the translation from numeric id to public_id happens in core — so core is where a mistake would be made.

### `ValidateSubject`

ValidateSubject checks the BS-2 shape.

### `SubjectVersionField`

SubjectVersionField is the JSON key of the BS-11a ordering carrier. It is named rather than inlined so the column, the payload and the consumer's discard rule all refer to one string.

### `Event`

Event is one row of billing_outbox.

### `Event.EventID`

EventID is the idempotency key component billing dedupes on, together with (kind, billing_subject_id) — BS-16. Minted by core in the enqueueing transaction so a redelivery carries the same value.

### `Event.BillingSubjectID`

BillingSubjectID is the subject whose state this fact changes. For org.merged it is the FROM subject: BS-11a scopes the version to one subject, and the merge is what changes THAT subject's state.

### `Event.SubjectVersion`

SubjectVersion is monotone per subject and assigned at the moment the fact becomes durable (BS-11a). Billing discards any event whose version does not exceed the one it has recorded (BS-16a), which is what stops at-least-once redelivery of an old org.created from resurrecting a deleted subject.

### `Event.Delivered`

Delivered reports whether the event has been acknowledged by billing.

### `EmitRequest`

EmitRequest is what a caller asks for. Fields carries the kind's own payload keys; the service adds subject_version and marshals, so there is exactly one place where the wire shape is produced.

Callers use the typed constructors below rather than building this directly, so a misspelled payload key is a compile error rather than a field billing silently never sees.

### `EmitRequest.Validate`

Validate checks the request's shape before a version is allocated. Allocating first and failing after would burn a version number, leaving a permanent gap that looks to a consumer like a lost event.

### `OrgCreated`

OrgCreated: provision the wallet (DISABLED) and set the subject ACTIVE.

- `"name": name,`: Display metadata, so the wallet is not nameless until a rename.
- `"is_personal": isPersonal,`: is_personal matters to billing because a personal org is the D2 auto-provisioned wallet for a zero-org user, and its enrolment path differs from a real organisation's.

### `OrgRenamed`

OrgRenamed: display metadata only. BS-16 is explicit that it never touches the key, and BS-13 makes that structural — there is no code path that rewrites a billing_subject_id on any financial row.

### `OrgArchived`

OrgArchived: refuse new admissions, keep balances readable.

### `OrgUnarchived`

OrgUnarchived: back to ACTIVE.

### `OrgDeleteRequested`

OrgDeleteRequested: PENDING_DELETE. Admissions AND deposits are refused, and balances stay readable. graceUntil is what makes the state reversible rather than terminal (BS-10).

### `OrgDeleteCancelled`

OrgDeleteCancelled: back to ACTIVE inside the grace window.

### `OrgDeleted`

OrgDeleted is TERMINAL. It freezes the wallet and opens a residual-balance task; it never cascade-deletes a financial row (BS-8).

### `OrgMerged`

OrgMerged records A absorbed into B.

The event is emitted against the FROM subject, because that is the subject whose state changes (to MERGED_AWAY) and BS-11a scopes the version to one subject. The INTO subject gets its own events for its own changes; residual value and debt move as up to four explicitly audited ledger effects linked by one merge id (BS-9, ADR-0003 LG-28), never as a rekey.

## service.go

### `Repository`

Repository is the persistence port. Domain declares it, infra implements it (R1).

### `Repository.Append`

Append inserts the event. It MUST join the caller's ambient transaction so the org write and the lifecycle fact commit together — an outbox row that can commit without its cause is not an outbox, it is a second source of truth that can disagree.

### `Repository.ClaimBatch`

ClaimBatch takes ownership of up to limit undelivered, due events, oldest first, skipping rows another worker holds. Claiming rather than selecting is what lets more than one replica run the dispatcher without delivering the same event twice in the same instant — at-least-once is the contract (BS-17), but needless duplication still costs the consumer work.

### `Repository.MarkDispatched`

MarkDispatched records acknowledgement. It is called only on a billing 2xx: anything else leaves the row for the backoff, because a lifecycle fact billing never learns is a subject whose state is permanently wrong.

### `Repository.RecordFailure`

RecordFailure advances the backoff and stores the reason without marking the event delivered.

### `Repository.PendingCount`

PendingCount reports the backlog, for the lag SLO. It is a port method rather than a metric registered inside infra so the alert threshold lives with the domain that knows what a dangerous backlog means.

### `Repository.WithDispatchLock`

WithDispatchLock runs fn holding a cross-replica dispatch lock, reporting whether the lock was acquired. It mirrors authsync.Outbox: the lock is transaction-scoped so it can never leak on a crashed or returned connection.

It is not a correctness requirement — delivery is at-least-once and billing applies idempotently (BS-17) — but two replicas racing the same batch doubles the consumer's work for nothing.

### `Repository.UnreportedOrganizations`

UnreportedOrganizations lists up to limit organizations whose last recorded fact does not say what the organization is now: never reported, or archived or restored while nothing recorded it.

### `UnreportedOrganization`

UnreportedOrganization is an organization billing holds no true record of.

### `UnreportedOrganization.Known`

Known is false when no fact was ever recorded.

### `VersionAllocator`

VersionAllocator hands out the monotone per-subject version of BS-11a.

It is a separate port from Repository because it is a different kind of write: the outbox is append-only, the allocator is a compare-and-increment on one row per subject. Keeping them apart makes the ordering explicit at the call site — allocate, then append, both inside the caller's transaction.

### `VersionAllocator.Next`

Next returns the subject's next version, allocating monotonically. It MUST join the ambient transaction: a version allocated in its own transaction and then lost to a rollback leaves a permanent gap that looks to a consumer exactly like an event that was dropped.

### `Clock`

Clock and IDSource mirror the admission coordinator's ports so both can be driven deterministically in tests.

### `Service`

Service emits lifecycle facts.

### `NewService`

NewService wires the emitter.

### `Service.Emit`

Emit appends one lifecycle fact.

It MUST be called inside the transaction that makes the underlying org change durable. That is the whole point of an outbox: the fact and its cause commit together, so there is no window in which core has archived an org and billing will never hear about it, and none in which billing hears about an archive that was rolled back.

The version is allocated FIRST and stamped into both the column and the payload. Stamping it at DISPATCH time instead — which the auth-sync dispatcher does for its own purposes — would order events by when a worker got to them rather than by when the facts happened, and two workers draining concurrently can invert two events for one subject. BS-16a then has the consumer discard the older-numbered one, which is precisely the resurrect-a-deleted-subject failure the version exists to prevent, with the numbers pointing the wrong way.

- `return nil, fmt.Errorf("billingoutbox: allocator returned version 0 for %s; that is the "+`: Version 0 is the allocator's pre-first-event resting value. An event carrying it would be discarded by every consumer under BS-16a, because no recorded version can be less than zero for it to exceed.

### `Service.RequestDispatch`

RequestDispatch asks this process's dispatcher to deliver now rather than at its next tick, so a new organization has its wallet before its first request. Call it after the transaction that recorded the fact. It never blocks.

### `Service.DispatchRequests`

DispatchRequests is the channel RequestDispatch signals.

### `Service.ReportMissing`

ReportMissing records the facts billing missed while emission was off, and returns how many organizations it covered. Without it, switching billing on would refuse every request of an organization that existed before.

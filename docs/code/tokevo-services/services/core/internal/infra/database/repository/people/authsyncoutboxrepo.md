# tokevo-services/services/core/internal/infra/database/repository/people/authsyncoutboxrepo

## repository.go

Package authsyncoutboxrepo implements the authsync.Outbox interface for PostgreSQL. Enqueue joins the caller's ambient transaction (via transaction.Database), making the outbox write atomic with the business write that produced the event.

### `authSyncDispatchLockID`

authSyncDispatchLockID keys the Postgres advisory lock that serializes outbox dispatch across core replicas. Arbitrary but stable: it must never collide with another advisory lock key used against the same database.

### `PostgresRepository.EnqueueID`

EnqueueID is Enqueue returning the new row's id, so a caller can await that one fact after its transaction commits.

### `PostgresRepository.FactState`

FactState reports whether one fact has left the queue and, if auth refused it, the recorded refusal (last_error on a dispatched row). A row awaiting a retry is not dispatched; its last_error is a transient failure.

- `return true, "", nil`: Pruned after delivery: a fact only leaves the table once dispatched.

### `PostgresRepository.MemberFactStates`

MemberFactStates reports, per user, the state of the LATEST membership fact (org.member.upsert / org.member.remove) for the org when it is not applied: "pending" (not delivered yet) or "rejected" (auth refused it). Latest by id is application order (the dispatcher's head-of-line rule), so an older refused fact superseded by a delivered one is not reported.

### `PostgresRepository.LatestMemberStateFact`

LatestMemberStateFact returns the id of the newest membership STATE fact (an org.member.upsert carrying "disabled") for the member whose state is the given one, 0 when there is none. A People disable/enable that changes nothing awaits this fact, so a retry answers from what auth did with the write it repeats instead of reporting applied.

Only the current enrollment counts: a fact at or before the member's most recent removal fact belongs to an earlier membership, so a refused enable before a remove and re-add never answers the re-added member's repeat.

### `PostgresRepository.OrgTeamIDs`

OrgTeamIDs returns the ids of every team of the organization (archived and soft-deleted included: auth only fills a missing organization id on their grants), in the caller's transaction. Sent with each membership STATE fact.

### `PostgresRepository.ListPending`

- `var rows []dbschema.AuthSyncOutbox`: SKIP LOCKED keeps a second dispatcher (only reachable if the advisory lock were ever bypassed) from reading rows a concurrent transaction is already delivering. Outside a transaction the row locks are released at statement end, so the clause is harmless for ad-hoc callers.

  NOTE the absence of a `next_attempt_at <= now()` predicate. Backed-off rows are returned on purpose so the dispatcher can STOP at them rather than skip them; filtering here is what previously let a later event overtake an earlier one across cycles. See Dispatcher.drainLocked's head-of-line rule — that is where due-ness is enforced.

### `PostgresRepository.WithDispatchLock`

WithDispatchLock implements authsync.Outbox. It opens a transaction, takes the dispatch advisory lock (transaction-scoped, so it can never leak on a crashed or returned connection), and runs fn with the transaction bound to the context — ListPending's FOR UPDATE and the Mark\* updates all join it. When another replica holds the lock the call returns (false, nil) without running fn.

### `PostgresRepository.SyncStateFor`

SyncStateFor reports the delivery state of the org-identity events for an organization. It implements orgprovisioning.SyncProbe.

This is how core establishes the auth half of PP-3's read-back without querying auth's tables: auth writes the mirror row, the membership and the org/owner RBAC grant in ONE transaction per event, so an event that has left this table SUCCESSFULLY has been materialized on the other side.

"Successfully" is why there are two counts rather than one. An event auth permanently refused is also gone from the pending set — the dispatcher marks it dispatched and records the refusal in last_error — so a pending-only probe would report a passed read-back for an org auth never accepted. That is the "absence of an error" reasoning PP-3 explicitly forbids.

Only the two kinds that carry the org's identity to auth are considered. A pending org.archived does not mean the mirror is missing, and blocking a handshake on an unrelated fact would stall it indefinitely.

The id is matched against both payload spellings because the two kinds disagree: OrgUpsertPayload calls it "id", OrgMemberUpsertPayload "org_id". This is a JSONB read on a table that is small by construction (rows drain within seconds) and only runs while a provisioning intent is in flight, so no index is added for it.

\# Why `rejected` looks only at the LATEST row of each kind

`rejected` answers "is the CURRENT attempt refused", not "was anything ever refused". Aggregating the whole history was a real defect: one permanently rejected row made `rejected` true FOREVER for that org, so Driver.handleProvisionedCore failed the intent on every cycle even after a later corrective event for the same org had been accepted. That is a permanent block on the PP-6 operator-retry path this driver exists to serve — the operator fixes the cause, retries, and gets FAILED(auth_permanent) again from a row that no longer describes reality.

The scope is the newest row PER FACT, where a "fact" is (kind, subject of the kind) — NOT per kind. Three deliberate choices:

- Per kind, not newest overall. The two kinds carry different facts (the org identity and the owner membership). A corrective org.upsert must not mask a still-rejected org.member.upsert, so each is judged on its own latest row and either one being refused still blocks.
- ...and within org.member.upsert, per USER as well. `kind` alone is not the identity of a membership fact: an org has ONE identity snapshot but MANY possible membership rows. Partitioning membership only by kind would let an `org.member.upsert` for a DIFFERENT user — an ordinary admin adding someone — become "the latest membership row" and mask the rejected owner grant, reporting an org as clean whose owner auth never accepted. So the partition carries payload->>'user_id', which is absent on org.upsert (COALESCE'd to ”) and therefore leaves that kind as a single partition.
- Newest row, not "rows newer than the intent". The obvious alternative — only count rows enqueued after the current intent started — does not work here and would cost an API change to find out: a PP-6 operator retry REVIVES THE SAME auth intent row back to REQUESTED rather than creating a new one, so the intent's creation time does not move and the stale rejected row would still be inside the window. It would also need orgprovisioning.Intent to carry a created_at it does not have (see driver.go) and would put a clock into a repository probe.

Ordering is by `id`, and that is APPLICATION order and not merely enqueue order, which is what makes "latest" meaningful. Dispatcher.drainLocked enforces a head-of-line rule: it STOPS at the first event that is not yet due rather than skipping past it, so a backed-off older row can never be overtaken by a newer one. Without that rule `id DESC` would only be enqueue order and a stale row could land after the correction it was superseded by.

`pending` is deliberately NOT scoped: it stays "ANY undispatched identity row for this org". A pending row means the backlog for this org is not drained, whatever its rank, and being conservative there only ever holds the intent at PROVISIONED_CORE for another cycle — the safe direction.

WHAT THIS STILL DOES NOT ESTABLISH, restated here because narrowing `rejected` makes it easier to forget: this is a DELIVERY probe. Two latest-successful rows prove the events left the outbox accepted, not that auth's rows carry the expected public_id, slug, owner user and owner role. An org with NO identity rows at all reads as (false, false) here for the same reason. That shortfall is not introduced by this scoping — it is the documented limit of SyncProbe (see orgprovisioning.SyncProbe, which names it and points at auth's own activation read-back as the backstop) — and the driver only calls this at PROVISIONED_CORE, which is reachable only after EnsurePersonalOrg has enqueued both kinds.

- `ranked := r.getDB(ctx).`: One statement, two counts. `rejected` is the half that matters most and the one an earlier version missed entirely: a permanently-refused event is marked DISPATCHED with last_error set, so counting only undispatched rows reported "nothing pending" for an org auth had refused outright — and the driver read that as a passed read-back.

  NOTE that a row awaiting a RETRY is not "rejected": MarkRetry writes last_error while leaving dispatched_at NULL, so it is counted as pending by the first filter and excluded from the second by the dispatched_at test. Only MarkDispatched-with-an-error is a refusal, and a later success clears last_error (the dispatcher passes "" on the success path).

# tokevo-services/services/core/internal/domain/people/orgprovisioning

## bootstrap.go

### `BootstrapService.waiting`

waiting carries at most one hint that somebody is looking at a setup that is not finished, so the driver need not wait for its next tick.

### `BootstrapService.WithSyncDispatch`

WithSyncDispatch sets what delivers core's pending facts to auth at once. An intent only advances after auth has the organization.

### `BootstrapService.Waiting`

Waiting fires when a user's browser asks about a setup that is still pending. Hints arriving while one is unread are merged into it.

## driver.go

Package orgprovisioning is CORE's half of the personal-org provisioning handshake described in ee/docs/billing-subject-contract.md §2 (rules PP-1 … PP-8) and §2.3 ("the core-side handshake").

Division of ownership, because getting it wrong is the whole hazard the contract exists to close:

- CORE owns organizations and mints the immutable public_id (PP-1). It creates the org and DRIVES the intent forward.
- AUTH owns the credential. It records an INTENT — a durable statement that a personal org is needed — and writes the key's binding exactly once, when the intent reaches ACTIVE. Auth MUST NOT create an org row or mint a public_id, and has no code that could.

The states, failure reasons and legal transitions are billingcontract's, which auth enforces too. The driver checks them first so it never sends a transition auth would answer 422, which the dispatcher would (correctly) treat as a permanent driver bug.

### `Intent`

Intent is core's view of one provisioning intent, decoded from auth's internal API.

### `Intent.OrganizationID`

OrganizationID / BillingSubjectID are set from PROVISIONED_CORE onward and never rewritten (PP-6: a retry reuses the same org row, so it must never mint a second public_id).

### `Intent.StateVersion`

StateVersion is echoed back as expected_version to make the transition conditional. Without it two concurrent drivers can both apply a transition and the second silently wins.

### `TransitionRequest`

TransitionRequest is one command sent to auth's transition endpoint.

### `ErrIntentNotFound`

Errors the IntentClient maps auth's response codes onto. The driver branches on all four, and conflating any two of them is a real defect:

- ErrIntentNotFound (404): permanent. Drop.
- ErrVersionConflict (409): someone else advanced it. RE-READ next cycle; never blind-retry, because the state the command assumed is gone.
- ErrTransitionNotPermitted (422 transition_not_permitted): permanent, and a DRIVER BUG. Alert; retrying reproduces it forever.
- ErrSubjectDivergence (422 subject_divergence): PP-3's public_id divergence. A P1 and a hard stop — this is the corruption BS-3 exists to prevent, and a retry would either paper over it or attribute a key to the wrong payer.

### `ErrOrgIncomplete`

ErrOrgIncomplete reports that the personal org ROW EXISTS but the work around it (the org.upsert snapshot, the owner grant) did not finish.

Distinct from a plain error because the two demand opposite handling: a failed INSERT is PP-5's FAILED(core_insert) and asserts that no row and no wallet exist, whereas this says the row is there and the handshake should be RETRIED, not failed. Collapsing them mislabels a live org as never-created, which is the PP-5a class of defect.

### `ErrOrgReadFailed`

ErrOrgReadFailed is a TRANSIENT failure to read core's own org row, and it is separate from every other error ensureOrg can return because it must not be terminal.

The pre-check read below runs on a PP-6 retry, when the intent already names an org. A DB blip there used to fall into handleRequested's generic `case err != nil` and terminalize the intent as FAILED(core_insert) — a state whose own documentation asserts that NO core row was written and therefore no wallet can exist (PP-7). Both halves of that are false when the org already exists and we merely failed to look at it, so an operator would go hunting for a missing row that is present.

The structurally identical read in handleProvisionedCore already treats this as transient and simply ends the cycle. This makes the two agree.

### `IntentClient`

IntentClient is the port over auth's three internal intent endpoints. Implemented by the HTTP client in infra/auth.

### `IntentClient.List`

List returns intents in one state, oldest deadline first.

### `IntentClient.Transition`

Transition applies one state change and returns the updated intent.

### `OrgView`

OrgView is the subset of a core organization the handshake needs.

### `OrgView.BillingSubjectID`

BillingSubjectID is organizations.public_id (BS-1).

### `OrgView.Archived`

Archived mirrors archived_at IS NOT NULL. An archived org is not admissible (contract §1.3), so activating a key against it is refused.

### `OrgProvisioner`

OrgProvisioner is the port over core's own organization surfaces.

### `OrgProvisioner.EnsurePersonalOrg`

EnsurePersonalOrg returns the personal org for the intent, creating it on first call and RECONCILING it on every later call.

It MUST be idempotent on intentID: a retry after a crash between the create and the PROVISIONED_CORE transition must return the SAME org, never mint a second public_id (PP-4, PP-6, BS-4).

"Reconciling" is load-bearing and not just a word for the lookup. The crash window covers more than the org row: the create path also enqueues the org.upsert snapshot and the owner grant, and a crash between any two of those leaves work undone that nothing else will pick up. So every call — including one that finds an existing row — must re-assert the snapshot and the grant. Both are idempotent on the receiving side.

knownOrgID, when non-zero, is the org the INTENT already names (a PP-6 operator retry, or a resumed handshake). The implementation must reuse exactly that row rather than resolving one itself.

### `OrgProvisioner.OrgByID`

OrgByID reads back core's own row for the PP-3 read-back. found=false means the row is gone.

### `SyncProbe`

SyncProbe reports the delivery state of core's auth-sync events for an org.

It is how core establishes the AUTH half of PP-3's read-back without querying auth's tables. Auth applies the mirror row, the membership and the org/owner grant in ONE transaction per event, so an event that left the outbox successfully was materialized.

IT IS NOT A FULL POSITIVE READ-BACK, and the shortfall is named rather than hidden. What it cannot see: a membership or owner grant REMOVED after delivery, and anything about auth's state that core never sent. What it now does see, because getting this wrong would have been a false pass: an event that was marked dispatched WITH an error, i.e. auth PERMANENTLY REJECTED it. Before `Rejected` existed, such a row was simply "not pending" and the driver read it as success — the exact "absence of an error" reasoning PP-3 forbids.

The complete fix is an auth endpoint that positively affirms mirror+membership+owner-grant for an org. A2b's activation path performs that read-back on auth's own side and refuses with a retryable error, which is the backstop for what this probe cannot prove.

### `SyncProbe.SyncStateFor`

SyncStateFor reports whether events for the org are still awaiting delivery, and whether any were permanently rejected by auth.

### `SubjectProjection`

SubjectProjection is billing's side of PP-3's third read-back: the subject exists with state ACTIVE and a wallet row.

It is optional: with it nil the driver activates without this read-back, as the contract permits, and logs each activation, so the gap is visible in production rather than only in this comment.

### `SubjectProjection.Admissible`

Admissible reports whether the subject is projected and admissible.

### `Stats`

Stats counts one cycle's work, for logs and tests.

### `Driver`

Driver polls auth for actionable intents and drives each forward as the facts become durable. One cycle per RunOnce; the job calls it on a tick.

It is a POLLING driver rather than a synchronous call chain because the facts it waits on are produced by two other loops (the auth-sync dispatcher and, later, billing's consumer) and because a crash mid-handshake must be resumable from durable state alone. Every step is therefore derived from the intent's state plus a read-back, never from anything held in memory across cycles.

### `NewDriver`

NewDriver builds the driver. subjects may be nil.

### `Driver.SetClock`

SetClock overrides the driver's clock. Tests only.

### `Driver.Configured`

Configured reports whether the driver has everything it needs to run.

### `Driver.RunOnce`

RunOnce drives one cycle over the three actionable states, in handshake order so an intent created this cycle can reach ACTIVE in the same cycle once its outbox row has been dispatched.

- `return stats, fmt.Errorf("orgprovisioning: list %s: %w", step.state, err)`: Transient by construction: the client only returns an error for something a later cycle can retry. Stop the cycle rather than skipping ahead, so a persistent auth outage does not look like an empty queue.

### `Driver.step`

step applies one intent's handler, first closing out anything past its deadline.

- `if !intent.DeadlineAt.IsZero() && d.now().After(intent.DeadlineAt) {`: PP-5's deadline. Auth's own reaper is AUTHORITATIVE for this — it also revokes the keys — so this check is an early close, not the mechanism. It exists because the driver is about to spend work (an org insert, two read-backs) on an intent that is already dead, and because a FAILED(timeout) that auth's reaper has already applied is answered as a same-state no-op rather than an error.

### `Driver.handleRequested`

handleRequested is step 1 of the handshake: make the core org exist, then report PROVISIONED_CORE with both the numeric id and the minted subject.

- `stats.Skipped++`: We could not READ the org, which says nothing about whether it exists. End the cycle and let the next poll try again, exactly as handleProvisionedCore does with the same read.
- `stats.Skipped++`: The org row EXISTS but the work around it did not finish (the snapshot enqueue or the owner grant failed). PP-5 is explicit that a created core row awaiting its auth side stays in flight and alerts on AGE — it does not become FAILED(core_insert), which asserts that no row was written and that no wallet can exist (PP-7).

  Reporting core_insert here would be the PP-5a class of defect: a state that says the opposite of what happened, sending an operator looking for a missing row that is in fact present.
- `d.log.Error().Err(err).Str("intent_id", intent.ID).`: A synchronous insert failure is PP-5's FAILED(core_insert). No auth row was written (core is first), so no wallet exists either (PP-7).
- `return d.transition(ctx, intent, TransitionRequest{`: Both facts travel: they are what the later activation is checked against, and sending only the id would leave PP-3's read-back with nothing to compare public_ids to.

### `Driver.ensureOrg`

ensureOrg resolves the intent's org, reusing an existing one when the intent already names it.

The reuse branch is what makes an operator retry (PP-6) safe: a FAILED intent revived to REQUESTED still carries organization_id, and minting a second org for it would give one user two personal orgs whose public_ids can never be retired (BS-4/BS-5). It is also the mid-crash resume path for the window between the org insert and the PROVISIONED_CORE transition — there, organization_id is still unset, and idempotency comes from EnsurePersonalOrg being keyed on the intent id.

- `if _, found, err := d.orgs.OrgByID(ctx, intent.OrganizationID); err != nil {`: Confirm the named row still exists BEFORE handing it to the provisioner, so "core no longer has it" is reported as itself rather than as whatever the reconcile happens to fail with.
- `return OrgView{}, false, fmt.Errorf("%w: intent %s, organization %d: %w",`: Transient, and explicitly NOT core_insert — see ErrOrgReadFailed.
- `return OrgView{}, false, fmt.Errorf("intent %s names organization %d, which core does not have",`: The intent names an org core no longer has. Re-creating would mint a second public_id for an intent that already committed to one, so this is a hard failure rather than a silent re-mint.
- `view, err := d.orgs.EnsurePersonalOrg(ctx, intent.ID, intent.OwnerUserID, intent.OrganizationID)`: One call for both the create and the resume path. The provisioner RECONCILES on every call — re-asserting the org.upsert snapshot and the owner grant — so a crash anywhere in the original create is repaired here rather than leaving the auth side permanently short of the facts it needs to satisfy PP-3.

### `Driver.handleProvisionedCore`

handleProvisionedCore is step 4: read back both views and, when they agree, advance to PROVISIONED_BOTH.

- `return d.notAdmissible(ctx, intent, stats, "core organization row is missing")`: The org that was reported as created is gone. Not admissible, and not something a retry fixes.
- `d.log.Error().`: PP-3's hard stop. This is the exact corruption BS-3 exists to prevent: two views disagreeing about which org a key will bill.
- `pending, rejected, err := d.syncState(ctx, intent.OrganizationID)`: The auth-side half of the read-back. See SyncProbe for exactly what this establishes and what it does not.
- `d.log.Error().`: PP-5: "auth rejects the org (e.g. owner_floor 409) -> permanent rejection recorded in the outbox -> FAILED(auth_permanent) -> PAGE". A fresh personal org cannot legitimately violate the owner floor, so this is a bug, not load.

  This branch is why SyncProbe reports `rejected` separately from `pending`: a permanently-rejected event is marked dispatched, so it is NOT pending, and treating "not pending" as success would advance the intent to PROVISIONED_BOTH on an auth side that never received the org.
- `stats.Skipped++`: Not a failure: PP-5 says a stuck outbox keeps the intent in PROVISIONED_CORE and alerts on AGE, which auth's deadline covers.

### `Driver.handleProvisionedBoth`

handleProvisionedBoth is step 5: activate once billing's projection exists.

- `if view.Archived {`: Re-checked here and not only at PROVISIONED_CORE: an org can be archived between the two steps, and activating a key against a non-admissible subject is exactly what BLOCKED exists for.
- `stats.Skipped++`: Billing unreachable: PP-5 keeps the intent in PROVISIONED_BOTH and alerts on age. The key stays 503, which is the honest answer.

### `Driver.syncState`

- `return false, false, nil`: Unwired: treat the backlog as drained. Honest for a deployment without the probe, and auth's own activation read-back is the backstop that keeps a premature PROVISIONED_BOTH from becoming a premature ACTIVE. Wire ordering makes this unreachable in the real graph — the outbox repository always implements it.

### `Driver.subjectAdmissible`

subjectAdmissible reports (admissible, known, err). known=false means there is no projection to consult, which the contract makes vacuously passing.

- `d.log.Warn().`: PP-3 gates activation on THREE positive read-backs; this is the third, and no projection is wired to read it from. The contract permits that, but it does mean a key can reach ACTIVE with no confirmed wallet — so it is logged PER ACTIVATION, with the subject, not once per process. An auditor asking "which credentials were activated without a billing read-back?" needs one line per credential, not one line per boot.

### `Driver.notAdmissible`

notAdmissible closes an intent whose subject cannot be billed, choosing the state the transition table actually admits from where the intent is.

The two differ, and the difference is the contract's, not a convenience: §2.2 reaches BLOCKED only from PROVISIONED_BOTH and ACTIVE, because BLOCKED means "provisioning COMPLETED but the subject is not admissible". From PROVISIONED_CORE nothing has completed, so the only legal edge is FAILED — and FAILED(subject_not_admissible) is the better outcome anyway: it does not revoke the key (billingcontract.ProvisioningRevokesKey is reason-sensitive), so an operator who un-archives the org can retry the intent back to REQUESTED under PP-6 and the user's key survives it.

From PROVISIONED_BOTH, BLOCKED is both legal and required: the key is about to be bound to a subject that will never admit it, and PP-7a says such a key must be revoked rather than left answering 403 forever.

### `Driver.transition`

transition validates the command locally, sends it, and classifies the response. Local validation is not redundant with auth's: it turns a driver bug into a log line and a skipped intent instead of a 422 that the outbox records as a permanent rejection.

- `stats.Conflicts++`: Someone else advanced it. Re-read next cycle; never blind-retry.
- `stats.PermanentDrops++`: A command auth's state machine forbids. Retrying reproduces it forever, and it means the driver's view of the state machine disagrees with auth's — which is a bug to page on, not a retry.
- `stats.PermanentDrops++`: PP-3's hard stop, reported by auth this time. Do not retry the same command and do not attempt to "correct" it: the whole point is that two views disagree about which org a key will bill.
- `return fmt.Errorf("orgprovisioning: transition %s -> %s: %w", intent.State, req.State, err)`: Transient. Fail the cycle so the next tick resumes from the same intent rather than marching past it.

### `Driver.quarantine`

quarantine moves an intent whose command auth permanently refused into a durable FAILED state, so the driver stops re-sending it every cycle.

WHY THIS EXISTS. Logging "permanent drop" and returning nil left the intent in its actionable state: the next poll listed it again, rebuilt the same command, and got the same refusal — forever, every interval, paging every time. A drop that is only a log line and a counter is not a drop.

FAILED is legal from all three polled states, so the escalation itself cannot be refused for being illegal. If it IS refused anyway (auth's table and core's have diverged in some further way), the recursion guard below stops after one attempt and the intent is left for auth's deadline reaper, which will close it as FAILED(timeout) within the provisioning deadline. That is a worse outcome than a precise reason but a bounded one.

It deliberately does NOT reuse `transition`'s success path accounting: the escalation is bookkeeping about a failure, not progress.

- `return nil`: Already terminal-for-retry; nothing to escalate to. Guards against a quarantine of a quarantine.
- `d.log.Error().Err(err).`: Not escalated to a cycle failure: the ORIGINAL problem was permanent, and failing the cycle here would block every other intent behind a bug that only affects this one.

## provisioner.go

### `OrgServiceProvisioner`

OrgServiceProvisioner adapts the organization service onto OrgProvisioner.

It lives here rather than in infra because it touches nothing outside the domain: the org service already owns creation, the public_id mint and the owner grant. Keeping it domain-side also means the driver's port stays narrow — two methods — instead of the driver depending on the whole organization service surface.

### `OrgServiceProvisioner.EnsurePersonalOrg`

EnsurePersonalOrg delegates to the org service, whose idempotency keys are the intent-named org, then the intent-derived slug, then the owner's existing personal org (see organization/personal_org.go).

It translates the domain's ErrPersonalOrgIncomplete into the driver's ErrOrgIncomplete so the driver can tell "no row exists" from "the row exists but its sync work did not finish" — the two demand opposite handling under PP-5.

### `OrgServiceProvisioner.OrgByID`

OrgByID reads core's own row for PP-3's read-back.

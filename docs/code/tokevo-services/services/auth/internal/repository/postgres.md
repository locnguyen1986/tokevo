# tokevo-services/services/auth/internal/repository/postgres

## admin_seed.go

### `Store.EnsurePlatformOwnerByEmail`

EnsurePlatformOwnerByEmail grants the platform/owner system role to every non-deleted user whose verified address is email (case-insensitive). An unverified address proves nothing about who holds the account. Used by the SYSTEM_ADMIN_EMAIL startup seed so allowlisted operators hold a real RBAC assignment in the authoritative store, not just the env-list bypass.

Owner (not Admin) keeps the owner-floor invariant satisfiable from a cold start: platform Owner and Admin grant the same permissions, but the floor counts owner-capable grants, so seeding Owner can never deadlock a fresh deployment (same reasoning as the historical core-side seed).

Matching by email may return several user rows — duplicate accounts from the pre-consolidation identity-sync era share an email. All of them get the grant so admin standing survives whichever row a session resolves to.

Returns the number of users that received a new grant. Users that already hold a platform owner/admin assignment are skipped (idempotent re-runs).

### `Store.EnsurePlatformOwnerByUserID`

EnsurePlatformOwnerByUserID grants the platform/owner system role to exactly one user, through the same audited RBAC write path the SYSTEM_ADMIN_EMAIL seed uses. Unlike that seed it requires a DURABLE Owner assignment: a platform Admin is not an Owner and still receives the grant, and an Owner assignment with an expiry is made permanent (Assign upserts the platform row with expires_at cleared), because the caller records a permanent outcome on the strength of it. It reports whether an assignment was written. The operator CLI (bootstrap-admin and set-password --platform-owner) uses it, always with an ID resolved by the provisioning store, never an email.

### `Store.EnsurePlatformOwnerTx`

EnsurePlatformOwnerTx is EnsurePlatformOwnerByUserID inside the caller's transaction: the exact durable-Owner check and, when needed, AssignTx (the audited write with its version bump), committed with the caller's other writes.

### `Store.systemRoleID`

systemRoleID resolves a system role by (scope_kind, name). Catalog rows are seeded by the schema; a missing role means the store predates the seed, which is a deployment error worth surfacing loudly.

### `systemRoleIDOn`

systemRoleIDOn is systemRoleID through a pool or a transaction.

### `hasDurablePlatformRole`

hasDurablePlatformRole reports whether the principal holds a platform-scope assignment of exactly roleID with no expiry.

### `Store.hasPlatformOwnerOrAdmin`

hasPlatformOwnerOrAdmin reports whether the principal already holds a live platform-scope owner or admin assignment. Both roles grant the identical permission set at platform scope, so either satisfies the seed.

## apikey_agent.go

Agent classification persistence.

SetAPIKeyAgent is the ONE write. It is a compare-and-set on agent_revision so two owners' tabs cannot silently overwrite each other: the caller names the revision it read, and a row that has moved on matches nothing. The audit row is written by trigger from the updated key, so this statement and the mint statement leave the same trail without a second INSERT here.

The WHERE deliberately touches only the columns the edit is about. Payer, class, team binding, disabled_at and expires_at are neither read nor written, so a classification edit can never revive a revoked key (excluded by the predicate), enable a disabled one, or move a binding.

### `Store.SetAPIKeyAgent`

SetAPIKeyAgent updates only the agent classification of a LIVE key whose current agent_revision equals expectedRevision. Empty agentType clears the assignment (Unassigned). ok=false means no row matched: the key is missing, revoked, or its revision moved; the caller re-reads to tell which.

- `return apikey.Key{}, false, nil`: Same reason as BindAPIKey: a non-UUID cannot use the primary key and would raise 22P02 instead of "no such key".

### `AgentKeyView`

AgentKeyView is one key of an organization as the Agents projection sees it: enough to count linked keys and owners per agent and, for a caller who is separately authorized, to name the key and its owner. No hash, no secret, no prefix/suffix.

### `Store.ListOrganizationAgentKeys`

ListOrganizationAgentKeys returns every key BOUND to the organization (organization_id = orgID), classified or not, with its owner's identity. Revoked keys are included so a caller can distinguish "assigned on a dead key" from "no key": the projection decides what to show. Service-account keys have no user owner and read OwnerUserID 0.

### `Store.ListUserAgentKeys`

ListUserAgentKeys returns the caller's own keys bound to the organization, the "me" projection. Ownership is the predicate, so nothing here can reach a colleague's key.

### `AgentIdentityView`

AgentIdentityView is one agent identity that has EVER been assigned in an organization, with the most recent label it carried. It is how a retired custom agent (usage recorded, no current key) keeps its name.

### `Store.ListOrganizationAgentIdentities`

The audit rows are read by organization because this projection IS an organization view. An unbound key (legacy, or pending provisioning) has no organization, so its audit rows carry NULL and stay outside every organization's history; such keys cannot be classified through SetAgent (RequireBoundForMutation), and a pending key classified at mint surfaces through its own row once the intent activates and binds the organization. ListOrganizationAgentIdentities reads the assignment audit for every identity the organization has used, newest label first per identity.

## apikey_allowed_ips.go

### `allowedIPsValue`

A nil slice would be written as NULL, which the column refuses.

### `splitAllowedIPs`

Reads go through `array_to_string`, because `database/sql` cannot scan a Postgres array. An address never contains a comma.

## apikey_attributed_team.go

### `attributedTeamSQL`

attributedTeamSQL is the ONE expression that answers "which team do requests through this key attribute to right now". It is used verbatim by ValidateAPIKey (where the answer travels into the delegation claim) and by apiKeyColumns (where the same answer is reported back to the owner as attributed_team_id), so a key listing can never disagree with what the gateway will do on the next request.

An explicit default_team_id (chosen at creation, immutable) always wins. A personal inference key minted WITHOUT one — every key that existed before team selection was offered — derives its team on every read: the owner's lowest-numbered team in the key's OWN organization, under exactly the membership predicates defaultTeamMembershipQuery applies to an explicit team. Read-side only: nothing is written back to api_keys, so the immutability trigger never fires and no live key has to be reissued.

Scoped to the key's organization_id, never the active-org fallback: a user on teams in two orgs must not have an org-A key attributed to an org-B team. ORDER BY scope_id makes the pick deterministic across requests.

Eligibility mirrors ck_api_keys_default_team so a derived team is applied only where an explicit one could have been stored: personal, no service account, no container team, bound to an org with a payer, inference class.

Semantics differ from the explicit path on purpose: losing the derived team MOVES attribution (to the next team, or to unattributed) rather than refusing the key, because nothing was ever promised — ValidateAPIKey's live-authority CASE stays keyed on default_team_id, so derivation can never produce ErrDefaultTeamUnavailable.

ONLY FOR KEYS THAT PREDATE THE QUESTION. Every creation path now asks for a team, and "no team attribution" is one of the answers, so on a key minted after rbac_meta.team_derivation_cutoff a NULL means the owner declined — and deriving anyway would override that. It is not merely a reporting choice being overridden: the team travels into the delegation claim, and core selects team rate-limit buckets and shared team budgets from it, so a declined team would opt the key into an allocation it can be throttled by. A NULL cutoff disables the check, which is the behaviour before the cutoff existed.

alias is the name the api_keys row goes by in the enclosing statement ("k" in ValidateAPIKey, "api_keys" in the shared projection, which is also what an unaliased INSERT/UPDATE ... RETURNING resolves).

- `` return strings.ReplaceAll(`COALESCE(K.team_id, K.default_team_id, ``: An agent key's container team (immutable) comes first: it is the team that owns the agent, and the only team such a key can have.

## apikey_binding.go

Store methods for the API-key → org binding and the personal-org provisioning intent (ee/docs/billing-subject-contract.md §2–§3).

They live in their own file rather than in store.go for the ordinary reason: store.go is already far past the size where a reader can hold it in their head, and these methods form one coherent subsystem.

### `Store.organizationPublicID`

organizationPublicID resolves an org's mirrored public_id — the canonical billing subject (BS-1). Returns ("", nil) when the org id is zero or the mirror row has not arrived yet, so a caller can distinguish "no subject" from "lookup failed" without either becoming a request failure.

The mirror can legitimately lag: it is written by core's auth-sync outbox. A caller that needs the subject to exist (a mint) must treat the empty answer as a refusal; a caller that merely reports it (an identity lookup) treats it as unbound.

- `var publicID string`: archived_at is filtered as well as deleted_at. An archived org refuses both paid and free admission (contract §1.3), so binding a NEW key to one would mint a credential that cannot serve anything — and PB-2 makes that binding permanent, so the key could never be repaired.

### `Store.ResolveOrgBinding`

ResolveOrgBinding returns the billing subject for an org the caller is about to be bound to. It is the single place a mint turns a numeric org id into a payer, so the BS-2 shape check happens once.

An unresolvable org is an error, not an empty subject: minting a key that claims to be bound to an org with no known public_id would produce a principal that is bound for RBAC and unbound for billing — a state PB-12 has no name for and PB-9 would answer 503 on forever.

### `ErrOrgSubjectUnresolved`

ErrOrgSubjectUnresolved is returned when an org exists as a numeric id but its mirrored public_id (the billing subject) cannot be read — typically because core's auth-sync outbox has not delivered the org yet, or because the org is archived and therefore not admissible as a payer.

### `ErrOrgSubjectMalformed`

ErrOrgSubjectMalformed is returned when a value offered as a billing subject is not of the canonical form (BS-1). Distinct from Unresolved: this one can never become valid by retrying.

### `Store.BindAPIKey`

BindAPIKey writes the binding on a currently-unbound key. It is the ONLY write path for api_keys.organization_id / billing_subject_id after the insert, and it is deliberately conditional on the key still being unbound.

The `organization_id IS NULL AND billing_subject_id IS NULL` predicate is what makes this safe under concurrency: two racing binds to different orgs cannot both win, and the loser is reported as a conflict rather than silently overwriting a payer. The immutability TRIGGER in the schema is the backstop for everything that does not come through here (a repair script, a future admin surface, a mistaken migration).

ok=false means no unbound live key matched. The caller re-reads to decide whether that is "already bound" (ErrBindingImmutable), "revoked", or "gone".

- `return apikey.Key{}, false, ErrOrgSubjectMalformed`: Defence in depth against the caller: the DB's shape CHECK would refuse this too, but a constraint violation surfaces as a 500 while this is a precise refusal.
- `return apikey.Key{}, false, nil`: `id = $1::uuid` cannot use the primary-key index unless the value really is a UUID, and a malformed one would raise 22P02 rather than returning no rows. Parse first so a bad id is "no such key".

### `Store.RevokeAPIKeysForOrganization`

RevokeAPIKeysForOrganization terminally revokes every live key bound to the org and returns how many it revoked. This is the EXPLICIT revocation path Q8 requires: the fail-closed FK (ON DELETE RESTRICT) refuses to delete an org while any key still points at it, and this is what makes the delete legal again.

Revocation, not un-binding. Un-binding is what the old ON DELETE SET NULL did, and it silently converted a paying org's keys into free-tier keys (contract BS-8's "known violation"). A revoked key stops working, which is the honest outcome of deleting the org that paid for it, and PB-2 means the binding survives on the row for audit.

Idempotent: an already-revoked key is not matched, so a redelivered call revokes nothing and reports 0. Callers use that to poll for "all clear" before deleting the org row.

Bound to ORGANIZATION_ID, not to billing_subject_id: the FK that blocks the delete is on the numeric column, so this must clear exactly the rows that FK sees. A subject-based query would miss a key bound before the subject snapshot column existed and leave the delete permanently refused.

- `tx, err := s.db.BeginTx(ctx, nil)`: RETURNING the ids rather than only the row count, because the audit trail has to name the individual credentials. An aggregate "revoked: 7" cannot answer the question an investigation actually asks — WHICH keys did this org's deletion kill — and correlating by revoked_at afterwards is inference, not audit: an owner revoking their own key in the same second is indistinguishable from one this path killed.

  Wrapped in an EXPLICIT transaction so collect-then-check precedes the commit. Run as a bare statement, the UPDATE commits as soon as the server finishes it, and a later Scan or rows.Err failure would then return an error for a revocation that DID happen — with the ids lost, so no audit row is ever written for them. A retry cannot repair that: the endpoint is idempotent, so the second call matches nothing, reports 0, and the keys it actually killed stay unaudited forever. Inside a transaction the same failure rolls the revocation back, and the retry redoes it properly.
- `s.recordAPIKeyRevocations(ctx, orgID, "organization_deleted", revoked)`: Audited after the commit, matching the provisioning path: the revocation is the fact that must survive, and recordAudit is best-effort by contract, so an audit failure must not undo it.

### `revokedKeyRecord`

revokedKeyRecord is one credential a bulk revocation terminated, carrying the facts the audit row needs. The binding is captured because it survives revocation (PB-2) and is the only thing that says who was paying.

### `revokedKeyRecord.UserID`

UserID is 0 for an agent's key, which has no owner.

### `Store.recordAPIKeyRevocations`

recordAPIKeyRevocations appends ONE audit row per revoked key, plus a summary row, for a bulk revocation.

Per-key rows are the requirement, not a nicety: revocation driven by an org deletion or a failed provisioning intent is a financially-relevant action on a specific credential, and an aggregate count cannot establish which credentials it touched.

One batched INSERT rather than N calls to recordAudit: the row count is unbounded (an org may hold many keys) and this runs on an operator path where a per-key round trip would turn a fast revocation into a slow one. It keeps recordAudit's best-effort contract — the revocation has already committed, so a failed audit write is logged rather than propagated, and the caller is not failed for it.

target_kind/target_id stay org-scoped so "what did deleting org N kill" is a single indexed query; the key id lives in `after` because api_keys.id is a UUID and rbac_audit_log.target_id is a bigint.

- `s.recordAudit(ctx, auditEntry{`: The summary row stays: it is what an operator watching the endpoint reads, and it records the count even if the per-key insert above failed.

### `Store.CountLiveAPIKeysForOrganization`

CountLiveAPIKeysForOrganization reports how many live keys still block an org deletion. Exposed so the deletion flow can report "N keys must be revoked first" instead of surfacing a raw FK violation, and so an operator can check before pulling the trigger.

### `Store.EnsureLiveProvisioningIntent`

EnsureLiveProvisioningIntent returns the caller's live intent, creating one if none exists. It is the PP-4 convergence point: two concurrent first-key creations by the same zero-org user MUST end up on ONE intent (and therefore one personal org), never two.

Convergence is enforced by the partial unique index uq_auth_org_prov_anchor_per_user, not by a read-then-write: the loser of the race gets a unique violation and re-reads the winner's row. A check-then-insert would leave the window that produces two personal orgs for one user, which is unrecoverable — BS-4/BS-5 forbid retiring either public_id.

- `if revived, ok, err := s.reviveOrgBearingIntent(ctx, userID, deadline); err != nil {`: REVIVE an org-bearing intent rather than starting a rival one.

  This is the durable half of PP-4. The live-intent index only guarantees "one in flight now", so a FAILED intent that had already caused core to mint an org used to leave the door open: the next key creation saw no live intent, created a fresh REQUESTED one, and core minted a SECOND personal org for the same user — unrecoverable, since BS-4/BS-5 forbid retiring either public_id.

  Reviving also resets the deadline, which matters most for exactly the intent most likely to be here: a FAILED(timeout) one, whose stored deadline is by definition in the past.
- `if existing, ok, err := s.convergeOnAnchoredIntent(ctx, userID); err != nil {`: A revival MISS is not permission to create. Falling straight through to the INSERT was the remaining way to end up with a rival intent: the CAS misses whenever a concurrent writer has just made the org-bearing intent live or ACTIVE, and the insert then created a second intent — which, while it can never acquire an org (the durable anchor forbids that), does get a PENDING KEY minted against it. That key waits on an intent nobody will ever drive, so it 503s until the reaper revokes it, for a user whose personal org already exists.

  So converge before creating anything, and only create when the user truly has no anchored intent at all.
- `existing, ok, ferr := s.convergeOnAnchoredIntent(ctx, userID)`: Lost the race on the ANCHOR. The winner's row is the one true intent for this user, and it is found by the SAME convergence the CAS miss uses — which is the point: this path used to re-read only the LIVE intent, so an ACTIVE org-bearing winner (whose org exists and is usable) came back as a bare conflict. The caller then retried into the same wall instead of binding to the org it already had.
- `return orgprovisioning.Intent{}, orgprovisioning.ErrVersionConflict`: The anchor fired but nothing anchored is visible: the winner left the index's predicate between the two statements — legitimate, and very tight. Report the conflict rather than inserting a second intent.

### `Store.convergeOnAnchoredIntent`

convergeOnAnchoredIntent answers "which intent does the anchor say this user already has", and is the ONE answer every anchor conflict converges on.

Order is load-bearing: LIVE first, then org-bearing. A live intent is the one a caller can attach a key to, so it wins when both descriptions could apply; an org-bearing ACTIVE one means the personal org already exists, which the caller turns into a BINDING rather than a parked key.

ok=false with a nil error means the user has NO anchored intent and a create is legitimate. That is the only case in which anything new may be inserted.

Every site that can take the combined anchor's unique violation routes through here — the revival CAS miss, the fresh INSERT's 23505, and a transition that would drag a second row into the anchor's predicate. They used to answer differently (one re-read the org-bearing intent, one re-read only the live one, one surfaced a raw constraint violation), which meant the same collision produced a bind, a retryable conflict or a 500 depending on which statement happened to lose.

- `return existing, true, nil`: Raced into liveness after the live read above. Same answer.
- `return existing, true, nil`: The personal org already exists and is usable. Returned as-is so the caller BINDS to it instead of parking a key — see requestPersonalOrg.
- `return orgprovisioning.Intent{}, false, orgprovisioning.ErrVersionConflict`: Org-bearing, not live, not ACTIVE — a revival candidate, so the CAS should have matched it. Something moved between the two statements. Report a retryable conflict rather than inventing a rival.

### `Store.anchorConflict`

anchorConflict turns a combined-anchor unique violation on a path that CANNOT converge into a conflict that NAMES the survivor.

A transition is such a path: its result is "what happened to the intent you asked about", so it must not hand back a different one. What it can do is stop reporting the collision as a raw constraint violation (a 500 that reads like a bug in auth) and report the retryable conflict the caller can act on — which is what the reachable case actually is. An operator retry (PP-6) of an org-LESS terminal intent is legal for a user whose only intent is that one, and refused for a user who has since started another: reviving it would make two anchored intents, and the anchor is what stops that.

### `Store.reviveOrgBearingIntent`

reviveOrgBearingIntent returns a non-live intent that already owns an organization to REQUESTED with a fresh deadline, so the user's next key attaches to the org core already minted for them.

CONCURRENCY. `SELECT ... FOR UPDATE` in the subquery is what makes this a compare-and-set, and it is sufficient on its own: after waiting on a concurrent writer's lock, PostgreSQL re-evaluates the locked row against the subquery's predicate via EvalPlanQual, so a row that has since become live or ACTIVE no longer matches and the outer UPDATE touches nothing.

One step of that argument leans on a constraint rather than on the statement, so it is worth naming: a locking scan whose EPQ recheck rejects a row may in general go on to consider the NEXT candidate, which would defeat the CAS by reviving some other row. It cannot here, because uq_auth_org_prov_anchor_per_user (one org-bearing intent per user, ever) means the subquery's scan has at most one candidate for a given owner_user_id. The plan makes this explicit — the InitPlan's LockRows sits directly on an index scan of that very index — so "no other candidate exists" is enforced by the schema, not hoped for.

The repeated predicate on the outer UPDATE is DEFENCE IN DEPTH, not an independent requirement — it costs nothing and states the invariant where a reader of the UPDATE will see it. (Each half was measured against a real Postgres on its own: both fix the race, and both tests below still pass with either one removed. Neither passes with both removed.)

What was actually broken before was the absence of BOTH: the state test sat in an uncorrelated scalar subquery with no locking clause, already evaluated by the time the outer UPDATE acquired its lock, so the waiter re-checked only `id = <that id>` and clobbered whatever the winner had just set.

The loser matches no row, returns ok=false, and the caller re-reads rather than creating a rival intent.

TWO oracles pin this, because the damage has two shapes and only one of them is visible in `state`:

- TestRevivalRacesConcurrentProgression — the winner ADVANCES the intent, so the loser's write is visible as a state regression (ACTIVE dragged back to REQUESTED, deadline reset).
- TestConcurrentRevivalsBumpStateVersionOnce — the winner performs the REVIVAL ITSELF, so both writers write the same `state` and the only evidence of a second write is a state_version bumped TWICE and a last-writer-wins deadline_at. That matters beyond tidiness: state_version is the CAS token TransitionProvisioningIntent conditions on, so a spurious bump invalidates the version a concurrent driver is holding and turns its next legal transition into a conflict.

Both fail against the pre-fix query.

`failure_reason = NULL` is required by ck_auth_org_prov_reason_matches_state (a live state must carry no reason) and is also correct: the intent is no longer failed.

- `return orgprovisioning.Intent{}, false, nil`: The revived row re-enters the anchor's predicate, so this UPDATE can in principle take the anchor's unique violation too. Reported as a MISS so the caller runs the same convergence a CAS miss does, rather than surfacing a constraint violation from a statement whose whole job is "reuse what already exists".

### `Store.findOrgBearingIntent`

findOrgBearingIntent returns the user's single intent that owns an organization, in whatever state it is. The durable anchor index (uq_auth_org_prov_anchor_per_user) guarantees there is at most one, which is what lets this answer "does this user already have a personal org?" without ambiguity.

### `Store.FindProvisioningIntent`

FindProvisioningIntent reads one intent by id.

- `if _, err := uuid.Parse(id); err != nil {`: Parse before casting: `id = $1::uuid` uses the primary key, but a malformed value would raise 22P02 instead of reporting "not found", turning a caller's typo into a 500.

### `Store.ListProvisioningIntentsByState`

ListProvisioningIntentsByState returns intents in one state, oldest deadline first. This is the seam core polls to find work: "which intents are REQUESTED and therefore need an org created".

### `Store.TransitionProvisioningIntent`

TransitionProvisioningIntent applies one validated transition and, as part of the SAME transaction, performs the state's side effect on the keys that reference the intent:

- ACTIVE  → write the binding on every unbound key of this intent (PP-3);
- BLOCKED / ABANDONED → revoke every live key of this intent (PP-7a).

One transaction is load-bearing in both directions. If the activation committed without the binding, the keys would stay pending_org while the intent claimed ACTIVE — a key that is permanently 503 and an intent nobody will look at again. If the revocation committed without the state change, the reverse: keys dead, intent live, and the reaper would try again forever.

The state-machine check itself is NOT here; it is in the domain (orgprovisioning.Validate) and runs before this call, so an illegal transition never has to be told apart from a constraint violation afterwards. What IS here is the conditional on state_version, which is what makes a redelivered command a no-op.

- `_ = tx.Rollback()`: A transition can move a row INTO the anchor's predicate: PP-6's operator retry takes an org-LESS terminal intent back to REQUESTED, and that is refused when the user has meanwhile acquired another anchored intent. Roll back first — the transaction is aborted, so the convergence read has to run outside it — then report a conflict naming the survivor instead of a raw 23505.
- `var revokedByIntent []revokedKeyRecord`: Collected inside the transaction, audited after it commits.
- `` if _, err := tx.ExecContext(ctx, ` ``: Only UNBOUND keys are touched. A key already bound (e.g. a redelivered activation that landed after a version bump) is left alone, which is PB-2 holding even on the repair path.
- `var mismatched int64`: POST-BINDING VERIFICATION, stated as the invariant rather than as a row count: after activation, EVERY live key of this intent must carry EXACTLY the activated org and subject.

  Counting "rows still lacking a subject" was too weak. It caught the half-populated row the binding UPDATE skips, but it passed a key already bound to a DIFFERENT payer — which the insert-only intent link now prevents, but which this check must not depend on. Asserting the end state instead means any route to a wrong payer inside the intent's key set aborts the activation rather than being blessed by it.
- `` rows, err := tx.QueryContext(ctx, ` ``: RETURNING the ids for the same reason RevokeAPIKeysForOrganization does: the audit trail must name the credentials a closed intent killed, not just count them. Collected inside the transaction and written after the commit, so an audit failure cannot roll back a revocation that has to happen.
- `s.recordAPIKeyRevocations(ctx, updated.OrganizationID,`: One row per credential the closed intent killed. The reason carries the intent's own failure reason, so an investigation can tell a timeout sweep apart from a BLOCKED subject without joining back to the intent.

### `verifyActivationReadBack`

verifyActivationReadBack is PP-3's "positive read-back of both views" on the auth side, performed inside the activation transaction.

PP-3 names FOUR facts, and before this only the first two were checked:

1. the organizations mirror row exists and is admissible (not deleted, not archived);
2. its public_id EQUALS the subject the intent recorded;
3. the intent owner holds an ACTIVE OWNER MEMBERSHIP of that org;
4. the org/owner RBAC ASSIGNMENT exists for them.

(3) and (4) are the half that makes "the auth view is complete" mean anything. Without them, activation would bless an org whose mirror row had arrived while the membership and RBAC grant — written by the same outbox event, but separate rows — had not, handing the user a usable key for an org they cannot actually act in.

Every row read here is locked FOR SHARE, and the locks are held to COMMIT because we are inside the activation transaction. That is what makes the facts STABLE rather than merely observed: a concurrent archive, membership removal or grant revocation blocks until activation finishes, instead of landing between the check and the binding write.

The distinction in the errors matters to the caller. A public_id disagreement is PP-3's `public_id_divergence` — a P1 that must never be retried. Missing membership or grant is an incomplete view, which the outbox will most likely complete on its own, so it is reported as retryable.

### `rowQuerier`

rowQuerier is the sliver of \*sql.DB / \*sql.Tx the key INSERT needs, so one statement serves both the pooled mint and the transactional one.

### `readBackOwnerView`

readBackOwnerView checks PP-3's four facts about an org and its owner, with every row locked FOR SHARE.

It takes a \*sql.Tx rather than a rowQuerier ON PURPOSE. Both callers — the activation that writes immutable bindings, and the mint that inserts a bound key — need the facts to be STABLE THROUGH THEIR OWN COMMIT, not merely observed at some earlier instant, and a share lock only lasts as long as the transaction holding it. Accepting the pool here would compile, would look identical at the call site, and would silently downgrade the guarantee to "true a moment ago" — which is exactly the invalidation window that made a permanently-unusable immutable binding possible.

- `return fmt.Errorf("%w: no admissible organizations mirror row for org %d",`: No admissible mirror row: either it has not arrived yet, or the org was archived/deleted. The second case is PP-5's BLOCKED territory and the caller decides; from here both read as "the auth view is not usable".
- `return fmt.Errorf("%w: org %d mirrors %q, expected %q",`: The corruption BS-3 exists to prevent. Never retryable.
- `var membershipID int64`: Plain SELECT ... FOR SHARE rather than SELECT EXISTS(... FOR SHARE): a locking clause inside an EXISTS sub-select does not reliably lock the candidate row, and an unlocked check is exactly what this function exists to avoid. Absence surfaces as ErrNoRows.
- `definitionIDs, err := lockOrgOwnerRoleDefinitions(ctx, tx)`: FACT 4 — the org/owner grant — takes TWO locks, in this order: the ROLE DEFINITION first, then the ASSIGNMENT that references it.

  Locking only the assignment (which is what `FOR SHARE OF a` on the joined query did) does not lock the whole fact. What makes that row an ORG/OWNER grant is rd.name and rd.scope_kind, and both are mutable: UpdateRole can rename, DeleteRole can remove the definition and let the FK cascade take the assignment with it. Either can commit between the read-back and this transaction's commit, which is the same invalidation window in a different row — and the binding written against it is immutable.

  The earlier justification for not locking it ("it would serialize every activation against one shared catalog row") does not hold: these are SHARE locks, so concurrent activations and mints do not conflict with each other. Only a writer that actually mutates the role definition waits, and waiting is precisely what it should do.

  DEFINITION BEFORE ASSIGNMENT is not arbitrary — it is the order every writer in this store already uses, so this cannot deadlock against them:

  - org_sync and admin_seed resolve the role definition and then write the membership/assignment;
  - Assign validates the definition's scope_kind and then upserts the assignment;
  - DeleteRole writes the definition and reaches the assignment only through the FK cascade (parent first, then child);
  - RemoveOwner's owner-floor check locks assignments (FOR UPDATE OF a) and takes NO definition lock at all.

  No path acquires an assignment lock and then a definition lock, and two concurrent read-backs hold only shared locks, which do not conflict.
- `return fmt.Errorf("%w: no org/owner role definition exists to grant ownership of org %d",`: The catalog row the schema seeds is gone. Reported as an incomplete view rather than "no grant": the user's assignment may be perfectly intact, and the operator fix is to the catalog.
- `var assignmentID int64`: principal_id is a TEXT column, so the numeric user id is formatted in Go. Passing an int64 and casting in SQL fails at the driver: pgx has no encode plan from int64 to text (OID 25).

  The role_id is matched against the ids just LOCKED rather than against a fresh sub-select on the same predicate. Under READ COMMITTED each statement takes a new snapshot, so a sub-select could match a definition committed after the lock above — an unlocked row, and therefore one that could still be renamed before this transaction commits.

### `lockOrgOwnerRoleDefinitions`

lockOrgOwnerRoleDefinitions share-locks every role definition that could make an assignment an org/owner grant, and returns their ids.

The predicate is deliberately the same one the joined query used (scope_kind and name only, no organization_id filter), so this changes what is LOCKED without changing what COUNTS as ownership. Ordered by id so that two callers take the locks in the same sequence — irrelevant while both are shared, and free insurance if a future caller ever needs FOR UPDATE here.

### `Store.CreateAPIKeyVerifyingOwnerView`

CreateAPIKeyVerifyingOwnerView mints a key bound to an already-provisioned personal org, re-proving PP-3's four facts and writing the row in ONE transaction under the LOCKING read-back.

Activation proved those facts once, but "once" is not "still": between activation and this mint the org may have been archived, the owner's membership removed, or their owner grant revoked. The binding written here is IMMUTABLE (PB-2), so a key minted against a stale fact can never be repaired — the user owns a permanently unusable credential bound to an org they no longer belong to.

WHY ONE TRANSACTION, and why locking. Checking first and inserting afterwards — even microseconds afterwards, on the same connection — leaves an INVALIDATION WINDOW: the check passes, the archive/removal/revocation commits, and the INSERT then writes a permanent binding to facts that stopped being true while it was in flight. Proving them under FOR SHARE inside the transaction that does the INSERT closes it by construction. There is no interleaving left to get right: a concurrent invalidation either commits BEFORE the read-back (which then sees it and refuses) or BLOCKS on the share locks until this transaction commits.

The cost is that org-administration rows are share-locked for the duration of one INSERT. That is confined to this path — the ordinary membership-resolved mint still goes through CreateAPIKey and locks nothing — and this path only runs while a user's personal-org membership is invisible to sole-org resolution, which is rare and transient.

On any failure NOTHING is written: the transaction rolls back, so the refusal costs the caller a generated secret that never became a credential.

- `return apikey.Key{}, fmt.Errorf("%w: org %d / user %d / subject %q",`: A caller reaching here without a resolved org/owner/subject triple has nothing for the read-back to prove. Refused as an incomplete view rather than attempted, so it cannot degrade into an unbound insert.
- `return apikey.Key{}, fmt.Errorf("%w: a key bound at mint may not also carry provisioning intent %s",`: The insert guard would refuse this shape anyway (a key may not carry both an intent and a binding); refusing here names the reason instead of surfacing a constraint violation as a 500.
- `if err := readBackOwnerView(ctx, tx, key.OrganizationID, key.UserID, subject); err != nil {`: The share locks this takes are held to COMMIT — i.e. across the INSERT below — which is the whole point of doing it here.

### `Store.ExpireProvisioningIntents`

ExpireProvisioningIntents drives every live intent past its deadline to FAILED(timeout) (PP-5). The key revocation that PP-5 requires happens inside TransitionProvisioningIntent's transaction, because ProvisioningRevokesKey(FAILED, timeout) is true — this function does not revoke separately.

That is load-bearing rather than tidy. An earlier version applied the transition and then revoked in a SECOND statement outside the transaction, which left a permanent hole: a crash between the two commits an intent in FAILED with its keys still live, and because the intent is no longer live the next sweep never re-examines it. The key then answers 403 forever while reporting `status: active` in the owner's key list — precisely the indistinguishable-from-working credential PP-7a exists to prevent.

- `continue`: Raced with a concurrent transition; the next sweep re-reads.
- `next := orgprovisioning.Merge(intent, req, now.UTC(), time.Time{})`: No retry deadline: this transition CLOSES the intent, it does not revive one, so the stored deadline is left as the historical record of what was missed.

### `Store.UnboundAPIKeyCounts`

UnboundAPIKeyCounts reports the size of the grandfathered population and, separately, the number of post-cutover unbound keys.

The split is the whole value of the query. PB-1a describes two populations with OPPOSITE handling: `legacy` is a backlog to drain and may only shrink (PB-4), while `postCutover` must be ZERO — a non-zero value means either a rolling deploy is in flight (transient, expected) or the mandatory-binding path has a hole (a bug). One combined counter could not tell those apart, and would go up for a benign reason and stay up for a serious one.

## apikey_default_team.go

### `defaultTeamMembershipQuery`

The membership fact must name the same organization as the key's immutable payer. A team grant from another organization is never a valid attribution. Fixed role names are not consulted: a live team.view grant is required.

### `Store.createDefaultTeamKey`

- `defer func() { _ = tx.Rollback() }()`: no-op once committed

## apikey_issuance.go

### `prepareKeyIssuance`

prepareKeyIssuance runs in the INSERT transaction, including the owner-view and team-verifying mint paths. Lock before reading counts: a single INSERT snapshot with an advisory-lock CTE would still race across replicas.

- `if key.ReplaceKeyID != "" && key.ReplaceKeyID != id {`: Compare-and-replace: a concurrent stale recovery cannot revoke the winner's newly created credential. Failure rolls this revocation back.
- `` if _, err := tx.ExecContext(ctx, `DELETE FROM api_key_issuance_events WHERE user_id=$1 AND organization_id=... ``: Survives key deletion: create/revoke/delete loops cannot reset this throttle.

### `prepareServiceKeyIssuance`

prepareServiceKeyIssuance is the agent-key branch. An agent key has no user owner, so the personal per-user counts would always read zero: the limits are taken per service account instead, and the issuance event (whose user_id is NOT NULL) is recorded against the account's backing principal. The account row is locked so a concurrent disable cannot race a mint.

## apikey_last_used.go

api_keys.last_used_at is debounced.

Every successful API-key validation used to run `UPDATE api_keys SET last_used_at = now()`, so a client looping on one key wrote one dead tuple (and its WAL) per request: 15.3M updates on one table in the October 2026 prod measurement, almost all from one client asking for a model that does not exist. The column is a "recently used" indicator for key listings and agent directories, never billing or authorization evidence, so it only has to be accurate to within an interval:

- the UPDATE is conditional, so a row stamped within the interval is not rewritten (no tuple, no WAL) even when another replica already stamped it;
- a small bounded per-process map remembers which keys this replica stamped recently, so most validations skip the round trip entirely.

last_used_at therefore reads "used within the last APIKeyLastUsedInterval" (5m). An interval of zero restores the unconditional write on every validation.

Only an ACCEPTED credential is stamped: the call sits after every refusal in ValidateAPIKey (revoked, disabled, expired, pending/failed provisioning, unavailable default team), exactly where the unconditional write was.

### `lastUsedMaxKeys`

lastUsedMaxKeys bounds the per-process map. Keys are API-key row ids that just passed validation, so the map cannot be grown by an unauthenticated caller; the bound covers a fleet of legitimately active keys.

### `lastUsedDebouncer`

lastUsedDebouncer remembers when this process last stamped each key.

### `lastUsedDebouncer.claim`

claim reports whether key is due a stamp at now and, when it is, records now so that concurrent validations of the same key do not all write.

### `lastUsedDebouncer.forget`

forget drops key, so a failed write is retried on the next validation.

### `lastUsedDebouncer.evictLocked`

evictLocked drops entries whose interval has passed; when none has, it drops everything. Forgetting an entry only costs one conditional UPDATE that the database then answers without writing, so the crude clear is safe.

### `Store.touchAPIKeyLastUsed`

touchAPIKeyLastUsed stamps an accepted key's last_used_at, at most once per interval. Best effort, like the write it replaces: a failure never refuses the credential.

- `` if _, err := s.db.ExecContext(ctx, ` ``: The predicate is what keeps a multi-replica fleet at one write per key per interval: a row another replica stamped recently matches nothing, and Postgres writes no new tuple for it.

## app_access.go

Connected applications: enablement, directory tokens, delegations, the member snapshot and the change feed.

### `rolesSubquery`

rolesSubquery is a person's live role codes in one organization, at org or team scope.

### `Store.EligibilityFacts`

EligibilityFacts answers, for one person, every organization they are an active member of, or only orgPublicID when it is set. An organization the person is not a member of comes back without a membership, so the caller cannot tell it from one that does not exist.

### `Store.UserAccountState`

UserAccountState is a person's account state: active, suspended or deleted. found is false for an unknown (issuer, subject).

### `Store.OrganizationApplications`

OrganizationApplications lists the applications enabled in an organization.

### `Store.ApplicationEnabled`

ApplicationEnabled reports whether a live organization has the application on.

### `Store.SetApplicationEnabled`

SetApplicationEnabled turns an application on or off for an organization. Turning it off revokes the organization's directory and application-bound MCP tokens and its members' delegations in the same transaction, so nothing issued under the old enablement outlives it.

### `lockApplicationOrganization`

lockApplicationOrganization takes the organization row lock that enablement changes hold, then reads the enablement in a statement of its own. Under READ COMMITTED a statement keeps the snapshot it started with while it waits for a lock, and a disable only locks the organization row (it does not update it), so a check made in the locking statement would still see the application enabled after the disable and its revocation sweep committed. ErrNotFound for an archived or missing organization.

### `Store.CreateDirectoryToken`

CreateDirectoryToken issues a token while the application is enabled, serialized on the organization row with the enablement and the cap.

### `Store.ResolveDirectoryToken`

ResolveDirectoryToken answers a live token whose application is still enabled in a live organization, or ErrForbidden.

### `Store.CreateDelegation`

CreateDelegation records a member's consent, replacing their live one for the same organization and application. The application must be enabled, checked under the organization lock (lockApplicationOrganization), and the person an active member, checked while holding their membership row: a removal then waits for this consent to commit and its trigger revokes it, or commits first and this check sees the person gone.

### `Store.ListDelegations`

ListDelegations lists a person's delegations, live first.

### `Store.RevokeDelegation`

RevokeDelegation revokes one of the caller's own delegations.

### `Store.ResolveDelegatedMember`

ResolveDelegatedMember answers the member a token may act for: a live, verified, active member of the organization, holding a live delegation to the application, which the organization still has enabled. Anything else is mcpgrant.ErrDelegation.

### `Store.ListMembers`

ListMembers is one page of an organization's active members, by membership id.

### `Store.FeedPosition`

FeedPosition is the current end of the served change feed: every event of a transaction older than the oldest running one. A snapshot read after it may already show later changes. Events from this position are invalidation notifications, not chronological deltas; consumers must refresh authority.

### `Store.ListEvents`

ListEvents is the page of an organization's events after the cursor, from finished transactions only. ErrCursorExpired when pruning may have removed events the cursor has not seen.

The floor and the page are read by one statement, so from one snapshot: either pruning had not committed and the page still holds every event it would delete, or it had and the raised floor expires the cursor. Read separately, a prune committing between the two could delete unseen events and the page would carry the cursor past them.

- `break`: the floor's row alone: no events after the cursor

### `Store.PruneEvents`

PruneEvents removes events older than the cutoff and raises the floor to the newest transaction pruned.

### `Store.OrganizationByPublicID`

OrganizationByPublicID resolves an organization's numeric id.

## cli_login_sessions.go

### `Store.CreateCLILoginSession`

CreateCLILoginSession inserts a fresh pending session. A user_code collision (unique constraint) returns clisession.ErrUserCodeTaken so the caller can regenerate and retry.

### `Store.FindCLILoginSessionByID`

FindCLILoginSessionByID looks a session up by primary key.

### `Store.FindCLILoginSessionByUserCode`

FindCLILoginSessionByUserCode looks a session up by its normalized human code.

### `Store.DecideCLILoginSession`

DecideCLILoginSession settles a pending, unexpired session as approved or denied, recording the deciding user. It reports false when the session was not in a decidable state (already settled, expired, or missing).

### `Store.ClaimCLILoginSession`

ClaimCLILoginSession atomically flips an approved, unexpired, unclaimed session to claimed and returns it. The WHERE guard makes the claim one-time: a raced second claim reports false.

### `Store.DeleteExpiredCLILoginSessions`

DeleteExpiredCLILoginSessions removes rows whose expiry has passed. Settled rows expire too, so this is the only cleanup the table needs.

## email_login.go

### `Store.CreateEmailLoginChallenge`

CreateEmailLoginChallenge stores a new challenge. In the same transaction it supersedes every live challenge for the address — only the newest code works — and prunes a bounded batch of long-expired rows, so the table needs no separate sweeper.

### `Store.RedeemEmailLoginChallenge`

RedeemEmailLoginChallenge locks the challenge and lets the caller judge it. A challenge that is no longer usable is refused untouched; a wrong guess is counted (so a challenge spends itself after the attempt limit); a right guess consumes it. Every refusal is emaillogin.ErrInvalidCode.

The row lock makes the check-and-consume atomic across replicas: two concurrent redemptions of one code cannot both succeed.

## google_signin.go

### `Store.GoogleUser`

GoogleUser never rebinds a users row by email. A stable Google subject can only use the account it created or the one explicitly linked with a password.

- `if user, linked, lookupErr := s.linkedGoogleUser(ctx, in); linked || lookupErr != nil {`: Two browser sessions can complete the first Google sign-in at once. The winner may already have committed a link for this exact subject.

### `Store.createGoogleUser`

- `` if _, err := tx.ExecContext(ctx, `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`); err != nil { ``: Serialize with ordinary user writes and the local-account provisioning path so neither can create a duplicate during the email collision check.

## idp_sync.go

### `idpSyncLockKey`

idpSyncLockKey names the session advisory lock that keeps the lifecycle sync to one replica. The schema is part of the key so two auth schemas on one server (test schemas, a side-by-side cutover) do not block each other.

### `idpSyncRunRetention`

idpSyncRunRetention bounds idp_sync_runs: about a week at the default five-minute interval.

### `Store.AcquireIdPSyncLock`

AcquireIdPSyncLock takes the sweep lock on a dedicated connection without waiting. A session lock (not a transaction lock) because a run spans many short transactions and minutes of directory reads; the connection is held for the run and closed by release, which also drops the lock if the unlock itself fails.

### `Store.StartIdPSyncRun`

StartIdPSyncRun records a run as running and returns its id.

### `Store.FinishIdPSyncRun`

FinishIdPSyncRun records the report and prunes old runs.

### `Store.ListIdPSyncCandidates`

ListIdPSyncCandidates implements application.IdPSyncStore: live humans of the issuer that are active, or suspended by the sync. An operator's suspension (any other source, including the pre-sync NULL) is excluded, so no decision about it can even be formed.

### `Store.ApplyIdPSyncChange`

ApplyIdPSyncChange implements application.IdPSyncStore.

Each change is one transaction: the conditional update, the refresh-token revocation (suspensions only) and the audit row commit together or not at all. The WHERE clauses re-check everything the decision rested on, so an operator who suspended, re-activated or deleted the user while the run was reading the directory wins and the change is a no-op.

- `if _, err := tx.ExecContext(ctx,`: RotateRefreshToken already refuses a suspended user; revoking as well means a later restoration does not revive old sessions — the person signs in again, and API keys simply resume.

### `IdPSyncRun`

IdPSyncRun is one recorded run, for the status surface.

### `IdPSuspendedUser`

IdPSuspendedUser is a user currently suspended by the sync.

### `Store.RecentIdPSyncRuns`

RecentIdPSyncRuns returns the newest runs first.

### `Store.IdPSuspendedUsers`

IdPSuspendedUsers lists users the sync currently holds suspended, newest first, with the total count.

## invites.go

This file is the platform's list of access requests. Organization invitations share the table (org_invites.go) but belong to that organization, so every query here leaves them out; only the access gate, HasApprovedInvite, counts both.

### `Store.CreateInvite`

CreateInvite inserts a fresh pending invite. Returns invite.ErrAlreadyExists if a pending invite already exists for the same email.

### `Store.HasApprovedInvite`

HasApprovedInvite reports whether email has an active (non-deleted) invite that has been approved. A consumed invite (status 'used') still counts: the approval is what grants access, and the recipient flips the row to 'used' only after accepting — locking them out at that point would be wrong. This is the canonical source the cross-service gate consults (Core's own tokevo_core.invite_requests is legacy compat and no longer approved into). Email match is case-insensitive to mirror the insert/approve path.

### `Store.FindInviteByID`

FindInviteByID returns the invite row by primary key.

### `Store.FindInviteByToken`

FindInviteByToken returns an invite that holds the given approval token. Used by the public token-validation endpoint.

### `Store.ListInvites`

ListInvites returns invites optionally filtered by status. Pass an empty status to return every non-deleted row, ordered by requested_at DESC.

### `Store.ApproveInvite`

ApproveInvite stamps the invite as approved, attaching the supplied token and expiry. Returns invite.ErrAlreadyReviewed when not in pending state.

- `existing, lookupErr := s.FindInviteByID(ctx, id)`: Distinguish missing vs. already-reviewed.

### `Store.RejectInvite`

RejectInvite stamps the invite as rejected.

### `Store.MarkInviteUsed`

MarkInviteUsed stamps the invite as used when the recipient consumes the token. Returns invite.ErrExpired or invite.ErrAlreadyUsed as appropriate.

### `Store.SoftDeleteInvite`

SoftDeleteInvite stamps deleted_at on the row.

### `Store.CountPendingInvites`

CountPendingInvites returns the number of pending invites for admin dashboard badges.

### `Store.EnsureApprovedInvite`

EnsureApprovedInvite upserts an approved invite for email so the internal/invited access gate admits it. Idempotent: an existing approved or used invite is returned unchanged; a pending/rejected one is flipped to approved; otherwise a fresh approved row is inserted under newID. Wrapped in a transaction so the lookup and write stay consistent.

### `Store.EnsureApprovedInviteTx`

EnsureApprovedInviteTx is EnsureApprovedInvite inside the caller's transaction: the same lookup and write, committed (or rolled back) with the caller's other writes.

### `ensureApprovedInviteTx`

ensureApprovedInviteTx is the single implementation behind both: email is already normalised.

## local_invited.go

Accounts that an invitation creates (ADR-0026). `InvitedAccountAllowed` reads the inviter's role and state when the link is used; `CreateInvitedAccount` checks again and never touches an account that exists (`onlyNew`), also when two people use one link at once.

## local_credentials.go

Local password credentials (Tokevo Lite): the auth service runs with TOKEVO_AUTH_PASSWORD_DIRECTORY=local (config key PASSWORD_DIRECTORY). The account is the ordinary users row; local_credentials holds only the argon2id hash and the lockout counters.

### `ErrAmbiguousLocalEmail`

ErrAmbiguousLocalEmail reports that more than one live person carries the address, so it does not identify "the" account: no password is attached to it and no sign-in is accepted for it. It is localpassword's domain error, so the verifier can recognise it without importing this package.

### `Store.LocalCredentialByEmail`

LocalCredentialByEmail returns the credential of the live person whose address is email (already normalized by the caller).

Uniqueness is decided across ALL live human accounts carrying the address, in one statement, not only those with a local password: an address two people share is ErrAmbiguousLocalEmail even when only one of them has a password, exactly as provisioning decides it. found is false when no live human has the address, or the one who does has no local password.

- `return localpassword.Credential{}, false, ErrAmbiguousLocalEmail`: Never guess between people.

### `Store.RecordLocalLoginFailure`

RecordLocalLoginFailure counts a wrong password and locks the account for lockFor once maxAttempts consecutive failures are reached. Locking resets the counter, so the next window starts afresh.

The attempt is charged only to the credential it was checked against: the row must still carry checkedHash and be under no ACTIVE lock. counted is false for a stale attempt (the password was replaced meanwhile, or another request locked the account), which charges nothing; the sign-in is refused either way.

### `Store.FinalizeLocalLogin`

FinalizeLocalLogin records a verified sign-in, atomically with the checks that make it valid: the credential must still carry the hash the caller verified (an operator reset in between makes the attempt stale), must not be under an ACTIVE lock (a concurrent wrong password may have installed one since the credential was read), and the account must still be live and enabled. Only then is the failure counter reset and an EXPIRED lock cleared. ok is false when any check fails; success never clears a live lock.

### `Store.LocalCredentialStillCurrent`

LocalCredentialStillCurrent reports whether the account's credential still carries verifiedHash. It reads under a share lock, so it waits for an in-flight password replacement (which holds the row lock until it has revoked the account's refresh tokens and committed) and sees its result. The verifier calls it after storing a session: a session stored before the replacement's revocation statement is revoked by it, and one stored after is caught here.

### `LocalPasswordInput`

LocalPasswordInput sets one account's password.

### `LocalPasswordInput.Hash`

- `Hash  string`: argon2id PHC string

### `LocalPasswordInput.CreateIfMissing`

CreateIfMissing creates a local account when no live person has the address; otherwise a missing account is sql.ErrNoRows.

### `LocalPasswordInput.OnlyIfMissing`

OnlyIfMissing leaves an account that already has a local password unchanged (LocalPasswordUnchanged). It is decided under the provisioning lock, so two concurrent runs cannot both write.

### `LocalPasswordInput.bootstrap`

bootstrap is the first-administrator mode: it fails with ErrLocalPasswordExists when the account already has a local password (bootstrap never adopts one) and with ErrLocalAccountDisabled when the account is disabled (it could never sign in).

### `ErrLocalPasswordExists`

ErrLocalPasswordExists reports that bootstrap found an account that already has a local password it did not set, and refused to adopt it.

### `ErrLocalAccountUnverified`

ErrLocalAccountUnverified reports a target account that is an external identity whose address was never verified.

### `ErrLocalAccountDisabled`

ErrLocalAccountDisabled reports a disabled bootstrap target.

### `ErrLocalAccountChanged`

ErrLocalAccountChanged reports that the selected account no longer matches the address (renamed, deleted or reclassified meanwhile).

### `LocalPasswordOutcome`

LocalPasswordOutcome says what SetLocalPassword did.

### `LocalPasswordUpdated`

LocalPasswordUpdated replaced or attached the password of an existing account.

### `LocalPasswordCreated`

LocalPasswordCreated created the account and its password.

### `LocalPasswordUnchanged`

LocalPasswordUnchanged left an account that already had a password (OnlyIfMissing).

### `localPasswordLockKey`

localPasswordLockKey namespaces the provisioning advisory locks by schema, so two auth schemas in one database never serialize against each other.

Two keys are used, always in this order: the deployment key (localDeploymentLock), held SHARED by every ordinary password write and EXCLUSIVE by the first-administrator bootstrap, then the per-address key.

### `Store.SetLocalPassword`

SetLocalPassword attaches the hash to the live person with the address, creating a local account when allowed and none exists. It clears any lockout and revokes the account's refresh tokens, so no existing session can be renewed after a password change; access tokens already issued stay valid until they expire (JWT_ACCESS_TOKEN_TTL).

Everything happens in one transaction holding the deployment lock in shared mode (so it serializes against BootstrapLocalAdmin) and an exclusive lock on the normalized address, so concurrent runs cannot create two accounts for one address or both pass an OnlyIfMissing check. The credential row is locked before the refresh tokens are revoked; a sign-in that verified the old hash rechecks it under a share lock after storing its session (LocalCredentialStillCurrent).

### `validLocalPasswordInput`

- `email, err := passwordauth.NormalizeEmail(in.Email)`: The same address rule sign-in applies: an address login would reject must never receive a password (or complete a bootstrap).
- `if _, err := localpassword.ParseHash(in.Hash); err != nil {`: A string that merely starts with "$argon2id$" passes the column's CHECK but would refuse every sign-in: store only a hash Verify can read.

### `Store.grantNewLocalAccountBaseline`

grantNewLocalAccountBaseline grants the platform Member baseline every new principal holds (the role UpsertUser's insert branch grants), inside the transaction that creates the local account. The account and its baseline therefore commit together, and the grant uses the caller's connection: the bootstrap, which holds one pinned connection and the exclusive deployment lock, never needs a second connection from the pool for it. Unlike the sign-in path's best-effort grant, a failure here fails the provisioning.

### `noRowLock`

Row-lock clauses for localAccountIDs.

### `rowLockShare`

rowLockShare blocks renames and deletions (which take FOR NO KEY UPDATE or stronger) of the selected account while its approval and grant are written. Those writes now run in the same transaction as the lock, so FOR SHARE is simply the weakest lock that keeps the row stable; it also leaves other sessions' foreign-key checks (FOR KEY SHARE) unblocked.

### `localAccountIDs`

localAccountIDs returns up to two live human accounts carrying the address: the one candidate set every local-password path selects from. Inside a transaction, lock row-locks the rows it returns; under READ COMMITTED a row changed while the lock was awaited is re-checked against the predicates and dropped if it no longer matches.

### `Store.ResolveLocalAccount`

ResolveLocalAccount returns the one live person the provisioning store would attach a local password to for email: sql.ErrNoRows when there is none, ErrAmbiguousLocalEmail when more than one carries the address. Role grants made by the operator CLI target this account's ID, never the email.

### `unverifiedExternal`

unverifiedExternal reports an account bound to an external identity whose address that identity provider never verified: no local-password path adopts, approves or promotes it on the strength of an email match.

### `ErrLocalAccountRebound`

ErrLocalAccountRebound reports that the address stopped resolving to exactly the selected account before the approval and grant committed. Under the users table lock this cannot happen; it is a defence, and since the writes share the transaction, nothing is committed when it fires.

### `Store.WithLockedLocalAccount`

WithLockedLocalAccount runs fn (the operator CLI's approval and Owner grant for an account it just resolved) INSIDE the transaction that holds the email-to-account binding stable, so the writes commit together with the verification or not at all.

The transaction takes SHARE ROW EXCLUSIVE on users (bounded by a 5s lock_timeout), as bootstrap does, so no insert, rename, restore or delete of ANY user can change which accounts carry the address; it then confirms that email resolves to exactly userID (live, human, not an unverified external identity) and holds a FOR SHARE lock on that row. fn receives the transaction and must write through it (EnsureApprovedInviteTx, EnsurePlatformOwnerTx). If the session is lost, or anything fails, nothing is committed: no approval and no grant without the verified binding.

The binding is checked again after fn, in the same transaction, as a defence (ErrLocalAccountRebound).

- `if err := check(); err != nil {`: Each statement in READ COMMITTED sees the latest commits: a newcomer that took the address while fn ran is visible here.

### `setLocalPasswordTx`

setLocalPasswordTx is SetLocalPassword's body inside the caller's transaction, which already holds the deployment lock (shared or exclusive). It takes the per-address lock itself. The caller commits.

- `` if _, err := tx.ExecContext(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil { ``: Freeze which accounts carry the address until the password commits, including the no-match/create path: row locks would cover only the rows that already match, while an insert, rename or restore elsewhere could add a match after the selection. SHARE ROW EXCLUSIVE on users blocks every user write for the few statements this transaction takes (bounded by lock_timeout; a busy table fails the command fast). Lock order is always: deployment advisory lock, users table, address advisory lock.
- `ids, err := localAccountIDs(ctx, tx, email, rowLockUpdate)`: Select AND row-lock the matching account, so its address cannot change under the password write, approval and grant that follow.
- `if unverifiedExternal(user) {`: Selecting by email alone does not prove the person given this password controls an external identity already bound to the row: no local-password write (set-password, with or without --create or --if-missing, or bootstrap) adopts one whose address that identity provider has not verified. A verified external account, or a local one, is the operator's stated target and may be adopted.
- `hasCredential := false`: Lock the credential row (when there is one) before anything is revoked.
- `if !in.bootstrap && hasCredential {`: An operator giving this address a password is the verification of the address on a deployment with no mail: record it on the account in the same transaction, so the sessions it issues and the sign-in response (both read users.email_verified) agree. A new local account is inserted verified already. The account a PENDING bootstrap is bound to keeps the credential that bootstrap recorded until bootstrap completes: replacing it would make the resume refuse (fingerprint mismatch) with no way forward. The caller holds the deployment lock (shared for set-password), and the pending row is only written under it exclusively, so this read is stable. Bootstrap's own provisioning never reaches here with a row.

### `BootstrapAdminInput`

BootstrapAdminInput names the deployment's first administrator.

### `BootstrapAdminInput.Hash`

- `Hash  string`: argon2id PHC string

### `BootstrapAdminInput.InviteID`

InviteID is the id used if the address needs a new approved invite (the internal/invited gate); an existing invite is reused.

### `BootstrapAdminResult`

BootstrapAdminResult says what BootstrapLocalAdmin did.

### `BootstrapAdminResult.AlreadyCompleted`

AlreadyCompleted: a previous bootstrap finished; nothing was done.

### `BootstrapAdminResult.CompletedEmail`

CompletedEmail is the address recorded by the bootstrap that finished.

### `BootstrapAdminResult.Created`

Created: this run created the account (otherwise it attached the password to an existing account that had none).

### `BootstrapAdminResult.Resumed`

Resumed: this run completed an interrupted bootstrap of the same address; that run's account and password were kept and the password supplied now was not used.

### `ErrBootstrapNeedsPassword`

ErrBootstrapNeedsPassword reports a bootstrap with no record to resume and no password to provision a new one with.

### `ErrBootstrapPendingForAccount`

ErrBootstrapPendingForAccount reports a password write to the account a pending bootstrap is bound to: replacing its credential would make the bootstrap unresumable (its fingerprint would no longer match).

### `ErrBootstrapPendingOther`

ErrBootstrapPendingOther reports an interrupted bootstrap for a different address. Bootstrap resumes only the identity it recorded.

### `BootstrapStateNone`

Bootstrap states reported by LocalBootstrapStatus.

### `Store.LocalBootstrapStatus`

LocalBootstrapStatus reports the first-administrator bootstrap's state (none, pending or complete) and, when pending, the address it will resume for. It takes no lock; it is for the installer to decide what to run.

### `localPasswordWriteHook`

localPasswordWriteHook, when set (tests only), runs inside the credential transaction after the target is selected and before the password is written.

### `errBootstrapInterrupted`

errBootstrapInterrupted is the test seam for an interrupted bootstrap.

### `bootstrapFailpoint`

bootstrapFailpoint, when set (tests only), runs between the steps of a bootstrap and may fail it there.

### `bootstrapTxFailpoint`

bootstrapTxFailpoint, when set (tests only), runs at the steps inside the verifying transaction and receives that transaction, so a test can act on exactly that session (for example terminate its own backend).

### `Store.BootstrapLocalAdmin`

BootstrapLocalAdmin performs the installer's one-time first-administrator bootstrap, tracked by the single local_bootstrap row:

- complete: nothing is done, whatever accounts exist or were removed.
- pending (an interrupted run): resumed only for the SAME address, and with the user ID and credential that run recorded; another address is refused (ErrBootstrapPendingOther).
- absent: the account and password are provisioned and the pending row, bound to that user ID and a fingerprint of that credential, is written in ONE transaction. An address that already has a local password, that several people share, or whose account is disabled is refused: bootstrap never adopts a credential it did not set and never creates a second account beside an existing one.

A run therefore has exactly two commit boundaries, both on the locking session:

1. Provisioning (only when no row exists): the account, its password, a new account's platform Member baseline and the 'pending' row commit together.
2. Completion: one transaction takes the users table lock and verifies the target (the address still resolves to exactly the recorded user, who is live, human, enabled and not an unverified external identity, and whose credential is still the one bootstrap provisioned; otherwise ErrBootstrapTargetChanged and friends). In that SAME transaction it writes the approval (EnsureApprovedInviteTx), the durable platform Owner grant with its version bump and audit row (EnsurePlatformOwnerTx, not Admin and not an expiring one) and marks the row 'complete'. Either all of it commits or none of it does.

An interruption between the two leaves the row 'pending'; the next run for the same address resumes at step 2 without a password.

The deployment lock is held EXCLUSIVELY for the whole run, on one dedicated session; every ordinary password write holds it shared.

- `email, err := passwordauth.NormalizeEmail(in.Email)`: The hash is needed only to provision a NEW bootstrap; resuming a pending one uses the credential it recorded and needs none.
- `uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`: A session lock outlives the statement: release it before the connection returns to the pool, or discard the connection.
- `if in.Hash == "" {`: 1. Provision the account and record the pending bootstrap together.

  Only this path needs a password.
- `tx, err := conn.BeginTx(ctx, nil)`: 2. Verify the target, under locks kept until completion.

  Row locks keep the selected account from being renamed or deleted, but they cannot stop ANOTHER account from acquiring the address (an insert, a rename or a restore elsewhere in users) after the uniqueness check. So the transaction also takes SHARE ROW EXCLUSIVE on users: every user write waits until this bootstrap has approved, granted and recorded completion. That is acceptable because bootstrap runs once, at installer start-up, and the hold is a few short statements; the bounded lock_timeout makes a busy users table fail this run fast (the pending record survives and the next run resumes). The approval, the Owner grant and the completion are written in this same transaction (steps 3-5), so nothing here waits on another session.
- `if _, err := s.EnsureApprovedInviteTx(ctx, tx, in.InviteID, email, 0); err != nil {`: 3. Approval of the address, in the verifying transaction.
- `if out.OwnerNewlyGiven, err = s.EnsurePlatformOwnerTx(ctx, tx, user.ID); err != nil {`: 4. Durable platform Owner, exactly, for the recorded account: the

  audited write (version bump and audit row) in the same transaction.
- `` res, err := tx.ExecContext(ctx, ` ``: 5. Complete, last, while the verification locks are still held.

### `ErrBootstrapTargetChanged`

ErrBootstrapTargetChanged reports that a pending bootstrap's account no longer matches what bootstrap recorded.

### `credentialFingerprintSQL`

credentialFingerprintSQL fingerprints the stored PHC string (never the password) so bootstrap can tell its own credential from a replacement.

### `verifyBootstrapTarget`

verifyBootstrapTarget checks, under row locks held by tx, that email still resolves to exactly userID (live, human), that the account is enabled, and that its credential is still the one bootstrap provisioned.

- `return identity.User{}, fmt.Errorf("bootstrap admin: the pending bootstrap's account %s (user %d): %w; "+`: A pending bootstrap resumes only for its recorded address, so "choose another address" would only lead to ErrBootstrapPendingOther.

### `Store.provisionBootstrapAccount`

provisionBootstrapAccount creates (or attaches a password to) the bootstrap account and records the pending bootstrap, bound to the user and a fingerprint of the credential, in one transaction on the locking session. It never adopts an existing local password and never targets a disabled account.

- `return identity.User{}, 0, "", fmt.Errorf("bootstrap admin: %s already has a local password that bootstrap ...`: No pending record exists here, so another address is a valid way on.
- `if outcome == LocalPasswordCreated {`: The new account's Member baseline, on this pinned session and in this transaction: no second pool connection is needed while the exclusive deployment lock is held.

### `insertLocalUser`

insertLocalUser creates the users row of a new local account inside the provisioning transaction, with the values UpsertUser's insert branch sets for a new identity: provider local, issuer tokevo-local, a fresh UUID subject (so UpsertUser's refresh and rebind paths could never have matched it), the address's local part as username and a verified email.

### `lockedLocalAccountTx`

lockedLocalAccountTx re-reads, inside the caller's transaction, an account selected by localAccountIDs under a row lock, and requires it to still match the selection predicates (the address, live, human). The row lock was taken by the selecting query, so the account cannot be renamed, deleted or reclassified until the transaction ends; a mismatch here means it changed between selection and lock (ErrLocalAccountChanged). disabled reports the account's disabled state, which only bootstrap refuses.

## mcp_clients.go

### `Store.CreateMCPClient`

CreateMCPClient stores one dynamically registered MCP client. The id is random, so a conflict is a bug, not a retry: it fails loudly.

### `Store.TouchMCPClient`

TouchMCPClient records a use. It is a single conditional write, so it races cleanup safely: cleanup locks the rows it deletes and re-checks their age on the latest version (READ COMMITTED), so a client touched first is kept, and a client deleted first reports false here.

### `mcpClientCleanupBatch`

Cleanup drains expired registrations in bounded batches. One tick may delete up to mcpClientCleanupBudget rows of each kind, far above what registration admits per tick (600 a minute per process), so expired rows cannot accumulate; the budget bounds a tick's work after a backlog.

### `cleanupMCPClients`

cleanupMCPClients removes registered clients never used within a day of registering, and clients unused for 90 days. A grant lives at most 30 days and every approval or token exchange touches its client, so no live grant names a client this removes. Each predicate has its own partial index and its own delete, so a batch is an index range scan.

## mcp_grants.go

### `Store.CreateMCPGrant`

- `transaction, err := s.db.BeginTx(ctx, mcpReadCommitted)`: The count below must see grants committed by an approval that held the owner lock first (mcpReadCommitted).
- `var organizationID int64`: Lock order is organization, then user, like token issuance and the MCP switch, which lock the organization and then take a key-share lock on a user through updated_by/created_by. The user lock is FOR NO KEY UPDATE: it still serializes with a user being disabled or deleted but never blocks those key-share locks, so no cycle can form.
- `` touched, err := transaction.ExecContext(ctx, `UPDATE mcp_clients SET last_used_at = GREATEST(COALESCE(last_... ``: Recorded with the grant, so a refused approval never extends the registration's retention. Cleanup deletes with FOR UPDATE SKIP LOCKED: a client it removed first is gone here (no grant), and one touched first is kept.

## mcp_service_tokens.go

### `mcpServiceLiveJoins`

A service token belongs to its organization and acts as the organization's MCP principal. It is live only while that principal and the organization are live and the organization has MCP enabled.

### `Store.CreateMCPServiceToken`

CreateMCPServiceToken issues one token to a live organization with MCP enabled. It serializes on the organization row with the MCP switch and the active-token cap, so disabling MCP cannot race a token created from an earlier enabled snapshot. The organization's MCP principal is created with its first token.

- `var publicID string`: Lock the organization in its own statement, then read the switch in a fresh one: a statement that waits for the lock keeps its snapshot, so a first settings row that a disable inserted while holding the lock would stay invisible to it. FOR NO KEY UPDATE still serializes with the switch (FOR UPDATE) and grant creation, while staying compatible with the key-share lock a first identity-domain or legacy-email settings row takes on the organization through its foreign key, so the two first-row writers cannot deadlock.
- `` if _, err := tx.ExecContext(ctx, `INSERT INTO mcp_organization_settings (organization_id, enabled, updated_by) ``: A personal organization is on by default with no settings row; the token's principal is linked through that row, so write the default down. The organization lock above serializes this with the switch. A first row another setting wrote meanwhile takes the same default (mcpDefaultEnabled); only the switch, which this lock excludes, writes enabled = false.
- `var applicationEnabled bool`: The organization lock serializes issuance with application disable; check after acquiring it so no new token survives that revocation.
- `` if err := tx.QueryRowContext(ctx, `INSERT INTO users (auth_provider, issuer, subject, name, principal_kind,... ``: One principal per organization, keyed by its public id: the unique (issuer, subject) makes a retry find the same row.

### `Store.ListMCPServiceTokens`

ListMCPServiceTokens lists an organization's tokens, live ones first, then newest first.

### `Store.auditMCPServiceToken`

auditMCPServiceToken records a token change on its organization.

### `Store.ResolveMCPServiceToken`

ResolveMCPServiceToken answers a live token by hash, or ErrInvalidGrant.

### `Store.ResolveMCPServiceMember`

ResolveMCPServiceMember answers the one live member of an organization an email names — a human with a verified email and an active membership, as a person's own grant requires — or ErrServiceMember. The exact address wins. Without one, and when the address's domain is one of the organization's identity domains, the same local part on its other identity domains may name the member, but only if exactly one live member answers: two would make the choice a guess.

### `Store.MCPLegacyEmailActor`

MCPLegacyEmailActor reports whether the organization still lets a service token act for a member named by email.

## mcp_settings.go

### `mcpReadCommitted`

mcpReadCommitted is the isolation every MCP transaction that locks a row and then counts or reads state other writers changed runs at. Each statement after the lock must see what the lock holder committed: the 25-connection cap, the token cap and the MCP switch rely on it. It is set explicitly so a database default of REPEATABLE READ or SERIALIZABLE cannot silently turn those reads into stale snapshots.

### `mcpEnabledWhere`

mcpEnabledWhere decides whether MCP is on for organization o. An explicit settings row decides; without one, a personal organization is on (its only member is its owner, who approves each connection) and a shared one is off until an org.admin enables it.

### `mcpDefaultEnabled`

mcpDefaultEnabled is the value a first settings row takes for the switch when another setting creates it, so saving identity domains or the legacy email actor never flips a personal organization's default off.

### `mcpSettingsMember`

Settings remain readable while MCP is off, but only by live human members.

### `mcpIdentityDomains`

mcpIdentityDomains reads an organization's identity domains (none when it has no settings row yet).

### `Store.SetMCPLegacyEmailActor`

SetMCPLegacyEmailActor turns the legacy email actor path on or off, leaving the rest of the settings as they were.

### `Store.SetMCPIdentityDomains`

SetMCPIdentityDomains replaces an organization's identity domains (already normalized), leaving its MCP switch as it was.

### `Store.SetMCPOrganizationSettings`

- `` err = tx.QueryRowContext(ctx, `SELECT o.id `+mcpSettingsMember+` FOR UPDATE OF o`, orgID, userID).Scan(&id) ``: Serialize with grant creation so disabling cannot leave a new grant created from an earlier enabled snapshot after revocation completes.

## membership_state.go

Per-organization member disable / removal side effects.

A membership disabled in an organization (memberships.disabled_at, status 'disabled') is NO membership in that organization:

- every "m.status = 'active'" predicate refuses it (org switch, org-bound key admission, billing subject, MCP, app access, identity events);
- the RBAC resolvers skip the user's org-scope grants at that org and team-scope grants under it (notUnderDisabledMembership);
- the user's API keys bound to that org are disabled in the same transaction, reason org_membership_disabled;
- an active-org selection of it is cleared (see clearActiveOrgTx); the person stays signed in for their other organizations.

The rbac_assignments rows are kept, so re-enabling restores everything without re-syncing roles. Re-enabling turns back on only the keys carrying org_membership_disabled. Removal disables the org-bound keys with org_membership_removed, which nothing re-enables.

There is no API-key cache to clear: credential resolution reads api_keys on every request (Store.resolveAPIKey, "never cached"), and every permission cache — the gateway's, core's snapshot cache, principal-scope callers — is keyed by rbac_version, which these transactions bump. A disabled key is therefore refused on the very next request.

### `memberSyncLockTimeout`

memberSyncLockTimeout bounds every lock the membership transactions wait on (the membership row, owner rows, the user's api_keys rows, the users row, rbac_meta). A blocked sync fails with SQLSTATE 55P03 (lock_not_available), which the outbox dispatcher retries, instead of hanging the dispatcher.

### `lockMembershipsTx`

lockMembershipsTx is the one membership lock every writer that decides on a membership's state takes FIRST: SyncMembershipState, SyncOrgMemberRemoval, TransferOwnership (org and team scope) and the API key re-enable. It locks the (orgID, user) memberships rows FOR UPDATE in user_id order and reports which of them are disabled. A user with no row is absent from the map (not disabled). The row lock blocks a concurrent disable, enable, removal, org switch or transfer of the same membership until the caller commits; after a wait, READ COMMITTED re-reads the newest version, so the answer is the committed state. The caller sets lock_timeout first.

### `reconcileTeamGrantOrgTx`

reconcileTeamGrantOrgTx writes the organization id core holds for each of the org's teams onto every team-scope grant there that lacks one. Auth has no team table: rbac_assignments.organization_id is its only link from a team to its organization, and the disable owner floor and notUnderDisabledMembership read it. Historical grants without it (both grants of a team can be NULL) would escape both, so every state fact carries core's authoritative team ids and this runs before the floor. Rows are taken in id order; only NULL rows are touched, so a redelivery or a concurrent disable in the same org finds nothing left to write.

### `notUnderDisabledMembership`

notUnderDisabledMembership is a predicate on an rbac_assignments alias: true unless the grant is an org-scope grant at, or a team-scope grant under, an organization where that user's membership is disabled. Platform grants have no organization and always pass.

principal_id is TEXT and may be non-numeric for non-user principals, so the comparison casts the membership's user_id to text rather than the other way round (the same reasoning as lockScopeOwners).

### `Store.SyncMembershipState`

SyncMembershipState applies a membership STATE fact (disable / re-enable). It carries no role and never touches the role: a role change travels as its own role fact (SyncMembershipMirror), so a disable decided on an older read can never write that older role back over a newer one.

One READ COMMITTED transaction, lock order shared with SyncOrgMemberRemoval and SetActiveOrganization:

1. the memberships row, FOR UPDATE (lockMembershipsTx; blocks a concurrent state change, removal, org switch, ownership transfer or key re-enable of this membership until commit);
2. the team-scope grants of the org's teams that lack organization_id, in id order (reconcileTeamGrantOrgTx, from core's teamIDs);
3. for a disable only, the owner rows of every org/team scope under the org where the user holds owner, scope by scope in (kind, id) order (lockScopeOwners) — the owner floor: a disable that would leave a scope with no healthy owner is refused with ErrMembershipLastOwner;
4. the user's api_keys rows bound to the org, the users row (clearActiveOrgTx), rbac_meta.

teamIDs are core's ids of every team of the organization (sent on each state fact); an older core sends none and nothing is reconciled.

lock_timeout bounds every wait (55P03, retried by the dispatcher).

- `if err := bumpRBACVersionTx(ctx, tx); err != nil {`: Always bump: every permission cache keyed by rbac_version drops the member's grants (disable) or picks them back up (enable) at once, although no assignment row changed.

### `refuseOrphaningDisableTx`

refuseOrphaningDisableTx is the owner floor for a disable. A disabled membership's owner grants stop counting (lockScopeOwners skips them), so disabling the last healthy owner of the org or of any team under it would leave that scope with nobody who can administer it. Scopes are taken in (kind, id) order so two disables never lock the same scopes in opposite orders. Runs while the target is still enabled: lockScopeOwners then counts the target as a healthy owner and the OTHER healthy owners separately.

### `ErrMembershipLastTeamOwner`

ErrMembershipLastTeamOwner refuses a disable that would leave a team under the organization without a healthy owner. Auth answers it as 409 last_team_owner; core returns that to the People page.

### `ErrTransferToDisabledMember`

ErrTransferToDisabledMember refuses an organization or team ownership transfer to a member disabled in that (the team's) organization. Auth answers it as 409 member_disabled; nothing is changed.

### `applyMembershipDisabledTx`

applyMembershipDisabledTx moves an existing membership to the requested state inside the caller's transaction and applies the key side effects. Each statement is conditional on the state it changes, so a redelivered event is a no-op.

- `` if _, err := tx.ExecContext(ctx, ` ``: Only the keys the disable turned off. A key the owner (reason NULL) or anything else disabled before stays off; a removed membership's keys carry org_membership_removed and never match.

### `disableOrgBoundKeysTx`

disableOrgBoundKeysTx turns off the user's unrevoked keys bound to the org. Keys bound to any other org (their personal org included) are untouched.

- disable (org_membership_disabled): only live keys. A key already off keeps its instant and reason, so a key the person switched off stays theirs, and re-enable restores only what the disable turned off.
- removal (org_membership_removed): EVERY unrevoked key bound to the org takes the permanent reason, keeping its original disabled_at. A key the person had switched off themselves must not be switchable back on after they left the org, and nothing re-enables this reason.

### `clearActiveOrgTx`

clearActiveOrgTx clears an active organization that points at this org, so the user's next request resolves no scope here.

Refresh tokens belong to the account and are NOT revoked: the person stays signed in and keeps working in their other organizations. Their access to this org is refused at once because every org-scoped check reads the membership status. MCP organization tokens and application delegations follow the membership's status through their own predicates / the identity-events trigger.

## membership_sync.go

Membership-driven RBAC writes. These are the ONLY channel through which core's business flows (org enrollment, team rosters, team creation, entity deletion) produce RBAC state. Core keeps its rosters as business data; authorization-as-data lives here, written exactly once.

Semantics mirror the retired core-side rbac mirrors:

- replace-at-scope: a principal holds at most one role per scope; role changes wipe the prior grant instead of accumulating.
- owners are never downgraded by routine member sync; ownership moves only through SyncTeamOwner / explicit transfer.
- the owner-floor invariant (R8) is enforced for org and team scopes on removal: the last healthy Owner of a live scope cannot be removed.
- entity deletion purges every assignment at the scope (the cascade the core-side DB triggers used to provide).

### `ErrUnknownPrincipal`

ErrUnknownPrincipal marks a membership fact about a user id with no auth identity row. Pre-consolidation core rows for humans who never logged in reference ids that will never authenticate (first login mints a fresh auth id and re-emits enrollment under it), so the dispatcher records and skips these instead of retrying forever.

### `Store.principalExists`

principalExists reports whether a live auth users row backs the id.

### `Store.SyncTeamMember`

SyncTeamMember upserts a user's team-scope role. roleName must be one of the team system roles (admin/member). A user who currently owns the team is left untouched — ownership is not demotable via member sync.

### `Store.SyncTeamOwner`

SyncTeamOwner upserts a user's team-scope role to Owner. Called from the team-create path (and ownership backfills) so a fresh team always has a healthy owner before its first member sync — otherwise the owner floor would reject that first member write.

### `Store.SyncTeamMemberRemoval`

SyncTeamMemberRemoval drops the user's team-scope assignments. Refuses to remove the team's last healthy Owner (rbac.ErrScopeOwnerFloor) — delete the team (PurgeScopeAssignments) or transfer ownership first.

### `Store.SyncOrgMemberRemoval`

SyncOrgMemberRemoval drops the user's membership row and org-scope assignments. Refuses to remove the org's last healthy Owner.

- `` if _, err := tx.ExecContext(ctx, ` ``: One transaction, in the lock order SyncMembershipMirrorState uses: the membership row, the owner rows, the user's org-bound keys, sessions, the users row, rbac_meta. Deleting the membership first is safe: the owner floor reads memberships only to skip disabled ones, and a floor refusal rolls the whole removal back.
- `if err := disableOrgBoundKeysTx(ctx, tx, orgID, userID, apikey.DisabledReasonOrgMembershipRemoved); err != ...`: Keys follow the membership: the user's keys bound to this org stop working now and are never re-enabled automatically; keys bound to their personal org or any other org are untouched.

### `Store.PurgeScopeAssignments`

PurgeScopeAssignments removes every assignment at a scope. The cascade for entity deletion: when core deletes a team/project/board the scope ceases to exist, so the owner floor does not apply. Platform scope is never purgeable.

### `Store.replacePrincipalAtScope`

replacePrincipalAtScope wipes the principal's assignments at the scope and inserts the target role, in one transaction so a crash can't leave the principal role-less. No-ops when the principal already holds exactly the target role, or when keepOwner is set and they own the scope: ownership moves only through a transfer, never through a member write.

- `tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})`: READ COMMITTED: the owner check below needs a fresh snapshot after its lock.
- `` const own = ` ``: Two statements: the first waits for a transfer in progress, the second reads what that transfer left behind. Only this principal's rows are locked: a transfer writes the new owner's rows before the old owner's, so also locking the old owner's could deadlock with it.
- `var alreadyExact bool`: organization_id is part of "exact" even though it is only denormalized context, because the insert below degrades it to NULL when the org mirror row has not arrived yet (outbox events are independent and unordered). Matching on principal/scope/role alone made that degradation PERMANENT: a later re-sync of the same role short-circuited here and never repaired the NULL. Readers that scope by organization — the API key's derived default team, and per-org custom roles — then see nothing for that grant and cannot tell it from "no grant at all".

  A second row at the scope, or an expired one, is not exact either: the first keeps granting a role nobody asked for, the second grants nothing.

### `Store.removePrincipalAtScope`

removePrincipalAtScope deletes the principal's assignments at the scope, refusing when that would strip the scope's last healthy Owner (R8).

- `orphans, err := wouldOrphanScope(ctx, tx, principalID, scopeKind, scopeID)`: Owner floor (R8). The locked read, the liveness predicate and the principal-kind filter all live in lockScopeOwners so this path cannot drift from the RBAC-admin and roster-sync paths.

### `orgRef`

orgRef renders an organization id for a nullable organization_id column: anything non-positive becomes NULL rather than 0, which has no FK target.

It is a helper rather than two inline blocks because the INSERT and the "is this assignment already exact" check must agree about what the column holds — when they disagreed, a grant written with a NULL org could never be recognised as needing repair.

## org_invites.go

### `orgInviteColumns`

orgInviteColumns is the projection for rows that carry the organization fields. Kept separate from the platform access-request queries so those keep their existing column list and scanner untouched.

### `Store.CreateOrgInvite`

CreateOrgInvite inserts an organization invitation, already approved and carrying its single-use token.

Born approved on purpose: a platform access request is submitted by the prospective user and needs an admin to approve it, but this one IS the admin's act — there is nobody left to approve. That also means the row satisfies HasApprovedInvite, so inviting an external address into an organization grants them platform access in the same step rather than stranding them at the access gate.

Returns invite.ErrAlreadyExists when a live invitation for the same (organization, email) already exists — surfaced from the partial unique index rather than a read-then-write, so two concurrent invites cannot both pass the check.

- `defer func() { _ = tx.Rollback() }()`: no-op once committed
- `` if _, err := tx.ExecContext(ctx, ` ``: An expired invitation nobody accepted is spent: it must not hold the address against a new one.

### `Store.ListOrgInvites`

ListOrgInvites returns an organization's invitations, newest first. Revoked rows are excluded; consumed ones are kept so an admin can see who has joined through an invitation.

### `Store.FindOrgInviteByToken`

FindOrgInviteByToken resolves a live organization invitation by its token. Returns invite.ErrNotFound when the token is unknown, revoked, or belongs to a platform access request rather than an organization invitation.

### `Store.RevokeOrgInvite`

RevokeOrgInvite soft-deletes an invitation, scoped to the organization that issued it.

The orgID predicate is the authorization boundary, not a convenience: the caller is an admin of ONE organization, and without it an id from another org would be revocable by anyone who could guess it.

### `Store.MarkOrgInviteAccepted`

MarkOrgInviteAccepted consumes an invitation: it stamps used_at and flips the status to 'used'.

Consumption is atomic and binds the record to one recipient. That same recipient can resume interrupted grants; other identities cannot reuse it.

- `existing, findErr := s.FindOrgInviteByToken(ctx, token)`: Either the token never existed, or somebody already consumed it. Distinguish the two so the caller can say which.

### `Store.FindOrgInviteByID`

FindOrgInviteByID is scoped even though only the trusted service API reaches it. Returned tokens stay internal for delivery; HTTP listings omit them.

### `Store.ClaimOrgInviteDelivery`

ClaimOrgInviteDelivery serializes retries with a short lease. A process crash can leave an uncertain SMTP outcome; a later retry sends the same link.

## org_lifecycle.go

Auth's receiving side for the explicit org lifecycle facts core emits on the auth-sync outbox: org.archived, org.unarchived, org.deleted, org.merged (billing subject contract BS-16/BS-18, open question Q5).

WHAT AUTH CAN AND CANNOT MATERIALIZE, stated plainly, because the honest answer differs per kind:

- archived / unarchived: FULLY materialized. organizations.archived_at is the column the org switcher and SetActiveOrganization already gate on.
- deleted: materialized as a TOMBSTONE IN PLACE — deleted_at is stamped and the row stays. Auth's mirror row is never hard-deleted (BS-7 wants a permanent tombstone, and a revoked key's binding must stay resolvable for audit). archived_at is stamped in the same statement because SetActiveOrganization and IsOrgMember gate on archived_at, NOT on deleted_at — a row tombstoned without it would still be switchable to.
- merged: PARTIALLY materialized. The absorbed side is tombstoned exactly like a delete, but auth has no alias table, so the "A → B" mapping is recorded in rbac_audit_log rather than resolved. The alias belongs to billing's subject projection (BS-12), which does not exist yet.

Everything is recorded in rbac_audit_log regardless of how much was materialized, so a fact auth cannot act on is durable rather than dropped. A silently-dropped lifecycle event is indistinguishable from one that never arrived (BS-11).

### `OrgLifecycleFact`

OrgLifecycleFact is one lifecycle fact received from core.

SubjectVersion is the monotone order-carrier of BS-11a (core stamps it from the outbox row id).

AUTH DOES NOT ORDER ON IT, and that is a real limitation rather than a design choice. Recording a last-applied version per org needs a column, and this change adds no migration. Auth's writes are individually IDEMPOTENT (stamp-if-null, clear-if-set, revoke-if-live) but they are NOT commutative: archive and unarchive are reversible toggles, so applying an older unarchive after a newer archive would clear archived_at and make an archived organization admissible again.

What closes that today is the PRODUCER, not this receiver: the dispatcher delivers strictly in outbox-id order and stops at a backed-off row rather than skipping it (see authsync.Dispatcher.drainLocked). The residual hole is the commit-order inversion documented on authsync.StampSubjectVersion. When the per-org counter migration lands, this receiver should store the version and no-op anything `<=` it, in the same transaction as the materializing write.

The version is recorded on every fact regardless, so an operator can reconstruct the order auth actually saw.

### `OrgLifecycleFact.IntoOrgID`

IntoOrgID / IntoBillingSubjectID name the merge SURVIVOR. Set only for org.merged, where OrgID/BillingSubjectID are the absorbed side.

### `OrgLifecycleOutcome`

OrgLifecycleOutcome reports what auth actually did, so the caller can answer with it instead of an opaque 204. It is the difference between "applied" and "recorded but not applied", which an operator needs and a bare status code cannot carry.

### `OrgLifecycleOutcome.Applied`

Applied is true when the mirror row was changed by this fact. False covers both a duplicate (already in that state) and a refusal.

### `OrgLifecycleOutcome.Refusal`

Refusal names why the fact was not applied, empty when it was. The only value today is "subject_terminal": an archive/unarchive arriving for a row already tombstoned. DELETED is terminal (BS-11c), so a reordered or replayed reversible transition must not resurrect it.

### `OrgLifecycleOutcome.KeysRevoked`

KeysRevoked counts credentials terminally revoked by this fact.

### `OrgLifecycleOutcome.MirrorFound`

MirrorFound is false when auth has no mirror row for the org at all — the delete-before-create ordering of BS-11b. The fact is still recorded.

### `RefusalSubjectTerminal`

RefusalSubjectTerminal is returned when a reversible transition arrives for an already-tombstoned mirror row.

### `RefusalSubjectMismatch`

RefusalSubjectMismatch is returned when the fact's billing_subject_id disagrees with the public_id on the mirror row it names.

This is the corruption BS-3 exists to prevent, seen from auth: the numeric org id and the canonical subject are two independent identifiers, and a fact that pairs them wrongly would revoke org A's credentials while the audit trail claims subject B. FAIL CLOSED — do not apply either interpretation.

### `Store.SetOrganizationMirrorArchived`

SetOrganizationMirrorArchived stamps or clears archived_at on the mirror row. archived reports the direction.

Both directions are conditional on the row NOT being tombstoned, which is what makes DELETED terminal on the auth side: a redelivered org.unarchived (at-least-once delivery makes that a certainty, not a risk) cannot make a deleted org switchable again.

Both are also conditional on the current value, so a replay is a no-op rather than a re-stamp with a later timestamp — the first fact's moment is the one that becomes durable.

### `Store.TerminalizeOrganizationMirror`

TerminalizeOrganizationMirror tombstones the mirror row AND revokes every live key bound to the org, in ONE transaction. It backs both org.deleted and org.merged, which have the same auth-side materialization.

The row is never removed: BS-7 requires a permanent tombstone, and auth's api_keys still reference the org, so a hard delete would either fail on the FK or destroy the ability to attribute historical spend.

WHY ONE TRANSACTION rather than revoke-then-tombstone as two statements. Two statements leave a window in which a key can be bound after the revocation UPDATE and before archived_at is stamped — and that key stays LIVE on an organization the caller has just been told is terminal. It is the PB-3 downgrade hazard in a different shape, and it survives any ordering of the two statements. Inside one transaction the window closes at COMMIT, and after the commit `archived_at IS NOT NULL` makes the org unbindable: both IsOrgMember and SetActiveOrganization — the predicates that authorize pinning a new key to an org — filter on archived_at.

A residual anomaly remains under READ COMMITTED: a key-creation transaction that read `archived_at IS NULL` before this commit can still insert afterwards. Closing that requires the key-creation path to re-check the org under a row lock it takes itself (it owns the binding path and the fail-closed FK).

- `var deleted bool`: Read the row under a lock so a concurrent lifecycle fact for the same org cannot interleave between the check and the writes.
- `return out, nil`: BS-11b's delete-before-create ordering. Nothing to materialize; the caller still records the fact.
- `` revoked, err := tx.ExecContext(ctx, ` ``: Revoked inside the same transaction as the tombstone. Idempotent: a replay revokes nothing and reports 0.
- `` tombstoned, err := tx.ExecContext(ctx, ` ``: archived_at is set alongside deleted_at deliberately: some readers filter on archived_at only, and a deleted organization must be archived for them too.

  COALESCE, not assignment: a replay must not re-stamp with a later timestamp. The first fact's moment is the one that becomes durable.
- `out.Applied = tombstonedRows > 0 || revokedRows > 0`: Applied reports whether THIS delivery changed anything. A replay of an already-tombstoned org revokes nothing and tombstones nothing.

### `Store.RecordOrgLifecycleFact`

RecordOrgLifecycleFact appends the fact to rbac_audit_log and RETURNS AN ERROR when it cannot.

This is the "nothing is silently dropped" guarantee, and it only holds if the write is allowed to fail the request. It deliberately does NOT use the best-effort recordAudit helper the RBAC paths use: those describe a mutation that already committed and whose loss costs an audit line, whereas this row is the ONLY durable record that a financial fact arrived and what auth decided about it. A swallowed failure here plus a 200 response makes the fact vanish — core marks the outbox row dispatched and never re-sends it.

It runs for every fact: applied, duplicate, refused, malformed, and for facts about organizations auth has never mirrored. The caller returns 500 on error so core retries; the materializing writes are idempotent, so a retry is safe.

The merge alias lives here too, under explicit `into_*` keys. Auth has no alias table (BS-12 belongs to billing's projection), so this row is the only place the A->B direction is recorded on the auth side — another reason it cannot be best-effort.

- `after["into_organization_id"] = fact.IntoOrgID`: The surviving side of a merge. Recorded under explicit keys rather than as a second target so a reader can never mistake which direction the merge ran.
- `reason = "mirror_absent"`: BS-11b's delete-before-create ordering: the fact arrived for an org auth has never mirrored. Recorded, not an error.

  NOTE: recording it is all auth can do. BS-11b's requirement to create a TERMINAL SUBJECT TOMBSTONE for an unseen delete/merge is addressed to billing's subject projection, which owns the state machine and the table; auth has neither. The residual auth-side hazard — a later org.upsert creating a live mirror for an org whose delete already arrived — is bounded by the fact that both events come from the same id-ordered outbox and core creates before it deletes, so the create cannot arrive second. SyncOrganizationMirror also never clears deleted_at, so an existing tombstone survives an upsert.

### `orgMirrorState`

orgMirrorState is what a lifecycle write needs to know about the row before touching it.

### `orgMirrorState.mismatched`

mismatched reports whether the fact's billing subject disagrees with the mirror row's public_id.

### `mirrorSubjectMismatch`

mirrorSubjectMismatch compares the mirror's public_id against the subject a fact claims for it.

An EMPTY mirror public_id is not a mismatch: auth's mirror is filled from core's org.upsert, and a row that predates it (or a partially-synced row) has nothing to compare against. Refusing those would strand real facts. A non-empty disagreement, on the other hand, is the BS-3 corruption — two identifiers for two different organizations paired in one event — and is refused.

### `Store.mirrorState`

mirrorState reads the row's tombstone flag and public_id.

## org_sync.go

### `OrgMirror`

OrgMirror is the subset of a core organization mirrored into the auth store.

### `OrgMirror.IsPersonal`

IsPersonal mirrors core's organizations.is_personal. The handler derives it from the slug shape when an older core sends a payload without the field.

### `Store.SyncOrganizationMirror`

SyncOrganizationMirror upserts an organization mirrored from core, preserving the core id so memberships and users.active_organization_id stay aligned.

### `Store.SyncMembershipMirror`

SyncMembershipMirror upserts a membership mirrored from core and replaces the user's org-scope RBAC assignment so the gateway (which authorizes from auth's rbac_assignments) recognizes the member. Idempotent. The membership upsert and the assignment replacement commit in one transaction so a crash can't record the membership while leaving the member grant-less (same discipline as replacePrincipalAtScope on the team path).

### `Store.SyncMembershipMirrorState`

SyncMembershipMirrorState routes one org.member.upsert fact. A STATE fact (disabled non-nil, disable / re-enable) goes to SyncMembershipState and its role, if any, is ignored: auth never replaces the role from a state fact, so a disable decided on an older read cannot write that older role back. Otherwise it is a role fact (syncMembershipRole).

### `Store.syncMembershipRole`

syncMembershipRole upserts the membership row and replaces the org-scope assignment. It never changes the disabled state: a disabled membership keeps status 'disabled' through a role write.

- `var roleID int64`: Resolve the org-scope system role by name. A missing role is not an error: the membership row alone is then the whole write.
- `` if _, err := tx.ExecContext(ctx, ` ``: A disabled membership keeps status 'disabled' through a role write: the state changes only through SyncMembershipState.
- `var alreadyExact bool`: Exact means the live target role and nothing else: a second row would keep granting a role the roster no longer shows.
- `if roleName != "owner" {`: Owner floor (R8) before the replace. This path deletes the user's prior org assignment outright, so a roster sync that demotes the org's last owner (owner -> member) would leave the org ownerless — the same gap Store.Revoke had at org scope.

  Uses the shared LOCKED predicate. The first version of this check was a plain SELECT EXISTS, which is not equivalent: under READ COMMITTED two sessions demoting the last two owners each read the other as remaining and both proceed. The lock is part of the predicate, not an optimisation.

  Ownership transfer does not trip this: it promotes first, so a second live owner exists by the time the demote runs.
- `` if _, err := tx.ExecContext(ctx, ` ``: Replace any prior org-scope assignment for this user at this org so a role change (e.g. member -> admin) doesn't leave a stale grant.

## owner_floor.go

### `lockScopeOwners`

lockScopeOwners is the single owner-floor predicate (R8).

It returned three near-copies before this: Store.Revoke, membership_sync's removePrincipalAtScope, and org_sync's SyncMembershipMirror. They had already drifted — the org_sync copy shipped without the row lock, and the Revoke copy without the principal-kind filter — which is exactly how a floor stops being one. Every path calls this now, so the liveness predicate, the principal kind and the locking cannot diverge again.

WHY THE LOCK IS PART OF THE PREDICATE, not an optimisation:

FOR UPDATE serializes concurrent owner removals. Without it, two sessions removing the scope's last two owners each read the other as "remaining" under READ COMMITTED and both proceed, leaving the scope ownerless. With it, the second session blocks on the first's rows, re-reads past its committed delete, and trips the floor.

A plain SELECT EXISTS is therefore NOT an acceptable substitute, even though it reads like one.

WHY r.is_system:

The match is by role NAME, and CreateRole imposes no reserved-name check. The partial unique indexes only constrain the organization_id IS NULL row, so a tenant can create a per-org custom role literally called "owner" — carrying whatever grants they like, including none. Counting it inflates otherOwners and lets the REAL last owner be revoked while nothing with owner powers remains: the floor satisfied by a role that is only named like one.

WHY ONLY principal_kind = 'user', AND ONLY A USABLE ONE:

Assign accepts api_key and service principals too. Counting a non-user owner row as "a remaining owner" would let the last human owner be revoked while only a machine principal holds the scope — nobody who can log in and fix it. All three paths agree on this now.

principal_kind alone is not enough. A row can name a user that no longer resolves, or one whose account is deleted or suspended — and auth's own identity lookups refuse those (deleted_at IS NULL AND disabled_at IS NULL), so such an "owner" cannot authenticate either. Disabling B while A is being removed would otherwise leave a scope whose only owner is locked out.

So the count joins users and applies the same predicate the identity path does. Joined on u.id::text = a.principal_id rather than casting principal_id to bigint: it is TEXT and holds non-numeric values for service principals, so the cast would error on those rows and SQL does not promise the principal_kind filter runs first.

WHY A DISABLED MEMBERSHIP DOES NOT COUNT:

A membership disabled in the organization is no membership there: the RBAC resolvers skip the user's org grants at that org and team grants under it (notUnderDisabledMembership). Such an owner cannot administer the scope, so counting them would let the last HEALTHY owner be revoked, removed or disabled. Every floor path (revoke, transfer, roster demotion, removal and the disable itself) shares this one predicate.

WHY TWO STATEMENTS:

The first statement locks every owner row at the scope; the second counts the healthy ones. Under READ COMMITTED each statement takes a new snapshot, so the count sees everything committed by a transaction this one waited for at the lock — including a concurrent DISABLE, which changes a memberships row rather than an owner row. A single locking statement would re-check only the locked rows after the wait (EvalPlanQual) and evaluate the membership subquery against its old snapshot, so two owners disabled concurrently would each still count the other and both succeed. The transaction must therefore be READ COMMITTED (refused otherwise, see requireReadCommitted); SERIALIZABLE would also be safe but is refused too, to keep one documented behaviour.

Returns whether principalID itself is a healthy owner at the scope, and how many OTHER healthy user owners remain. Callers refuse when the first is true and the second is zero.

### `errOwnerFloorIsolation`

errOwnerFloorIsolation refuses an owner-floor check outside READ COMMITTED.

### `requireReadCommitted`

requireReadCommitted refuses to run the owner floor under another isolation level: under REPEATABLE READ the counting statement would reuse the transaction's first snapshot and miss a concurrent disable (see lockScopeOwners).

### `lockAnyScopeOwners`

lockAnyScopeOwners is lockScopeOwners without the principal-kind and account-health filters: every LIVE owner assignment at the scope, whoever holds it.

It answers a different question from lockScopeOwners, and the floor needs both. lockScopeOwners asks "would a human still be able to administer this scope"; this asks "would the scope still have an owner ROW at all".

The second matters because ownership moves by TRANSFER, and transfer promotes the incoming owner from an incumbent. Drop to zero owner rows and there is no incumbent to transfer from, so the scope cannot be given an owner through the sanctioned path even though a human could still be assigned one directly.

### `wouldOrphanScope`

wouldOrphanScope reports whether removing this principal's owner grant would break EITHER floor invariant. They are separate, and refusing on either is strictly safer than picking one:

1. at least one USABLE HUMAN owner — the recovery floor. A machine principal cannot log in, so it must not satisfy this one.
2. at least one owner ROW of any kind — so transfer keeps an incumbent.

Worked through, because the two look redundant and are not:

```text
one user owner + one service owner, revoke the USER    -> refused by (1);
  a scope whose only remaining owner cannot authenticate is unadministrable
only a service owner, revoke it                        -> refused by (2);
  (1) does not fire, because the service principal was never counted
one user owner + one service owner, revoke the SERVICE  -> allowed;
  a usable human owner remains and rows remain
two user owners, revoke either                         -> allowed
```

Checking only (1) let the second row of that table through, which is how a scope reached zero owner assignments through the sanctioned admin path.

### `countUsablePlatformAdminsExcludingRole`

countUsablePlatformAdminsExcludingRole counts the live platform-admin assignments that would REMAIN if every assignment of excludeRoleID went away.

The platform floor is grant-based, so it is not only Revoke that can empty it. Deleting a custom platform role cascades its assignments (rbac_assignments references rbac_role_definitions ON DELETE CASCADE), and stripping that role's grants stops its holders from being admins at all — neither path goes through Revoke, so neither saw the floor.

The sequence that matters: create a custom platform role carrying admin.workspace.manage, assign it, use it to revoke the system Owner (the floor is satisfied, the custom role holds it), then delete the custom role. Nobody can administer the deployment, and every individual step was allowed.

Same predicate as the Revoke floor, including the usable-user join: an administrator who cannot authenticate is not a recovery path.

Pass 0 for excludeRoleID to count them all.

- `var n int`: LOCKED, for the same reason lockScopeOwners is. A lock-free count is not a floor check under READ COMMITTED: two concurrent DeleteRole calls for the only two floor-holding roles — or a DeleteRole racing the Revoke of the last system admin — each read the other as remaining, both commit, and the cascades leave zero usable platform admins.

  FOR UPDATE lives inside a CTE because Postgres refuses it alongside an aggregate at the same query level; the CTE is a separate level, so the rows are locked and then counted.

## principal_scopes.go

### `PrincipalScopes`

PrincipalScopes is the bulk row-filtering primitive for peer services: "at which scopes of this kind does the principal hold this permission?". Core uses it to filter team/project lists without keeping an RBAC copy.

The response carries the same fallback facts rbac.Allows applies per request — org-admin standing (org admins see every team/project of their org) and platform-admin standing (platform admins see everything) — so the caller can expand them against its business data, plus the rbac_version for exact cache invalidation: every delegation JWT embeds the version, so callers compare and refetch only when grants changed.

### `Store.ListPrincipalScopes`

ListPrincipalScopes resolves PrincipalScopes for a user. scopeKind must be a non-platform scope kind; permission is a catalog permission name.

### `Store.scopeIDsWithPermission`

scopeIDsWithPermission returns the distinct scope ids of the given kind where the principal's live assignments grant the permission.

## rbac_admin.go

### `rbacIDFallbackSeq`

rbacIDFallbackSeq disambiguates fallback public_ids minted in the same nanosecond.

### `newRBACPublicID`

newRBACPublicID generates a stable prefixed public_id for RBAC rows. The underlying idgen.GenerateSecureID may fail only when crypto/rand is broken; the fallback is then a clearly-marked timestamp+counter id — unique (a constant placeholder would trip the public_id unique index on its second use) though not cryptographically random. public_ids are identifiers, not secrets; every route that accepts one sits behind a credential check.

### `Store.ListRoles`

ListRoles returns role definitions, optionally filtered by scope kind and organization. Pass scopeKind == "" to list every scope, organizationID == 0 to list every org. System roles are always included.

### `Store.CreateRole`

CreateRole is frozen. The access model (docs/architecture/rbac.md) fixes the role set to a closed enum, so custom roles are no longer accepted.

The engine that composed them — catalog, role definitions, role grants and the admin UI's permission matrix — exists so operators can build roles. In production, across five organizations and 112 active memberships, none ever was: the audit log holds zero role.create rows. Freezing creation is what makes "fixed role set" a property of the system rather than a convention, and it must land with the write-surface retirement so the UI stops offering an action the API refuses.

The signature is kept so the handler and its route are unchanged; callers get a 409 with a message that says why.

### `Store.UpdateRole`

UpdateRole patches display_name and description on a non-system role.

### `Store.DeleteRole`

DeleteRole removes a non-system role. The DB cascade clears rbac_role_grants and rbac_assignments that referenced it.

- `total, err := countUsablePlatformAdminsExcludingRole(ctx, tx, 0)`: Deleting a role cascades its assignments, so this is a third way to empty the platform floor — one that never touches Revoke and so never met its check. See countUsablePlatformAdminsExcludingRole for the sequence: a custom platform role can be used to revoke the system Owner and then deleted, leaving nobody.

  Refuses only when this role ACTUALLY holds the floor. Comparing the count excluding it against the total matters: a deployment that has no platform admins yet (pre-bootstrap) would otherwise be unable to delete any role at all, since "remaining == 0" is true there for reasons that have nothing to do with the role.

### `Store.AssignmentScopeKind`

AssignmentScopeKind returns the scope kind an assignment was made at, or rbac.ErrAssignmentNotFound.

### `Store.Assign`

Assign upserts an assignment. If the principal already has the same role at the same scope, the existing row is returned with expires_at refreshed.

### `Store.AssignTx`

AssignTx is Assign inside the caller's transaction: the same checks and upsert, the same rbac_meta version bump and the same audit row, all committed (or rolled back) with the caller's other writes. Unlike Assign, whose audit row is best-effort after its own commit, a failed audit write here fails the transaction.

### `assignInTx`

assignInTx validates and upserts one assignment in tx. It is the single implementation behind Assign and AssignTx; the callers add the version bump and the audit row.

- `var roleScope, roleName string`: Confirm role exists and matches scope kind.
- `if roleName == "owner" && (in.ScopeKind == "org" || in.ScopeKind == "team") {`: Owner is not directly assignable at org or team scope.

  core.Role.IsAssignable already excludes Owner from the member API, because "a plain member upsert that could mint a second owner would put the two out of step and give the owner floor (R8) two answers" (core/internal/domain/team/team.go). Raw assignment was the door that argument missed: core authorizes an assignment write on authority over the target org alone (handlers/rbac/authority.go), and auth checked only that the role's scope kind matched — so an Org Admin could grant Org Owner directly, bypassing the transfer path and core's singular owner_id column.

  Ownership moves through transfer/recovery, which promotes and demotes in one transaction so core and auth stay in step.
- `if in.ExpiresAt != nil {`: Q16: a recovery principal may not be given an expiry.

  Assignments carry expires_at, and permission resolution simply stops reading the row once it passes — there is no revoke transaction for the owner floor or the platform-admin floor to intercept. An expiring sole Owner therefore becomes ineffective silently, and the scope is then stuck: transfer rejects an expired incumbent, and the orphan-claim path does not apply because owner_id is still set.

  Refusing where the expiry would be SET is the only place this can be caught. Existing rows were cleared by the schema.
- `var isRecoveryRole bool`: Matched the way the FLOOR matches, not by role name.

  The platform floor is grant-based: it counts any assignment whose role grants admin.users.manage, admin.workspace.manage or org.admin at platform scope. ReplaceRoleGrants lets a role take those permissions, so a platform-scope role that is not literally named "admin" can still hold the floor — and a name comparison would let it be assigned with an expiry and silently lapse out of the floor, which is the exact failure mode this guard exists to prevent.

  The owner arm matches the floor exactly: r.name = 'owner' AND r.is_system (lockScopeOwners). A custom role a tenant happens to name "owner" is not a recovery role and must stay expirable.
- `` upsert := ` ``: The uniqueness rule is a pair of partial indexes, so the upsert's conflict target depends on the scope: platform assignments dedupe on (principal, role), scoped assignments on (principal, role, scope). Selecting the arm upfront keeps the statement conflict-proof inside the version-bump transaction (a raised unique violation would abort it; the old two-attempt fallback relied on autocommit).

### `Store.Revoke`

Revoke deletes an assignment by public_id. Returns ErrAssignmentNotFound when no row matched. Refuses to revoke the last platform admin to keep administrative reachability.

- `if scopeKind == "platform" {`: Owner-floor enforcement: if this is the last platform-admin assignment (owner or any role granting org.admin / admin.users.manage on platform scope), refuse the delete so admin recovery stays possible. The read locks the qualifying assignment rows (FOR UPDATE OF a) so two concurrent revokes of the last two platform admins serialize instead of each counting the other as remaining and both proceeding.

  A REMAINING ADMIN MUST BE ONE SOMEBODY CAN ACTUALLY LOG IN AS.

  The count used to be over assignment rows alone, which let the floor be satisfied by a principal that cannot authenticate: a 'service' principal, a user id that no longer resolves, or a user whose account is deleted or suspended. Assign platform admin to user/999999999, revoke the last human owner, and the floor reports one admin remaining while nobody on earth can administer the deployment — the exact unrecoverable state this check exists to prevent, reached THROUGH the check.

  So: user principals only, joined to a live account, matching the deleted_at/disabled_at predicate the identity lookups use.

  Joined on u.id::text = a.principal_id rather than casting principal_id to bigint. principal_id is TEXT and holds non-numeric values for service principals; casting it would error on those rows, and SQL does not promise the principal_kind filter is evaluated first.
- `if (scopeKind == "org" || scopeKind == "team") && roleName == "owner" &&`: Scoped owner floor (R8) for org and team.

  Revoking an owner assignment through this path used to skip the floor entirely: only the platform branch above checked anything, so an org admin could strip their org's last owner and leave it unadministrable. The predicate, its row lock and its principal-kind filter live in lockScopeOwners, shared with the membership-removal and roster-sync paths — three copies had already drifted apart.

  Runs for EVERY principal kind, not just users.

  It used to require principalKind == "user", on the reasoning that revoking a machine principal's owner grant cannot orphan a scope a human still owns. True — but it assumed a human owner exists, which is the very thing the floor is there to verify. AssignInput.Validate lets an api_key or service principal hold owner, so a scope whose SOLE owner is a machine principal fell straight through to the unconditional DELETE and was left with zero owner rows — after which transfer has no incumbent to promote from.

  A machine principal still does not COUNT as a remaining owner for the recovery floor; that distinction lives in wouldOrphanScope, which now checks both invariants.

### `Store.ListAssignments`

ListAssignments returns assignments filtered by principal and/or scope. Pass empty principalKind/principalID or empty scopeKind to skip a filter.

### `Store.withVersionBump`

withVersionBump runs fn and the rbac_version bump in one transaction. Consumers key their permission caches on rbac_version, so a policy mutation that commits without its bump would be served stale until the next unrelated write; the shared transaction makes that separation impossible.

### `bumpRBACVersion`

bumpRBACVersion advances rbac_meta.schema_version in tx, so cached permission snapshots are invalidated when tx commits.

### `_`

Compile-time check that scanRow accepts both \*sql.Row and \*sql.Rows.

## rbac_admin_ext.go

### `roleClosureCTE`

roleClosureCTE expands every role id to itself plus everything it transitively inherits from. Joining grants through the closure makes custom roles (which hold permissions only via inheritance) resolve in the snapshot, the authorize gate, and the bulk scope reads alike.

### `RoleHierarchyEdge`

RoleHierarchyEdge mirrors one inheritance edge.

### `ErrRoleHierarchyCycle`

ErrRoleHierarchyCycle is returned when an edge would create a cycle.

### `Store.AddRoleInheritance`

AddRoleInheritance creates an inheritance edge after checking both roles exist, share a scope kind, and the edge does not close a cycle.

- `var childScope, parentScope sql.NullString`: The subqueries yield NULL for a role that does not exist.
- `if childSystem.Bool {`: Phase 2: a fixed role set whose members can be re-parented is not fixed. Pointing `member` at `admin` changes what every member holds — a role edit by another name, and exactly what the frozen enum prevents.

  Only the CHILD is guarded. A custom role inheriting FROM a system role does not mutate the system role, and custom roles are themselves frozen, so that direction cannot introduce anything new. The table holds zero rows in production either way.
- `var cycles bool`: Cycle check: if anything the parent (transitively) inherits from is the child, the new edge closes a loop.

### `Store.DeleteRoleInheritance`

DeleteRoleInheritance removes an inheritance edge.

### `RoleHierarchyRef`

RoleHierarchyRef is a compact role reference used by detail payloads.

### `RoleDetail`

RoleDetail extends a role definition with hierarchy + grant metadata — the shape the admin role editor renders.

### `Store.GetRoleDetail`

GetRoleDetail returns one role with hierarchy + permission metadata.

### `Store.ListRoleDetails`

ListRoleDetails returns RoleDetail for every role matching the filters.

### `PermissionInheritedRef`

PermissionRoleRefs returns the roles granting a permission: directly, and via inheritance (with the direct-granting ancestor recorded).

### `EffectivePermissionRow`

EffectivePermissionRow is one (assignment, permission) pair for the principal inspector, inherited permissions included.

### `Store.EffectivePermissionsForPrincipal`

EffectivePermissionsForPrincipal expands a principal's live assignments into (assignment, permission) rows through the role closure. principalKind is "user" or "api_key".

### `Store.TransferOwnership`

TransferOwnership atomically promotes toUserID to Owner at the scope and demotes fromUserID to Admin. fromUserID must currently hold Owner there. Platform ownership is not transferable through this API (the SYSTEM_ADMIN_EMAIL seed is the canonical platform-owner path).

### `Store.TransferOwnershipInOrg`

TransferOwnershipInOrg is TransferOwnership with the scope's organization as core knows it (orgID; 0 when the caller does not say). At org scope the organization is the scope itself. At team scope core's id is authoritative (auth has no team table); without it the incumbent owner grant's organization_id is used, and a team whose organization cannot be resolved is refused (rbac.ErrInvalidScopeID): the transfer must lock the recipient's membership there, and a grant without the id would escape the disable owner floor and the disabled-membership RBAC filter.

- `if scopeKind == "org" {`: The owning organization. Read before any lock (it only selects which membership rows to lock); org scope is the org itself.
- `locked, err := lockMembershipsTx(ctx, tx, orgID, fromUserID, toUserID)`: Lock both membership rows in the owning organization FIRST, in user-id order (lockMembershipsTx — the order SyncMembershipState and SyncOrgMemberRemoval take a membership row before any owner row), at org AND team scope. A concurrent disable of the recipient either commits before this read (and the transfer is refused) or waits for the transfer to commit (and then its owner floor counts the new owner). A disabled membership is no membership: it can neither receive ownership nor be written back to 'active' below.
- `var fromIsOwner bool`: The incumbent's owner grant. Both replacement grants carry orgID, the organization the disable owner floor and notUnderDisabledMembership read.
- `var grantOrgRef any = orgID`: organization_id references auth's organization mirror: an org core has not mirrored yet is written as NULL rather than failing the transfer.
- `{toPrincipal, ownerRoleID},`: promote first: the floor never dips
- `if scopeKind != "org" {`: Move the membership rows with the grants, in the SAME transaction — but ONLY at org scope.

  A grant without a membership is not a usable ownership: membership is what PUT /v1/me/active-organization checks (IsOrgMember), so a new owner who has an owner assignment but no membership row can never switch into the organization they own — and impersonate-owner, which resolves its target from that ownership, lands the operator in whatever org the owner was already in. Observed against a live stack: transferring org 5 to a non-member moved the RBAC rows correctly, then the new owner's switch into org 5 answered 403 and they kept administering org 1.

  Core deliberately mirrors nothing on this path (its async outbox lands after the transfer and overwrites it), so this transaction is the only place both halves can move together.

  The scope guard is not a nicety. `memberships.organization_id` is bound from scopeID, which is only an organization id when scopeKind is "org". At team scope scopeID is the TEAM id, so this block used to write a membership row for whatever organization happened to share that number: transferring team 2 granted its new owner OWNER membership of organization 2 — an unrelated org — and where no such org existed it failed the foreign key and 500ed the whole transfer instead. Teams have no membership mirror in auth (their roster lives in core, their grants in rbac_assignments), so there is nothing to move here for them.

### `Store.finishOwnershipTransfer`

finishOwnershipTransfer bumps the snapshot version, commits, and audits. Shared by the org path (which syncs memberships first) and every other scope (which has no membership mirror to sync).

The caller's deferred rollback stays armed. On failure it rolls the whole transfer back; after a successful Commit it is a no-op (Rollback on a committed transaction returns ErrTxDone, which the caller discards).

### `Store.ReplaceRoleGrants`

ReplaceRoleGrants replaces a custom role's direct permission grants with exactly permissionIDs. System roles are immutable — their grants are the seeded catalog. Unknown permission ids fail the whole write.

- `hadPlatformAdmins := false`: Whether the deployment had ANY usable platform admin before this write. Without it a pre-bootstrap deployment (zero platform admins by definition) could not edit any role's grants at all, because "none remain" is true there for reasons unrelated to the write.
- `var wouldLapse bool`: Q16 from the other direction.

  Assign refuses to give an EXPIRY to a role that holds a recovery floor. That closes the order "make it a floor role, then assign it expiring", and leaves the reverse open: assign a harmless custom role with an expiry, then grant it admin.workspace.manage here. The role becomes a floor holder with a live assignment that will silently lapse — exactly the state Assign exists to prevent, reached by reordering two legal writes.

  Evaluated AFTER the new grants are inserted and inside the same transaction, so it sees the grant set this call is actually creating, and refusing rolls the whole replace back.

  Matched the way the floor matches, not by role name — same predicate as Assign's guard, with the platform-scope arm applied to the ASSIGNMENT's scope.
- `remainingAdmins, err := countUsablePlatformAdminsExcludingRole(ctx, tx, 0)`: The platform floor, from the grant side.

  DeleteRole checks this because deleting a role cascades its assignments. Replacing its GRANTS is the same thing by a quieter route: the assignments survive, and simply stop conferring administration. Revoke the system Owner, then replace the last floor-holding custom role's grants with an empty list, and the deployment has no usable platform admin — every step allowed, and no row deleted anywhere.

  Evaluated AFTER the new grants are in, so it sees the role as this call leaves it: a replace that KEEPS a floor permission is fine, and one that drops the last of them is refused. Excluding roleID from the count would be wrong here for exactly that reason — pass 0 and let the fresh grants speak.

  Locked, like DeleteRole's, so two concurrent strips cannot each read the other as remaining.

### `Store.ReassignPrincipalGrants`

ReassignPrincipalGrants moves every live assignment from one user principal to another — the grant-carrying half of an admin "merge users" operation. Collisions (the target already holds the same role at the same scope) are dropped rather than duplicated. Returns rows moved.

### `Store.recordAudit`

recordAudit appends one audit row. Best-effort by design: the mutation it describes has already committed, and a missing audit row must not fail the caller — but the gap is logged so operators can see audit coverage erode instead of discovering it during an investigation.

### `auditExecer`

auditExecer is a pool or a transaction.

### `insertAudit`

insertAudit writes one audit row through exec: the pool for recordAudit's best-effort trail, or the mutation's own transaction (AssignTx), where the row commits or rolls back with the change it describes.

### `AuditLogQuery`

AuditLogQuery filters the audit list.

### `AuditLogEntry`

AuditLogEntry is one append-only audit row.

### `AuditLogPage`

AuditLogPage is one page of audit rows plus pagination metadata.

### `Store.ListAuditLog`

ListAuditLog returns a filtered page of audit rows, newest first.

## refresh_rotation.go

A session is a chain of refresh tokens that share a `session_id`. It is live while one of them is neither revoked nor expired, so every place that revokes refresh tokens (sign-out, a new password, an administrator, a directory suspension) ends the session's access tokens too, and there is no second list to keep in step.

### `liveSessionSQL`

The condition that ties an access token to its session. It runs in the query that loads the person, so it costs no extra round trip. `r.user_id = u.id` keeps a token from borrowing someone else's session.

### `sessionClaim`

The `sid` claim. No claim means a token issued before sessions had an id, or an impersonation token from core: those last until they expire. A claim that is not an id is refused, never treated as missing.

### `Store.RevokeRefreshToken`

Ends the whole session the token belongs to, also when the token was already replaced by a refresh. A refresh token from before sessions had an id ends alone.

### `Store.RevokeUserSessions`

Ends every session of the Tokevo user an identity-provider account maps to. A password reset calls it so sessions minted by emailed-code sign-in (which Keycloak knows nothing about) end with the Keycloak ones.

### `Store.revokeRefreshTokens`

Takes the person's row before it revokes. RotateRefreshToken holds a share lock on that row, so a refresh that is running either commits first, and its new token is revoked here, or finds its token revoked. Without the lock the new token would be invisible to the update and the session would survive the sign-out.

### `Store.RotateRefreshToken`

- `defer func() { _ = transaction.Rollback() }()`: no-op once committed

## scope_role_grants.go

### `ScopeRoleGrant`

ScopeRoleGrant binds a role to a scope: every principal "in" the scope (any live assignment there; platform = everyone) inherits the role's permissions at that scope. The permission snapshot unions these with direct assignments.

### `AttachScopeRoleInput`

AttachScopeRoleInput is the write shape for AttachScopeRole.

### `AttachScopeRoleInput.validate`

- `if in.ScopeID == nil || *in.ScopeID <= 0 {`: Both are concrete scopes: ck_auth_scope_role_grants_scope_id_nullability requires an id for every non-platform kind. 'team' returned with the schema.

### `Store.AttachScopeRole`

AttachScopeRole binds a role to a scope. The role's scope_kind must match.

- `if roleIsSystem {`: Phase 2: attaching a system role to a scope grants it to every current and future member of that scope at once — an implicit mass assignment that bypasses the per-principal path the owner floor and the audit log both watch. Zero rows exist in production; close it with the rest of the derived-role surface.

### `Store.DetachScopeRole`

DetachScopeRole removes a grant by public id.

### `Store.ListScopeRoleGrants`

ListScopeRoleGrants returns live grants, optionally filtered by scope.

### `sweepOwnerFloorGuard`

sweepOwnerFloorGuard matches expired assignment rows the sweep must keep: an 'owner' assignment whose scope has no other live owner. Deleting such a row would erase the scope's only owner of record (R8); it stays — still inert for reads — until an operator transfers ownership.

### `Store.SweepExpiredGrants`

SweepExpiredGrants hard-deletes expired assignments and scope grants. Expired rows are already inert (every read filters them); the sweep is hygiene so the tables don't accrete forever. Expired last-owner assignments are skipped (see sweepOwnerFloorGuard) and reported so the caller can surface them to operators. Returns (removed, skipped).

## second_factors.go

### `Store.StartSecondFactor`

Replaces an unconfirmed secret, so a person who lost the key can start again. A confirmed one is never replaced: that would let a session remove the factor without a code.

### `Store.ConfirmSecondFactor`

Takes the sealed secret the code was checked against. If another tab started again meanwhile, nothing is confirmed and the caller is told to start again.

### `Store.UseSecondFactorStep`

One conditional UPDATE. Of two requests with the same code, only one changes the row.

### `Store.RemoveSecondFactor`

`actorID` is the account's own id, the id of an administrator, or 0 for the command on the host. The audit row is written in the same transaction.

### `Store.recoveryCodeHash`

An HMAC, not Argon2id: a code has 80 random bits, so there is nothing to guess, and a slow hash would have to run once per stored code.

## service_accounts.go

Agents on service accounts.

Every write here runs in one transaction with the rows it depends on, and every write is audited (rbac_audit_log, target_kind = 'service_account'). Authorization is the application service's job (serviceaccount.Authority): these methods trust their caller and scope every statement to orgID so a public id from another organization reads as not found.

### `CreateServiceAccountParams`

CreateServiceAccountParams is one agent plus its optional first key.

### `ServiceAccountUpdate`

ServiceAccountUpdate is a partial edit. Nil fields are left alone.

### `ServiceAccountEvent`

ServiceAccountEvent is one audit row about an agent.

### `Store.ListServiceAccounts`

ListServiceAccounts returns an organization's live agents, by name.

### `Store.GetServiceAccount`

GetServiceAccount resolves one live agent of orgID by public id.

### `Store.TeamInOrganization`

TeamInOrganization reports whether teamID is a team of orgID. Core owns teams; auth knows them through their team-scope assignments, and every team has at least its owner's.

### `Store.TeamsInOrganization`

TeamsInOrganization narrows teamIDs to the teams of orgID, the same test as TeamInOrganization for many ids in one round trip. Team ids are global, so a caller's team buckets can name teams of other organizations; those drop out.

### `Store.OrganizationBillingSubject`

OrganizationBillingSubject returns the org's public id, the payer every agent key is bound to. Archived or deleted organizations answer not found.

### `Store.CreateServiceAccount`

CreateServiceAccount writes the backing principal, the account and its optional first key in one transaction, then audits.

### `Store.UpdateServiceAccount`

UpdateServiceAccount applies a partial edit under the revision CAS.

- `captureChanged := captureMode != cur.CaptureMode.Stored()`: A capture change is its own audit event: who lowered or raised an agent's recording is what an organization asks about later.

### `Store.SetServiceAccountDisabled`

SetServiceAccountDisabled disables or re-enables an agent. Disabling refuses every key at once: ValidateAPIKey requires the account live.

### `Store.DeleteServiceAccount`

DeleteServiceAccount revokes every key and soft-deletes the agent. The backing principal stays (disabled) so usage history keeps resolving.

### `Store.ListServiceAccountKeys`

ListServiceAccountKeys returns every key an agent has held, newest first.

### `Store.CreateServiceAccountKey`

CreateServiceAccountKey mints one more key for an existing agent.

### `Store.RevokeServiceAccountKey`

RevokeServiceAccountKey revokes one key of one agent.

### `Store.ListServiceAccountActivity`

ListServiceAccountActivity returns an agent's audit trail, newest first.

### `Store.IsServiceAccountKey`

IsServiceAccountKey reports whether rawKey is a live agent key. The auth dispatcher uses it to keep agent keys off account routes without a full credential validation (and its last_used_at write) on every such request.

## service_tokens.go

### `Store.CreateServiceToken`

CreateServiceToken inserts a row into tokevo_auth.service_tokens. The caller must supply the precomputed hash; the plaintext is never persisted. Returns the freshly-stored token row (without the secret).

- `stored.Prefix = token.Prefix`: Prefix and Suffix are derived from the plaintext; the caller can re-inject Suffix after this returns so listings can show last-6.

### `Store.ListServiceTokens`

ListServiceTokens returns service tokens optionally filtered by name and audience. Empty filters return all tokens (active and revoked) ordered by created_at DESC.

### `Store.RevokeServiceToken`

RevokeServiceToken sets revoked_at on the matching row.

### `Store.ValidateServiceToken`

ValidateServiceToken looks up a token by its plaintext, returning the row when it is active. Returns servicetoken.ErrNotFound / ErrRevoked / ErrExpired as appropriate. The token is not stored; only its hash is.

## signin_settings.go

### `SignInSettingKeys`

SignInSettingKeys are the only switches the table can hold. Mirrored by the table's CHECK constraint; checked here too so a bad key is a clear error rather than a constraint violation.

### `Store.ListSignInOverrides`

ListSignInOverrides returns every stored override, keyed by switch name.

### `Store.SetSignInOverrides`

SetSignInOverrides stores several overrides in one transaction, so a save that changes two switches never lands half-applied.

### `Store.ClearSignInOverrides`

ClearSignInOverrides removes the named overrides, or every override when no key is given. A cleared switch falls back to the env default.

## sso.go

### `Store.RemoveSSODomain`

RemoveSSODomain drops one domain from the organization's connection. A connection left without domains is disabled: it can no longer vouch for anyone, and enforcement would otherwise apply to nothing.

### `Store.RecordSSOAliasDomains`

RecordSSOAliasDomains appends domains to the alias's history; it never removes any.

### `Store.AnySSOProvenance`

AnySSOProvenance reports whether any connection has ever existed. Accounts a since-deleted connection created still need checking, so this reads the append-only history, not the live connections.

### `Store.SSOAliasDomains`

SSOAliasDomains returns every domain the alias's connection has covered.

### `Store.storedEmail`

storedEmail returns the email on the row for (issuer, subject), and whether the row exists.

## store.go

### `ErrNotOrgMember`

ErrNotOrgMember is returned by SetActiveOrganization when the caller is not an active member of the requested organization.

### `ErrAccountSuspended`

ErrAccountSuspended is a valid credential of an unusable account (suspended, deleted, or removed during resolution). It is an ErrInvalidCredential to every caller that does not ask.

### `DefaultRebindIssuers`

DefaultRebindIssuers are the issuers accounts may be moved away from: the GitHub sign-in and an operator's pre-provisioned row (pending://…). Only an account under one of these may be re-keyed to a new sign-in identity by its verified email (TOKEVO_AUTH_REBIND_FROM_ISSUERS overrides; a trailing \* is a prefix).

### `StoreConfig.APIKeyLastUsedInterval`

APIKeyLastUsedInterval debounces api_keys.last_used_at: an accepted key is stamped at most once per interval (apikey_last_used.go). Zero writes on every validation.

### `Store.oidc`

oidc is the optional Keycloak / RS256 validator. When non-nil, IdentityFromBearer routes tokens whose alg header is RS256 to this validator instead of the HMAC path, and upserts new subjects into the configured auth schema's users table on first hit.

### `Store.loginCheck`

loginCheck applies organization SSO to every session credential (application.SSOService.CheckLogin): a brokered login must stay inside its connection's domains, and an enforced domain admits nothing else.

### `Store.brokerCheck`

brokerCheck holds a realm account to the domains of every organization provider it is linked to; it runs when a subject is first seen or its email changes (application.SSOService.CheckAccountProvenance).

### `Store.lastUsedInterval`

lastUsedInterval and lastUsed debounce api_keys.last_used_at; see apikey_last_used.go.

### `Store.rebindExact`

rebindExact and rebindPrefixes are the issuers an account may be re-keyed away from by verified email (SetRebindIssuers). Empty: never.

### `Store.SetRebindIssuers`

SetRebindIssuers sets the issuers UpsertUser may re-key an account away from. An entry ending in \* matches by prefix.

### `Store.AttachOIDCValidator`

AttachOIDCValidator installs the OIDC validator on the store. Must be called before IdentityFromBearer can accept RS256 tokens.

### `Store.SetBrokerCheck`

SetBrokerCheck installs the broker-link check (see brokerCheck).

### `Store.SetLoginCheck`

SetLoginCheck installs the organization SSO check on session credentials.

### `Store.OIDCReady`

OIDCReady returns true when the OIDC validator is configured and has fetched at least one signing key.

### `Identity.PublicID`

PublicID is the account's stable id (usr_…), set on the OIDC path for connected applications. Not part of the identity response.

### `Identity.KeyClass`

KeyClass mirrors api_keys.kind ("inference" | "management") for API-key principals and is empty for every other credential shape. The gateway reads it to enforce class routing: a management key is refused on inference route policies. Empty must therefore never be treated as "management".

### `Identity.BillingSubjectID`

BillingSubjectID is the canonical billing subject (core organizations.public_id, `org_…`) that PAYS for requests made with this credential. Contract BS-1/PB-7.

It is resolved differently per credential shape, and the difference is the point:

- API KEY: the key's own immutable binding (PB-2). Never the owner's live active org — that would be a mutable payer, which is a cost-shifting vector and makes historical spend un-attributable.
- SESSION BEARER: the caller's active org. A session is not a long-lived credential whose payer can be pinned at mint, and org membership legitimately confers access to that org's shared credit pool. PB-5 is satisfied because the value comes from server-side state (users.active_organization_id, writable only through a membership-checked endpoint), not from anything the caller puts on the request.

Empty means unbound ⇒ free-models-only (PB-3). It must never be back-filled from OrganizationID by a consumer: that column is numeric and ambiguous between two stores (BS-3).

### `Identity.AgentType`

AgentType / AgentID / AgentRevision are the key's manual agent classification (contract/agentattr) at the moment the credential was validated. Empty/zero for non-API-key credentials and unassigned keys. The gateway mints them into the tokevo.principal.agent_\* claims; core stamps them on the usage fact.

### `Identity.ServiceAccountID`

ServiceAccountID is the owning agent's public id (sa_…) when the credential is an agent key; empty otherwise. ID is then the agent's backing principal, never a person.

### `Identity.CaptureCap`

CaptureCap is that agent's data-capture ceiling, read live with the key like the agent itself: inherit, metadata_only or off. Empty for every credential that is not an agent key.

### `Identity.PrincipalKind`

PrincipalKind is "service" for an agent's backing principal and "human" (or empty, for shapes that do not read it) for a person.

### `Identity.IsServicePrincipal`

IsServicePrincipal reports whether the identity is an agent's backing principal. Account routes refuse it: an agent key calls models, nothing else.

### `OpenStore`

- `bound, berr := dbutil.WithSearchPath(cfg.DSN, schema)`: Bind the connection pool to the target schema via Postgres' `search_path` runtime option. After this every query in this file can reference tables unqualified — Postgres resolves them to the configured schema.

### `Store.ListUserOrganizations`

ListUserOrganizations returns the active organizations the user belongs to, flagging which one is currently active. Sourced from auth's own mirror (memberships + organizations) so the switcher stays consistent with the active_organization_id the gateway enforces.

### `Store.SetActiveOrganization`

SetActiveOrganization points the user's active organization at orgID after confirming an active membership exists. The membership check both authorizes the switch and guarantees the active_organization_id FK (-> organizations) holds. Returns ErrNotOrgMember when the caller is not a member.

The check and the write share one READ COMMITTED transaction that locks the membership row FOR SHARE first. A concurrent disable or removal holds that row FOR UPDATE until it commits, so the switch waits, then re-evaluates the predicate on the committed row (status 'disabled' or the row gone) and refuses — it can no longer write an org that the disable's clearActiveOrgTx has just cleared. Lock order matches the membership transactions: memberships row, then users row. A personal org is a membership like any other, so switching to it is unaffected.

### `Store.IsOrgMember`

IsOrgMember reports whether the user holds an active membership in orgID. It is the read-only twin of SetActiveOrganization's membership check (same predicate, no UPDATE) — used to authorize pinning a new API key to an explicitly-requested org without moving the caller's active org.

### `upsertUserReturning`

upsertUserReturning is the column list every UpsertUser branch returns; callers append one extra expression reporting whether the row was inserted.

### `Store.UpsertUser`

- `` out, _, err := scanUser(s.db.QueryRowContext(ctx, ` ``: Fast path: the (issuer, subject) pair already owns a row — refresh the mutable profile fields, matching the previous ON CONFLICT DO UPDATE semantics (soft-deleted rows included, as before).
- `exact, _ := json.Marshal(nonNilStrings(s.rebindExact))`: Rebind path: no row owns this (issuer, subject) yet, but the IdP vouched for the email (email_verified) and exactly one live user carries it under a DIFFERENT issuer. Re-key that row instead of inserting a duplicate. This is what lets a Keycloak realm switch (new issuer URL + new subject UUIDs) and re-provisioned invited accounts converge on the existing user — memberships, RBAC grants and API keys all hang off users.id and survive untouched. Zero or 2+ email matches fall through to a fresh insert: guessing between ambiguous rows would risk binding the login to someone else's account. Same-issuer matches never rebind — within one realm the subject is the identity, and email reuse there must not steal rows. Only an account under an issuer Tokevo has moved away from may be re-keyed (DefaultRebindIssuers): an email match alone never links an identity from anywhere else.
- `if !errors.Is(err, sql.ErrNoRows) && !isUniqueViolation(err) {`: A unique violation means a concurrent request claimed the (issuer, subject) pair between our fast path and here; the insert below resolves to that row via ON CONFLICT.
- `var inserted bool`: New principal: first login of an identity we cannot link to any existing account. ON CONFLICT keeps concurrent first logins of the same identity converging on one row.
- `if err := s.ensurePlatformMember(ctx, out.ID); err != nil {`: Every principal holds the platform Member baseline from birth (platform.organization.view etc.) — previously seeded by core's post-login materializer; with auth owning identity AND RBAC the grant happens where the user is created. Best-effort: a miss is repaired by the next sweep/seed, and must not fail the login.

### `Store.ensurePlatformMember`

ensurePlatformMember grants the platform/member system role when the user holds no platform-scope assignment yet. Idempotent.

### `Store.ensurePlatformMemberTx`

ensurePlatformMemberTx is ensurePlatformMember inside the caller's transaction (AssignTx: the same audited write, version bump and audit row), so a new local account and its baseline commit together on the caller's connection, without borrowing another one from the pool.

### `Store.CreateAPIKey`

- `defer func() { _ = tx.Rollback() }()`: no-op once committed

### `insertAPIKey`

insertAPIKey is the ONE api_keys INSERT statement.

It takes a rowQuerier rather than the pool so the mint that must re-prove PP-3's owner view can run it on that verification's TRANSACTION (CreateAPIKeyVerifyingOwnerView). Two copies of this statement would be the obvious alternative and the wrong one: the copy on the transactional path is exactly the one whose column list must not drift.

- `` row := q.QueryRowContext(ctx, ` ``: billing_subject_id and provisioning_intent_id are mutually exclusive in practice (bound vs pending_org) but the INSERT does not enforce that: the caller that resolves the binding is the one that knows which case it is, and a CHECK here would have to be relaxed the moment an intent activates and writes both. Agent classification is optional at mint. When present the row starts at revision 1 and the audit trigger records that first assignment; when absent every agent column stays NULL and the revision is 0, which is what the edit endpoint's expected_revision compares to. An agent key has no user owner: user_id stays NULL and the owning service account and its container are recorded instead, exactly the schema shape its single-owner CHECK and container triggers enforce. It carries no agent classification (ck_api_keys_service_inference).

### `Store.ListAPIKeysByIDs`

ListAPIKeysByIDs returns the user's keys whose ids are in ids (system keys included), newest first. The predicate is user_id AND id, so an id the user does not own is simply absent from the answer.

### `Store.FindActiveSystemAPIKey`

- `` row := s.db.QueryRowContext(ctx, ` ``: disabled_at is filtered too: "get or create an ACTIVE system key" must not hand back a key an operator disabled — otherwise the caller receives a credential every validation path refuses.

### `Store.SetAPIKeyDisabled`

SetAPIKeyDisabled flips the key's reversible disabled state and returns the updated row. The bool is false when no live key matched — either the id does not exist or the key is REVOKED, which is terminal: a revoked key can never be re-enabled, so the WHERE clause refuses it here as well as in the application-layer pre-check.

Disabling is idempotent: COALESCE keeps the original disabled_at instant so a double-click cannot reset the audit trail. Enabling clears the column unconditionally (enabling an already-enabled key is a no-op write).

- `tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})`: Re-enabling clears the reason with the instant. A key an organization disabled with the owner's membership does not match: only the membership sync turns it back on, so the owner cannot re-arm a key in an org that has switched them off.

  Re-enable: lock the owner's membership in the key's organization FIRST (lockMembershipsTx, the lock every membership writer takes before the keys) and refuse while it is disabled. A disable that commits first is seen after the wait; one that starts later waits for this commit and then turns the re-enabled key off with its own reason. The refusal changes nothing: the key keeps the instant and the reason (NULL: the owner's own switch) it had.
- `` key, ok, err := s.setAPIKeyDisabledRow(ctx, tx.QueryRowContext(ctx, ` ``: The binding the lock was taken for must still be the key's binding.

### `Store.IsPlatformAdmin`

- `` rows, err := s.db.QueryContext(ctx, ` ``: Role permissions expand through the inheritance closure so a custom platform role inheriting from Admin/Owner also counts.

### `apiKeyColumns`

apiKeyColumns is the single projection every api_keys read/RETURNING uses.

attributed_team_id is computed, never stored: attributedTeamSQL resolves the explicit default_team_id or, for a key that predates the team question, the owner's derived team — the very expression ValidateAPIKey puts in the delegation claim. Reporting it here is what lets the key list say "this key attributes to team X" truthfully for a legacy key whose stored column is NULL, instead of "no team attribution" while its spend lands on a team. Keeping it in one place is what stops a new column (kind, disabled_at — the schema) from being surfaced by some queries and silently dropped by others, which would make a key look enabled on one code path and disabled on another. The binding columns are part of the same projection for the same reason: a read path that dropped billing_subject_id would report a bound key as unbound, i.e. as free-tier, and a read path that dropped provisioning_intent_id would report a pending_org key as legacy-unbound — the exact conflation PB-12 forbids.

provisioning_state is resolved through the intent, never stored on the key: a copy would go stale the instant core advanced the intent, and the whole point of the column is to answer "may this key serve inference right now". The correlated subquery costs nothing on the overwhelmingly common path because provisioning_intent_id is NULL there.

### `scanAPIKey`

scanAPIKey expects both owner columns to arrive already coalesced to 0.

api_keys.user_id became NULLable in the schema: a service-account-owned key records its owner in service_account_id and leaves user_id NULL. Key.UserID is a plain int64, so a NULL would fail the scan with an opaque conversion error rather than a clean result. Two of the three callers filter on `user_id = $1`, which no NULL row can satisfy, but FindAPIKeyByID selects on the id alone and would hit the first service-account key written. Coalescing in the query — the same thing the nullable organization_id has always done here — keeps "no user owner" reading as 0 for every caller.

### `Store.IdentityFromBearer`

- `if looksLikeAPIKey(rawToken) {`: API keys (Tokevo-minted sk_live_\* / sk_test_\* / sk-\* tokens) must dispatch to ValidateAPIKey before the JWT parsers run — otherwise the gateway's identity-resolution call (GET /api/auth/identity with Authorization: Bearer sk_live_...) tries to parse the API key as a JWT, fails, and returns 401. ValidateAPIKey hashes the raw token and looks it up in tokevo_auth.api_keys; mirrors the dispatch shape tokevo-core's auth middleware (isLikelyAPIKeyToken) uses.
- `if alg, headerErr := oidc.PeekAlgorithm(rawToken); headerErr == nil && alg == "RS256" {`: Peek the JWT header so RS256 tokens issued by an external OIDC provider (Keycloak today) get routed to the OIDC validator, while HS256 self-signed tokens stay on the HMAC path. If we can't read the header, fall through to the HMAC code so behavior matches pre-OIDC.
- `return Identity{}, false, ErrInvalidCredential`: A token with a valid signature but no users row is NOT an identity. Fabricating one from claims here let the gateway mint delegations for nonexistent users, which core's self-heal then mirrored as placeholder principals on every request — the June 2026 invite-flow runaway that minted 200+ duplicate users for a single invitee. Reject instead; the caller must re-authenticate through the IdP so the OIDC path can (re)provision a real account.
- `if err := s.checkLogin(ctx, identity.Email, ""); err != nil {`: Tokens auth signs itself (emailed code, preview) never come through an organization's provider, so an enforced domain refuses them.

### `Store.restrictSessionWorkspace`

Keep account-level access available for verified-domain enrollment while assigning a workspace and billing subject only to active members.

### `Store.identityFromOIDCBearer`

identityFromOIDCBearer validates an RS256 OIDC token, ensures the subject has a row in tokevo_auth.users (upserting on first hit), and returns the canonical identity. Token validation failures map to ErrInvalidCredential; signing keys that cannot be fetched do not, because nothing was validated.

### `Store.IdentityFromOIDCClaims`

IdentityFromOIDCClaims resolves validated realm claims to a live account: upsert (refresh, re-key or create), then every account rule a session must pass. Shared by session bearers and connected-application eligibility, so an application's sign-in is held to the same rules as Tokevo's own.

- `if err := s.checkLogin(ctx, claims.Email, claims.IdentityProvider); err != nil {`: Before any account is created or rebound: an organization's provider may only vouch for its own verified domains, and an enforced domain may only sign in through its organization's provider.
- `if s.brokerCheck != nil {`: A login without the claim (a realm password, Keycloak's own page) can still be an account an organization's provider created for an address outside its domains. Ask Keycloak for the account's provider links whenever Tokevo first meets the subject or its email changes.
- `if disabled, derr := s.userDisabledByID(ctx, user.ID); derr != nil {`: A suspended or deleted account must not resolve to a live identity, even though the IdP still vouches for the token. The API-key/HMAC paths gate on disabled_at inline in SQL; the OIDC path upserts unconditionally (to keep the profile fresh for re-activation), so the suspend check lives here. Rejecting mid-flight means an admin's deactivate takes effect on the user's very next gateway request, not only when their token expires.
- `subject, err := s.sessionBillingSubject(ctx, user.ID, user.ActiveOrganizationID)`: The payer for a session credential is the caller's active org (see Identity.BillingSubjectID). A lookup failure or an org-less user leaves this empty, which reads as unbound ⇒ free-models-only (PB-3) — the fail-closed answer, and never a fallback to the numeric org id.

  Resolved through sessionBillingSubject so this path applies the SAME admissibility rule as the HMAC path's sessionIdentityColumns: active membership in a live, non-archived org. organizationPublicID would have been wrong here — it checks the ORG is admissible but not that the caller is still a MEMBER, which is the former-member cost-shifting hole documented on sessionBillingSubject.

  The error is PROPAGATED, not discarded. "No admissible payer" already has its own representation (an empty subject, from no matching row), so an error here is a database failure — and answering it with an empty subject would silently reclassify a paying session as unbound for the duration of the blip. The HMAC path fails the whole identity lookup on a database error because the subject rides in the same query; this makes the OIDC path agree.

### `Store.ValidateAPIKey`

- `probe := apikey.Key{`: A pending_org key is LIVE (not revoked, not disabled, not expired) so it passes the WHERE above — which is why the refusal is evaluated here on the scanned row rather than added as another predicate. It has to be: PP-2 demands a DISTINCT answer (503 while provisioning, 403 once it cannot succeed), and a WHERE clause can only produce "no row", i.e. 401 "bad credential", which would send the caller off to regenerate a key that is in fact perfectly good and merely not ready.

  The last_used_at stamp is deliberately skipped on this path, exactly as it is for a disabled key: a credential that was refused was not used.
- `s.touchAPIKeyLastUsed(ctx, out.APIKeyID)`: Debounced: at most one write per key per lastUsedInterval, so the column reads "used within the interval" (apikey_last_used.go).

### `Store.PermissionSnapshot`

- `` rows, err := s.db.QueryContext(ctx, ` ``: Direct assignments UNION entity-attached scope role grants, with role permissions expanded through the inheritance closure (custom roles hold permissions only via inheritance). A scoped grant applies to principals with any live assignment at that scope; platform grants apply to everyone. This is the single permission resolution for the platform — the authorize gate, /me/permissions, and peer services (via the internal snapshot endpoint) all read it.

### `sessionIdentityColumns`

sessionIdentityColumns is the projection both findUserForToken branches read. billing_subject_id is resolved from the user's ACTIVE org — the correct payer for a session credential, and deliberately different from the API-key rule (see Identity.BillingSubjectID for why).

The subject is resolved through an ADMISSIBILITY subquery, not a plain join on active_organization_id, and that is the load-bearing part. users.active_organization_id is an ordinary FK with `ON DELETE SET NULL` and no membership invariant: it survives the org being ARCHIVED and it survives the user's MEMBERSHIP BEING REMOVED. Reading it directly as the payer therefore let a former member keep charging an organization indefinitely — they picked it while a member, lost access, and every subsequent delegation token still named that org as payer. Anti-spoofing (PB-5) was satisfied; admissibility was not, and the result was a cost-shifting hole rather than a policy choice.

So the subject is emitted only while an ACTIVE membership in a NON-ARCHIVED, non-deleted org still exists. When it does not, the subject is empty and the caller is unbound ⇒ free-models-only (PB-3), which is the fail-closed answer. The numeric organization_id is deliberately left alone: it is the RBAC/analytics scope (PB-8), it has its own semantics, and narrowing it here would change authorization behaviour rather than billing.

### `Store.sessionBillingSubject`

sessionBillingSubject resolves a SESSION credential's payer under exactly the admissibility rule sessionIdentityColumns encodes: the active org's public_id, but only while the caller still holds an ACTIVE membership in a non-archived, non-deleted org.

It exists because the OIDC bearer path cannot use sessionIdentityColumns — it upserts the user first and then has a `users` row in hand rather than a query to project — and resolving the payer from `active_organization_id` alone is not equivalent. That column is a plain FK with no membership invariant: it survives the org being archived AND it survives the caller's membership being removed. Reading it directly let a FORMER member keep charging an organization indefinitely — they selected it while a member, lost access, and every subsequent delegation token still named that org as payer. PB-5 (no caller-selected payers) was satisfied; admissibility was not.

NO row means unbound ⇒ free-models-only (PB-3), the fail-closed outcome, and is returned as ("", nil). Every OTHER error is propagated: a timeout, a cancellation or a connection failure is not evidence that the caller has no payer, and swallowing it would silently downgrade a paying session to unbound for the duration of a database blip. The sibling HMAC path gets this for free because it projects the subject in the same query that loads the user — an error there fails the whole identity lookup — so propagating here is what makes the two paths fail the same way, not just succeed the same way.

The numeric organization_id is deliberately NOT narrowed the same way: it is the RBAC/analytics scope (PB-8) with its own semantics, and changing it here would alter authorization rather than billing.

The join cannot multiply rows: memberships carries `ux_auth_memberships_org_user UNIQUE (organization_id, user_id)` (auth memberships), so at most one membership row exists per (org, user). That is load-bearing for the sibling path rather than for this one — the HMAC projection uses a scalar subquery, which would raise "more than one row returned by a subquery used as an expression" if duplicates were possible.

No whitespace normalization, deliberately: the value must agree BYTE FOR BYTE with what sessionIdentityColumns projects, and that projection does not trim. A padded public_id is a data defect that BS-2's shape validation rejects at the ingress boundary; papering over it here would only hide the divergence from the agreement test.

### `Store.userDisabledByID`

userDisabledByID reports whether the account is unusable: suspended, deleted, or missing. Resolution before this check does not guarantee that the account is still live; missing rows must fail closed too.

### `Store.SetUserDisabled`

SetUserDisabled suspends (disabled=true) or re-activates (disabled=false) a user account. Suspending gates every credential path (API keys, JWT/OIDC); re-activating clears the flag. Idempotent: COALESCE preserves the original suspend instant across repeated deactivate calls. Returns found=false when no live user carries the id (deleted or nonexistent) so the caller can 404.

- `if disabled {`: An operator's suspend always records itself as the source, even over a suspension the IdP lifecycle sync made: from then on the operator owns it and the sync will not lift it. Re-activating clears both.

### `Store.DisabledUserIDs`

DisabledUserIDs returns, of the given user ids, the subset that is currently suspended. Powers core's admin People list (accurate "Enabled/Disabled" badge) without a per-row round trip. ids are int64 (parsed upstream, never raw request text), so inlining them is injection-safe and avoids a driver-specific array-parameter dependency.

### `looksLikeAPIKey`

looksLikeAPIKey reports whether the raw bearer value has the shape of a Tokevo-issued API key, so IdentityFromBearer can route it to ValidateAPIKey instead of the JWT parsers. Mirrors the prefix check in tokevo-core/middleware/auth.go::isLikelyAPIKeyToken — kept in sync so the gateway and core agree on what counts as an API key.

Accepts both legacy "sk_\*" and common provider-style "sk-\*" prefixes; the actual hash lookup in ValidateAPIKey is the authoritative check.

## user_directory.go

user_directory.go — read models the platform People directory needs about SOMEONE ELSE'S account.

Every other API-key and session read in this package is self-scoped: the caller's own id is pinned into the predicate, which is exactly right for /auth/api-keys but leaves a platform operator with no way to answer "what keys does this person have, and when did they last use one". These queries take the subject id as a parameter instead, and are reachable only through the service-token-gated internal surface (user_directory_handlers.go) that core's platform-admin People endpoints call.

Nothing here returns a key hash or a token hash. The directory answers when and whether, never what.

### `DirectorySession`

DirectorySession is one credential lease belonging to a user.

Auth mints a refresh token per session; the `sessions` table that migration the schema created has never been written by any code path, so refresh_tokens is the only record that a session existed. One row here is one sign-in that produced a refresh token, which is why RevokedAt and ExpiresAt together carry the whole lifecycle: live, expired or explicitly revoked.

### `DirectorySession.Live`

Live reports whether the lease can still be exchanged for an access token.

### `CLILoginRecord`

CLILoginRecord is one device-flow login attempt. These rows are swept ten minutes after they expire, so this is a "right now" view of CLI activity, never a history — the directory labels it as such rather than presenting an empty list as "never used the CLI".

### `DirectorySummary`

DirectorySummary is the per-user roll-up the People LIST needs: enough to render a row without a round trip per person. Fetched for a whole page of ids in one query.

### `DirectorySummary.PlatformAdmin`

PlatformAdmin mirrors IsPlatformAdmin's predicate for a whole page at once. The per-user call issues a recursive closure query each time; the People list needs the flag for twenty rows per render, and twenty of those queries per page is the N+1 this column removes.

### `DirectorySummary.PlatformRoles`

PlatformRoles names the person's DIRECT, unexpired platform-scope role assignments (owner, admin, member, …), sorted. Display data for the People list's Platform role column; IsPlatformAdmin stays the authorization predicate.

### `Store.AdminListSessions`

AdminListSessions returns the user's credential leases, newest first. Includes expired and revoked rows: "last signed in three weeks ago and never came back" is the answer an operator is usually looking for, and dropping dead rows would render it as "no sessions", which reads as a data gap.

### `Store.AdminRevokeSessions`

AdminRevokeSessions revokes every live refresh token the user holds and reports how many it touched. The sessions' access tokens stop working with them.

Suspending the account (SetUserDisabled) is the stronger tool and gates API keys too; this one is for "sign this person out of that laptop".

### `Store.ListCLILogins`

ListCLILogins returns the device-flow rows still on file for the user.

### `Store.DirectorySummaries`

DirectorySummaries rolls up keys, suspension, org membership and live sessions for a page of users in ONE round trip.

The People list renders twenty rows; a per-row call would be twenty HTTP hops from core to auth per page render, so the batch shape is the point. Users with no keys and no memberships are absent from the result rather than present with zeroes — the caller treats a miss as all-zero, which keeps the query free of the outer joins that shape would need.

### `positiveIDs`

positiveIDs drops zero/negative ids and de-duplicates, so a caller passing a page with a stray 0 cannot widen the predicate.

### `int64Array`

int64Array renders ids as a Postgres bigint[] literal.

lib/pq's array support is not imported in this package and the ids are already constrained to int64 by the parser above, so there is no injection surface: every element is rendered by strconv, never by string concatenation of caller text.

### `Store.AllDisabledUserIDs`

AllDisabledUserIDs returns every suspended account.

Unbounded by design, and safe because the set is intentionally tiny: a suspension is a deliberate operator action, and a platform with thousands of them has a bigger problem than this query. The People list's Enabled/ Disabled filter needs the whole set to filter BEFORE paginating — filtering a page after the fact would report wrong totals and skip rows.

### `Store.PlatformRoleHolders`

PlatformRoleHolders answers "who holds which platform role" for the People list's Platform role filter: every user with a DIRECT, unexpired platform-scope assignment of one of roles, mapped to the matching role names (sorted). An empty roles slice means every platform role, which is what the "No platform role" filter needs to compute its complement.

Unbounded on purpose, like AllDisabledUserIDs: the filter is applied in core's SQL BEFORE pagination, so it needs the complete set, not a page. Inherited standing (a role reached through the hierarchy) is not a direct assignment and is not reported; the column and the filter speak about the same rows.

- `` query := ` ``: Joined on u.id::text = a.principal_id, never by casting principal_id to bigint: it is TEXT and holds non-numeric values for service principals, and SQL does not promise the principal_kind / regex filters run before a cast in the join condition (the same rule as lockScopeOwners and rbac_admin.go). The user id comes from users, which is numeric.

### `Store.PlatformRoleNames`

PlatformRoleNames lists the role names defined at platform scope, in catalog order (system roles first). The People filter offers exactly these, so a role added to the catalog shows up without a console release.

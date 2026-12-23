# tokevo-services/services/core/internal/infra/auth: tests

## access_client_prune_test.go

### `TestAccessClientCacheBounds`

TestAccessClientCacheBounds pins the eviction policy: the caches never exceed their caps, idle entries past 4×TTL are dropped first, and the freshest entries survive.

- `for i := 0; i < maxAccessEntries+100; i++ {`: Overfill the access cache: half ancient, half fresh.
- `for i := 0; i < maxSnapshotEntries+10; i++ {`: Overfill the snapshot cache with entries all fresh: the oldest-fetched eviction path must still enforce the cap.

## access_client_shared_test.go

### `TestAccessClientSharesOneFetchFairly`

Callers that join one request to auth keep their own patience and their own minimum version.

- `newer := ask(context.Background(), 8)`: a grant made after the request began

## access_client_test.go

### `TestAccessClient_VersionKeyedCache`

TestAccessClient_VersionKeyedCache pins the freshness contract: an answer computed at version >= minVersion is served from cache without a network hop; a higher minVersion (newer delegation JWT after a grant) forces a refetch.

- `if _, err := client.ScopeAccess(ctx, 42, "team", "team.board.read", 7); err != nil {`: Same version: cache hit, no network.
- `version.Store(8)`: A grant happened: auth version moves to 8, a fresh delegation JWT carries minVersion 8 -> the client must refetch.

### `TestAccessClient_StaleOnError`

TestAccessClient_StaleOnError pins the degraded mode: when auth is down, a previously cached answer is served (bounded staleness) instead of denying every row.

- `if _, err := client.ScopeAccess(ctx, 1000, "team", "team.view", 1); err == nil {`: A cold key with auth down is a real error.

### `TestAccessClient_PermissionSnapshotVersionKeyedCache`

TestAccessClient_PermissionSnapshotVersionKeyedCache pins the freshness contract for the full-snapshot read: an answer computed at version >= minVersion is served from cache without a network hop; a higher minVersion (newer delegation JWT after a grant) forces a refetch.

- `if _, err := client.PermissionSnapshot(ctx, 42, 7); err != nil {`: Same version: cache hit, no network.
- `version.Store(8)`: A grant happened: auth version moves to 8, a fresh delegation JWT carries minVersion 8 -> the client must refetch.

### `TestAccessClient_PermissionSnapshotStaleOnError`

TestAccessClient_PermissionSnapshotStaleOnError pins the degraded mode: when auth is down, a previously cached snapshot is served (bounded staleness) instead of denying every check.

- `if _, err := client.PermissionSnapshot(ctx, 1000, 1); err == nil {`: A cold principal with auth down is a real error.

### `TestAccessClient_PermissionSnapshotNormalizesEmpty`

TestAccessClient_PermissionSnapshotNormalizesEmpty pins the zero-grant shape: auth serves {"user_id":0,"permissions":null} for principals with no grants; the client must hand back an indexable empty map stamped with the requested principal.

### `TestScopeAccessAllows`

TestScopeAccessAllows pins the expansion helper used by row filters.

### `TestAccessClient_RejectionSkipsStaleFallback`

TestAccessClient_RejectionSkipsStaleFallback pins the degraded-mode contract: a definitive 4xx from auth (revoked token, unknown principal) propagates instead of being masked by a stale cached answer, while a 5xx outage still serves the stale answer.

- `if _, err := client.ScopeAccess(ctx, 7, "team", "team.board.read", 5); err != nil {`: Warm both caches at version 5.
- `status.Store(http.StatusUnauthorized)`: 4xx with a warm-but-version-stale cache: the rejection propagates.
- `status.Store(http.StatusServiceUnavailable)`: 5xx outage: the stale cached answers are served.

## apikey_cache_test.go

### `TestAPIKeyCache_ExpiredEntryIsMissAndEvicted`

- `cache.mu.RLock()`: The lazy eviction in get() should have dropped it from the map.

### `TestAPIKeyCache_EvictsEarliestExpiryWhenFull`

- `cache.set("c", "3")`: cache full → evict earliest expiry ("a")

### `TestAPIKeyCache_ConcurrentAccess`

TestAPIKeyCache_ConcurrentAccess hammers the cache from many goroutines. It must not panic or deadlock; run under `go test -race` (CI) it validates thread-safety.

### `TestAPIKeyCache_SetRefreshesExistingEntryWithoutEviction`

- `cache.set("k", "v2")`: same key: overwrite + refresh TTL, no eviction needed
- `clock = clock.Add(40 * time.Second)`: Still valid 30s later (refreshed TTL), would have expired against the original.

## apikey_validator_test.go

### `TestAPIKeyValidatorValidKeyAndCache`

- `if _, ok, err := v.ValidateAPIKey(context.Background(), "sk_live_abc"); err != nil || !ok {`: Second call must be served from cache.

### `TestAPIKeyValidatorRejection`

- `if _, ok, err := v.ValidateAPIKey(context.Background(), "sk_live_bad"); err != nil || ok {`: Negative verdicts are cached too.

## auth_sync_sender_test.go

### `payloadFor`

payloadFor builds a minimally valid payload for one kind so route() can decode the ids it needs. Kinds whose route ignores the body get an empty object.

### `TestRouteCoversEveryEventKind`

TestRouteCoversEveryEventKind is the second half of the EventKind exhaustiveness guard (the first is authsync.TestAllEventKindsListsEveryDeclaredKind). route() is the single canonical translation point from a kind to an auth endpoint; a kind it does not know is answered with a PERMANENT error, i.e. the outbox row is marked dispatched-with-an-error and the fact is dropped. This test makes that unreachable for any kind AllEventKinds() lists.

### `TestSendStampsTheSubjectVersionOnLifecycleEvents`

TestSendStampsTheSubjectVersionOnLifecycleEvents pins the wire behaviour BS-11a depends on: the body auth (and later billing) receives carries the monotone order-carrier, taken from the outbox row id.

### `TestSendDoesNotStampMembershipEvents`

TestSendDoesNotStampMembershipEvents: only lifecycle facts carry a version.

### `TestSendClassifiesLifecycleRefusals`

TestSendClassifiesLifecycleRefusals: a 4xx from auth on a lifecycle fact is permanent (the event itself is unacceptable), a 5xx is transient. Getting this backwards either drops a financial fact forever or wedges the queue.

## invite_checker_test.go

### `TestInviteChecker_ApprovedAndHeaders`

- `if !ic.HasApprovedInvite(context.Background(), "User@Gmail.com") {`: Mixed-case input must be normalized before the call.
- `if !ic.HasApprovedInvite(context.Background(), "user@gmail.com") {`: Second call within TTL is served from cache (no extra HTTP hit).

### `TestInviteChecker_EmptyEmailAndUnconfigured`

- `unset := NewInviteChecker("", "")`: No URL/token configured → fail closed without panicking.

## member_fact_sync_test.go

### `memOutbox`

memOutbox is an in-memory authsync.Outbox + MemberFactOutbox. The dispatch "lock" is a mutex, like the advisory lock it stands for.

### `memOutbox.teamIDs`

teamIDs is what OrgTeamIDs answers for any organization.

### `recordingSender`

recordingSender records what it delivered; respond decides the answer.

### `TestAwaitAppliedReturnsAppliedOnlyAfterTheSenderSawTheFact`

Applied only after the sender delivered THIS fact (and the ones before it).

### `TestStateFactHasNoRoleOnTheWire`

A state fact carries no role on the wire (D2).

### `TestAwaitAppliedIsPendingWhenAuthNeverAcknowledges`

An auth that never acknowledges -> pending at the bound, fact still queued.

### `TestAwaitAppliedBackedOffHeadDoesNotDelayPastTheBound`

A backed-off UNRELATED head event cannot hold the request past the bound.

### `TestAwaitAppliedReportsAuthsRefusalCode`

A refusal -> rejected with auth's code.

## member_sync_pg_test.go

member_sync_pg_test.go — the People unit of work against a REAL Postgres with the real core migrations, the real organization and outbox repositories, the real dispatcher and a recording sender. Billing jobs are OFF here (SetBillingLifecycle is never called): the People actions must be atomic on their own unit of work.

```text
TOKEVO_CORE_TEST_DB_DSN=postgres://user:pass@localhost:5432/db?sslmode=disable \
  go test ./internal/infra/auth/ -run TestMemberSyncPG -v
```

### `memberPG.waitLockWaiters`

waitLockWaiters polls (bound 30 s) until n backends of this database wait on a lock.

### `pausingStore`

pausingStore pauses a People action right after LockMemberMutation returned (the reviewer's "pause after read"), holding its locks.

### `newPausingStore`

newPausingStore releases the paused action in t.Cleanup as well, so a t.Fatalf before the test's own unblock() does not leave it holding its locks (the schema drop in cleanup would then wait on it until go test's timeout). Cleanups run after the test's defers, so the action's context is already cancelled when it resumes, and it rolls back.

### `pausingStore.unblock`

unblock lets the paused action continue; safe to call more than once.

### `pausingStore.waitLocked`

waitLocked waits (bound 30 s) until the paused action holds its locks.

### `TestMemberSyncPGAckOnlyAfterDelivery`

Item 1: 200 (applied) only after the sender delivered the fact; an auth that never acknowledges -> pending, the fact still queued.

### `TestMemberSyncPGRosterAndFactCommitTogether`

Item 3 (billing jobs off): the roster change and its fact commit together. While the outbox insert is blocked, no other connection sees the roster change; when the insert fails (lock_timeout), nothing is committed.

- `t.Cleanup(func() { blocker.Rollback() })`: In t.Cleanup (not only at the end): a t.Fatalf before the explicit rollback must not leave the outbox table locked for the schema drop.
- `case err = <-done:`: lock_timeout (3 s) on the outbox insert

### `TestMemberSyncPGDisableThenConcurrentRoleChange`

Item 2, the reviewer's reproduction, order A: the admin's disable read the member and paused; the owner's promotion to admin must wait for it, and the disable's fact must not carry a role (auth then ends with admin).

- `p.waitLockWaiters(t, 1)`: the role change waits on the member row

### `TestMemberSyncPGAuthorizeSeesTheConcurrentRoleChange`

Item 2, order B: the owner's promotion locked first and paused; the admin's disable waits, then authorizes on the NEW role and is refused.

### `TestMemberSyncPGLockNeedsATransaction`

The People lock refuses to run outside a transaction.

### `TestMemberSyncPGUndoMemberDisableOnlyUndoesItsOwnInstant`

Review F2: the REAL UndoMemberDisable predicate. It re-enables a membership only while disabled_at is exactly the instant the refused disable wrote; a newer disable (another instant), or an enable followed by a re-disable, is someone else's decision and is not undone.

- `t1 := time.Now().UTC().Truncate(time.Microsecond)`: The instants as the service writes them (UTC, microseconds).
- `set(true, t1)`: Its own instant: undone.
- `set(true, t2)`: A newer disable at another instant replaced it: not undone.
- `set(false, time.Time{})`: Enable, then re-disable at the SAME instant the undo carries is the only match; an enable then re-disable at another instant is not.

### `TestMemberSyncPGRetriedPendingDisableStaysPendingUntilDelivered`

A retried pending disable is not reported applied. The retry changes nothing in core and records no fact; it awaits the first call's fact, so it answers pending while auth is unavailable and applied only after that fact is delivered.

- `p.sender.respond = nil`: Auth is back; release the dispatcher's back-off so the head fact is due.

### `TestMemberSyncPGRepeatAnswersFromTheFactOfItsOwnState`

The repeat awaits the newest fact that set the SAME state. A disable auth refused (and core undid) is newer than the applied enable, yet an enable repeated afterwards answers from the enable: applied, not 409.

### `TestMemberSyncPGRepeatIgnoresFactsBeforeTheLastRemoval`

The repeat's fact belongs to the current enrollment. An enable auth refused, then the member removed and re-added: an enable repeated on the new (enabled) membership answers applied, not the old refusal.

- `` if err := p.db.Exec(`INSERT INTO organization_members (public_id, organization_id, user_id, role) VALUES ('... ``: Re-added (an enabled roster row, as any add writes).

### `TestMemberSyncPGStateFactCarriesTheOrgTeamIDs`

A membership STATE fact carries the ids of every team of the organization (from core's teams table, in the action's transaction), which auth uses to give their grants the organization id.

## org_provisioning_client_test.go

core-side test doubles

### `fakeAuthServer`

fakeAuthServer is an httptest stand-in for auth's internal org-provisioning-intent API. It applies the SAME transition table auth does and the same version check, so a driver bug shows up here as the 4xx auth would really return rather than as a fake that says yes to everything.

### `fakeAuthServer.requests`

requests records every path+method the driver called, in order, so a test can assert what it did and did not do.

### `fakeAuthServer.serviceToken`

serviceToken is the credential the server demands.

### `fakeAuthServer.refuse`

refuse forces a scripted refusal for transitions INTO a state.

### `fakeAuthServer.listStatus`

listStatus, when non-zero, is returned for every list call.

### `legalTransitions`

legalTransitions mirrors contract §2.2. Deliberately a second copy: if the driver's table drifts from the contract, this fake refuses the command the same way auth would, and the test fails.

### `fakeAuthServer.handleTransition`

- `if req.BillingSubjectID != "" && intent.BillingSubjectID != "" && req.BillingSubjectID != intent.BillingSub...`: PP-3's divergence guard, auth-side: a payload naming a different subject than the one recorded is a hard stop, not a duplicate.
- `writeJSON(w, http.StatusOK, f.dtoLocked(intent))`: Auth's same-state short circuit: at-least-once delivery makes a redelivery certain, and the state machine has no self-loops.

### `TestDriverHappyPathAgainstFakeAuth`

TestDriverHappyPathAgainstFakeAuth walks REQUESTED → PROVISIONED_CORE → PROVISIONED_BOTH → ACTIVE through the real HTTP client and the real error classification, against a fake auth that enforces the same state machine.

### `TestDriverMidCrashResumeIsIdempotent`

TestDriverMidCrashResumeIsIdempotent: the driver is restarted mid-handshake (a fresh Driver, same auth and same core state) and must not mint a second org or double-apply a transition.

- `auth.refuse["PROVISIONED_CORE"] = refusal{status: http.StatusServiceUnavailable}`: Cycle 1 crashes at the first transition: auth refuses PROVISIONED_CORE with a 503, which the client classifies as transient.
- `delete(auth.refuse, "PROVISIONED_CORE")`: Cycle 2 is a brand-new driver with nothing carried over in memory.
- `third := newDriverAgainst(t, srv, "svc_test", orgs)`: A third cycle has nothing to do: ACTIVE is not a polled state.

### `TestDriverStopsWhenAuthRejectsTheTransition`

TestDriverStopsWhenAuthRejectsTheTransition: a 422 transition_not_permitted is permanent. The driver must record it and move on rather than retry forever, and must NOT advance core-side state on the back of a refused command.

- `final := auth.snapshot("intent-1")`: Quarantined, not left actionable: an intent still in REQUESTED would be listed again next tick and the same refused command rebuilt forever.
- `stats, err = newDriverAgainst(t, srv, "svc_test", orgs).RunOnce(t.Context())`: And the loop actually stops.

### `TestDriverStopsOnSubjectDivergence`

TestDriverStopsOnSubjectDivergence: PP-3's hard stop reported by auth. A retry would either paper over the corruption or attribute a key to the wrong payer, so the intent is closed as FAILED(public_id_divergence).

- `auth.seed(storedIntent{`: The intent already claims a subject; core will report a different one.

### `TestDriverClosesAnExpiredIntentAsTimeout`

TestDriverClosesAnExpiredIntentAsTimeout: PP-5's deadline. FAILED(timeout) is the reason that revokes the key, which is why it must not be reported for any other failure.

### `TestDriverTreatsAnUnauthorizedResponseAsTransient`

TestDriverTreatsAnUnauthorizedResponseAsTransient: a rotated service token is fixable by an operator. Treating it as permanent would strand every in-flight intent.

### `TestListSkipsIntentsItCannotInterpret`

TestListSkipsIntentsItCannotInterpret: a row whose state core does not know must not be acted on. The driver's next step would be derived from a state it cannot reason about.

### `TestClassifyProvisioningErrorMapsEveryCode`

TestClassifyProvisioningErrorMapsEveryCode pins the mapping. The CODE decides, not the status: one 409 means re-read, and the two 422s mean "driver bug" and "P1 corruption" respectively.

- `permanentSentinels := []error{`: Transient: no sentinel, so the driver retries.
- `for _, code := range []string{"subject_divergence", "transition_not_permitted", "intent_not_found", "intent...`: A 5xx must retry REGARDLESS of the code in its body. Classifying on the code first made a 503 carrying a stale or proxied `subject_divergence` body into a permanent P1 stop — the body of a server-error response is not a statement about the command.
- `` assertTransient(t, http.StatusNotFound, `{"error":"404 page not found"}`) ``: An UNCODED 404 is transient, not ErrIntentNotFound: it is at least as likely to be a missing route (auth not yet deployed with the provisioning endpoints) as a missing intent, and reading a whole undeployed API as "every intent is gone" would drop every in-flight handshake permanently.

## outbox_sync_adapter_lifecycle_test.go

### `TestAdapterOrgArchivedCarriesTheBillingSubjectAndArchivedAt`

- `if payload.SubjectVersion != 0 {`: The version is stamped at dispatch from the outbox row id, so the enqueued payload must NOT claim one.

### `TestAdapterFailsForAnOrgWithNoPublicID`

TestAdapterFailsForAnOrgWithNoPublicID: an org with no public_id has no billing subject (BS-1), so a lifecycle fact about it is unattributable and can never be replayed to billing.

It must FAIL, not skip. Returning nil reported success for a fact that was never enqueued, which is the silently-dropped lifecycle event BS-11 forbids — indistinguishable from one that never arrived, and reported to a caller that may already have mutated state.

### `TestAdapterWithoutARecorderIsANoOp`

TestAdapterWithoutARecorderIsANoOp: the port is documented as optional, so an unwired adapter must stay silent rather than error. That is distinct from an org that cannot produce a fact, which errors.

## provider_apikey_client_test.go

### `TestResolveAPIKey_LegacyCiphertextDecryptsLocally`

- `key, err := newTestClient("http://unused").ResolveAPIKey(context.Background(), ciphertext, "prov_abc")`: No auth service should be contacted for legacy keys.

### `TestAPIKeyEndpoint_EncodesProviderID`

- `if _, _, err := newTestClient(srv.URL).GetProviderAPIKey(context.Background(), SystemOrgID, "weird/id with ...`: A provider ID with path-special characters must not break routing.

### `TestResolveAPIKey_CacheExpiryTriggersRefetch`

- `clock = clock.Add(apiKeyCacheTTL - time.Second)`: Still within the TTL window: served from cache, no new request.
- `clock = clock.Add(2 * time.Second)`: Past the TTL: the entry is stale, so the auth service is queried again.

### `TestDeleteProviderAPIKey_InvalidatesCache`

- `if _, err := c.ResolveAPIKey(context.Background(), AuthServiceKeyMarker, "prov_abc"); err == nil {`: After delete the cached entry must be gone, so this re-queries the auth service, which now reports the key as absent.

## rbac_admin_client_test.go

### `recordedRequest`

recordedRequest captures one request the fake auth server saw.

### `fakeRBACAuth`

fakeRBACAuth is a minimal stand-in for auth's internal RBAC API. Routes are keyed "\<METHOD> \<PATH>"; unmatched requests 404 with an empty body.

### `TestRBACAdminClient_ListRoles_NilOrgFilterAndPermissionIDs`

TestRBACAdminClient_ListRoles_NilOrgFilterAndPermissionIDs pins two legacy-parity behaviors: a nil organizationID returns only global rows (auth's unfiltered list spans every org), and each row carries its direct permission ids like the engine's SQL join used to.

- `orgFilter := uint(9)`: An explicit org id forwards the filter and keeps the org's rows.

### `TestRBACAdminClient_Assign_ConvertsPrincipalToString`

TestRBACAdminClient_Assign_ConvertsPrincipalToString verifies the uint → string principal conversion at the wire boundary plus role-name enrichment of the created assignment.

### `TestRBACAdminClient_Revoke_ResolvesNumericIDToPublicID`

TestRBACAdminClient_Revoke_ResolvesNumericIDToPublicID pins the numeric → public_id resolution: core's REST surface keys deletes on the numeric id the listings expose, auth deletes by public_id.

- `err := client.Revoke(context.Background(), 999, rbac.PrincipalUser, 7)`: Unknown numeric id → NotFound without issuing any DELETE.

### `TestRBACAdminClient_DetachScopeRole_ResolvesNumericIDToPublicID`

TestRBACAdminClient_DetachScopeRole_ResolvesNumericIDToPublicID mirrors the Revoke contract for scope role grants.

### `TestRBACAdminClient_ErrorMapping`

TestRBACAdminClient_ErrorMapping pins the auth-status → platformerror translation the handlers rely on to keep their HTTP statuses.

### `TestRBACAdminClient_CreateRole_ForwardsGrants`

TestRBACAdminClient_CreateRole_ForwardsGrants pins the grant write-path: permission ids supplied on create are forwarded to auth's replace-grants endpoint after the role insert (replace-all), and the created role echoes the authoritative grant set from the re-fetched detail so the handler's 201 envelope keeps the legacy shape.

### `TestRBACAdminClient_CreateRole_NoGrantCallWithoutPermissionIDs`

TestRBACAdminClient_CreateRole_NoGrantCallWithoutPermissionIDs verifies a grantless create skips the replace-grants round-trip entirely.

### `TestRBACAdminClient_CreateRole_GrantFailureSurfaces`

TestRBACAdminClient_CreateRole_GrantFailureSurfaces pins the unknown permission-id path: auth's 400 on the grants PUT surfaces as a validation error (the role itself was already created in auth).

### `TestRBACAdminClient_UpdateRole_GrantForwarding`

TestRBACAdminClient_UpdateRole_GrantForwarding pins the replace-all contract on update: a supplied list (including the explicit empty list that clears every grant) is forwarded via PUT grants after the PATCH; a nil slice (field omitted from the payload) leaves grants untouched.

### `TestRBACAdminClient_EffectivePermissions_PassesPrincipalKind`

TestRBACAdminClient_EffectivePermissions_PassesPrincipalKind verifies the principal kind rides as ?principal_kind= so api_key principals resolve through auth instead of short-circuiting to an empty set.

### `TestRBACAdminClient_AuditLogQuerySerialization`

TestRBACAdminClient_AuditLogQuerySerialization verifies the filter → query-param mapping and the page envelope round-trip.

### `TestTeamOwnershipTransferrerSendsTheTeamsOrganization`

A team ownership transfer names the team's organization, so auth can lock both memberships there.

## user_directory_platform_roles_test.go

### `TestPlatformRoleHoldersRefusesAnIncompleteAnswer`

An auth that does not promise completeness (an older auth answering a different route, a proxy page) must not be mistaken for "nobody holds it".

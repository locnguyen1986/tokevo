# tokevo-services/services/core/internal/domain/people/orgprovisioning: tests

## bootstrap_test.go

### `fakeRequester`

fakeRequester models auth's ensure endpoint: one intent per user, converging every call for the same user onto it (PP-4).

### `TestBootstrapHurriesAPendingSetup`

A pending setup hurries both loops it waits for; a finished one hurries nobody.

- `for range 3 {`: unread hints merge and never block the request

## driver_test.go

### `fakeIntents`

fakeIntents is an in-memory stand-in for auth's intent store. It applies the same state machine auth does, so a driver that sends an illegal transition fails here the way it would in production.

### `fakeIntents.failWith`

- `failWith       map[billingcontract.ProvisioningState]error`: error to return for a transition INTO this state

### `fakeIntents.transitionErr`

transitionErr, when set, is returned by every Transition call.

### `fakeProvisioner`

fakeProvisioner mimics core's org surfaces, including the slug-keyed idempotency the real EnsurePersonalOrganization gets from the unique index.

### `fakeProvisioner.EnsurePersonalOrg`

EnsurePersonalOrg mirrors the real service's resolution order: the org the intent already names, then the per-intent record, then a create. It counts reconciles separately so a test can prove the resume path re-asserts the sync work rather than merely confirming the row.

### `TestHappyPathReachesActiveInOneCycle`

TestHappyPathReachesActiveInOneCycle: the three steps run in handshake order within a cycle, so an intent created this tick can activate this tick once its outbox rows have drained.

- `for i, req := range intents.applied {`: Both facts must travel on every forward transition: they are what the activation is checked against.

### `TestMidCrashResumeDoesNotMintASecondOrg`

TestMidCrashResumeDoesNotMintASecondOrg is the crash window PP-6/BS-4 care about: the org was created and the process died before PROVISIONED_CORE landed, so the intent is still REQUESTED with no organization_id. The next cycle must reuse the same org.

- `if _, err := orgs.EnsurePersonalOrg(context.Background(), "intent-1", 42, 0); err != nil {`: Simulate the crash: the org exists for this intent, the intent does not know about it yet.

### `TestRetryReusesTheOrgTheIntentAlreadyNames`

TestRetryReusesTheOrgTheIntentAlreadyNames is PP-6's operator retry: a revived intent still carries organization_id, and minting a second org would give one user two personal orgs with their spend split across both.

### `TestIntentNamingAMissingOrgFailsRatherThanReminting`

TestIntentNamingAMissingOrgFailsRatherThanReminting: the intent committed to an org core no longer has. Re-creating would mint a second public_id for an intent that already published one.

### `TestCoreInsertFailureFailsTheIntent`

TestCoreInsertFailureFailsTheIntent pins PP-5's first row.

- `if billingcontract.ProvisioningRevokesKey(billingcontract.ProvisioningFailed, billingcontract.ReasonCoreIns...`: core_insert is NOT a revoking reason: PP-6 lets an operator retry it, and the key has to survive that.

### `TestDeadlineClosesTheIntentAsTimeout`

TestDeadlineClosesTheIntentAsTimeout: PP-5's deadline row. Auth's reaper is authoritative, but the driver must not spend work on a dead intent, and FAILED(timeout) IS the reason that revokes the key.

### `TestDeadlineClosesFromEveryPolledState`

TestDeadlineClosesFromEveryPolledState: the reaper must be able to fail an intent from any non-terminal state, or a stuck PROVISIONED_BOTH would answer 503 forever.

### `TestPendingAuthSyncHoldsTheIntentInProvisionedCore`

TestPendingAuthSyncHoldsTheIntentInProvisionedCore: PP-5 says a stuck outbox KEEPS the intent in PROVISIONED_CORE and alerts on age — it does not fail it.

### `TestPublicIDDivergenceIsAHardStop`

TestPublicIDDivergenceIsAHardStop pins PP-3: a mismatch between core's row and the intent is FAILED(public_id_divergence) and never a retry. It is the exact corruption BS-3 exists to prevent.

### `TestArchivedOrgClosesTheIntentPerItsState`

TestArchivedOrgClosesTheIntentPerItsState: an archived org is not admissible. The state it closes into differs by where the intent is, and the difference is the contract's transition table, not a convenience — BLOCKED is reachable only from PROVISIONED_BOTH (where provisioning COMPLETED), so from PROVISIONED_CORE the only legal edge is FAILED. That is also the better outcome: FAILED(subject_not_admissible) does not revoke the key, so an operator who un-archives the org can retry under PP-6.

### `TestMissingCoreRowBlocksTheIntent`

TestMissingCoreRowBlocksTheIntent: the org that was reported created is gone. Not admissible, and no retry fixes it.

### `TestUnreadableBillingProjectionHoldsAtProvisionedBoth`

TestUnreadableBillingProjectionHoldsAtProvisionedBoth: PP-5 keeps the intent at PROVISIONED_BOTH and alerts on age when billing is unreachable. The key stays 503, which is the honest answer.

### `TestNonAdmissibleSubjectBlocksActivation`

TestNonAdmissibleSubjectBlocksActivation: the projection says the subject is not admissible, so the key must never activate against it.

### `TestAuthRefusesTheTransition`

TestAuthRefusesTheTransition: a 422 is permanent and a driver bug. The driver must not retry it — and "not retry" has to mean a DURABLE state change, not just a log line. Left in REQUESTED the intent would be listed again on the very next tick and the same refused command rebuilt forever, paging every interval. So it is quarantined into FAILED(auth_permanent), which is a legal edge from every polled state.

- `if billingcontract.ProvisioningRevokesKey(billingcontract.ProvisioningFailed, billingcontract.ReasonAuthPer...`: FAILED(auth_permanent) must NOT revoke the key: PP-6 lets an operator retry it once the driver bug is fixed.
- `stats, err = driver.RunOnce(context.Background())`: The quarantine has to actually stop the loop: a second cycle finds nothing to do, because FAILED is not a polled state.

### `TestSubjectDivergenceIsQuarantinedAsPublicIDDivergence`

TestSubjectDivergenceIsQuarantinedAsPublicIDDivergence: PP-3's hard stop reported by auth. Same reasoning as above — it must reach a durable state, and the reason must name the corruption rather than a generic failure.

### `TestAuthPermanentRejectionOfTheSyncEventsFailsTheIntent`

TestAuthPermanentRejectionOfTheSyncEventsFailsTheIntent covers PP-5's "auth rejects the org permanently -> FAILED(auth_permanent), page" row.

The subtlety is why the probe reports `rejected` at all: a permanently- refused outbox event is marked DISPATCHED (with last_error), so it is not pending — and reading "not pending" as success would advance the intent to PROVISIONED_BOTH on an auth side that never accepted the org. That is exactly the "absence of an error" gate PP-3 forbids.

### `TestResumeReconcilesTheSyncWork`

TestResumeReconcilesTheSyncWork: the resume path must RE-ASSERT the org.upsert snapshot and the owner grant, not merely confirm the row exists. An org whose snapshot enqueue failed is invisible to auth, so PP-3's read-back could never pass and the intent would sit until its deadline.

### `TestIncompleteOrgHoldsTheIntentInsteadOfFailingIt`

TestIncompleteOrgHoldsTheIntentInsteadOfFailingIt: a failure AFTER the row exists must not be reported as FAILED(core_insert), which asserts that no row and no wallet exist (PP-7). PP-5 keeps such an intent in flight and alerts on age.

### `TestVersionConflictIsReReadNotRetried`

TestVersionConflictIsReReadNotRetried: a 409 means the state the command assumed is gone. Blind-retrying would apply a decision made against a stale view.

### `TestTransientTransitionFailureEndsTheCycle`

TestTransientTransitionFailureEndsTheCycle: the next tick must resume from the same intent rather than marching past it.

### `TestListFailureEndsTheCycle`

TestListFailureEndsTheCycle: a persistent auth outage must not look like an empty queue.

### `TestSyncProbeFailureEndsTheCycle`

TestSyncProbeFailureEndsTheCycle: an unreadable probe must not be treated as "backlog drained", which would advance the intent on no evidence.

### `TestCoreReadBackFailureEndsTheCycle`

TestCoreReadBackFailureEndsTheCycle: a failed READ is not a missing row. Conflating them would close a live intent as not-admissible on a transient database error.

### `TestUnconfiguredDriverIsANoOp`

TestUnconfiguredDriverIsANoOp: the job constructs the driver unconditionally, so an unwired one must be harmless.

### `TestTransitionTableMatchesTheContract`

TestTransitionTableMatchesTheContract pins §2.2's table so a future edit has to be deliberate. Auth enforces the same table; a divergence here would mean the driver sends commands auth answers 422.

### `TestTerminalTransitionsRequireAReason`

TestTerminalTransitionsRequireAReason pins PP-5: "failed" with no reason is indistinguishable from a bug, and a reason on a forward step would read as "this went wrong".

### `TestRevokesKeyIsReasonSensitive`

TestRevokesKeyIsReasonSensitive is the asymmetry a naive driver gets wrong: FAILED revokes ONLY for timeout, because PP-6 lets an operator retry every other FAILED intent and the key has to survive it.

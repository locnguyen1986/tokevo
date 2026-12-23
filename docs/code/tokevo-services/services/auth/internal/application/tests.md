# tokevo-services/services/auth/internal/application: tests

## api_key_agent_test.go

### `fakeAPIKeyRepo.SetAPIKeyAgent`

SetAPIKeyAgent mirrors the store's compare-and-set: only a LIVE key whose agent_revision equals the expectation is written, and the revision moves.

### `TestSetAgentIsOwnerOnlyAndRevisioned`

- `if _, err := svc.SetAgent(ctx, identity.User{ID: 8}, id, SetAgentInput{AgentType: "codex"}); !errors.Is(err...`: Another principal cannot even see the key.
- `if updated.BillingSubjectID != created.Key.BillingSubjectID || updated.OrganizationID != created.Key.Organi...`: Payer, class, team and lifecycle are untouched.
- `if _, err := svc.SetAgent(ctx, user, id, SetAgentInput{AgentType: "codex", ExpectedRevision: 0}); !errors.I...`: A stale expectation is refused and changes nothing.
- `cleared, err := svc.SetAgent(ctx, user, id, SetAgentInput{ExpectedRevision: 1})`: Clearing at the current revision → Unassigned, revision 2.

### `TestSetAgentEligibility`

- `revoked, _ := svc.Create(ctx, CreateAPIKeyInput{User: user, Name: "old", OrganizationID: 42})`: Revoked: terminal, never editable.
- `legacy := repo.seedLegacyKey(user.ID, "legacy")`: Legacy unbound: bind first.
- `mgmt, err := svc.Create(ctx, CreateAPIKeyInput{User: user, Name: "mgmt", OrganizationID: 42, Kind: apikey.K...`: Management class: not applicable.
- `disabled, err := svc.Create(ctx, CreateAPIKeyInput{User: user, Name: "paused", OrganizationID: 42})`: Disabled: metadata edit allowed, and it does not enable the key.
- `system, err := svc.Create(ctx, CreateAPIKeyInput{User: user, Name: "system", OrganizationID: 42, IsSystem: ...`: System keys carry real inference traffic and may be classified.
- `target, _ := svc.Create(ctx, CreateAPIKeyInput{User: user, Name: "t", OrganizationID: 42})`: Validation surfaces as a 400-class error.

### `agentlessRepo`

A repository without the capability degrades to an availability error, not a 500 and not a silent no-op. Embedding the INTERFACE (not the fake) hides every method outside APIKeyRepository, including SetAPIKeyAgent.

## api_key_binding_test.go

### `bindingService`

bindingService leaves personal-org provisioning at its shipped DEFAULT (disabled), so tests of the ordinary bound paths run against the same configuration a deployment gets out of the box.

### `provisioningService`

provisioningService enables the personal-org path, as a deployment that runs core's provisioning driver does.

### `TestZeroOrgMintIsRefusedWhenProvisioningIsNotWired`

TestZeroOrgMintIsRefusedWhenProvisioningIsNotWired is the deploy gate.

Auth can create a provisioning intent but only core's driver can advance one. With the gate off — the default — a zero-org caller is refused up front. With it on but core absent, the mint would succeed and hand back a credential that 503s on every request until the reaper revokes it 15 minutes later; one clear refusal is the honest answer to "we cannot give you an organization".

- `if len(repo.created) != 0 {`: Nothing may be persisted by a refused mint — neither a key nor an intent. A key would join the closed grandfathered population (PB-1a); an intent would be a row nothing will ever advance.
- `bound := newFakeAPIKeyRepo().withOrg(7, 31, "org_000000000000a001")`: A caller WITH an org is unaffected: the gate covers only the zero-org path, so enabling provisioning is not a prerequisite for ordinary use.

### `TestMintResolvesExactlyOneOrg`

TestMintResolvesExactlyOneOrg is the PB-1/PB-4 table. Each row is a distinct way "which org pays for this key" can be answered, and the two refusals are the load-bearing ones: guessing a payer is the single thing this resolution must never do.

- `repo := newFakeAPIKeyRepo().`: A caller who names an org must never be silently overridden by their active one — that would mint a key charging a payer they did not ask for.
- `if len(repo.created) != 0 {`: Nothing may be persisted on a refusal — not the key, and not an intent. A half-created key with no payer is a new member of the closed grandfathered population (PB-1a).
- `repo := newFakeAPIKeyRepo().withOrg(7, 31, "org_000000000000a001")`: active_organization_id is a plain FK and survives the org being archived or the member being removed. Binding to it unchecked would pin a key to an org the caller no longer belongs to; falling through keeps them able to mint.
- `repo := newFakeAPIKeyRepo()`: The org exists numerically but core's outbox has not delivered its public_id. Minting anyway would produce a key that is bound for RBAC and unbound for billing — a state PB-12 has no name for.

### `TestZeroOrgMintCreatesIntentAndParksTheKey`

TestZeroOrgMintCreatesIntentAndParksTheKey covers contract §2's entry point: the key EXISTS (the secret is real) and is deliberately unusable until provisioning completes.

- `if billingcontract.BindingAdmitsFreeInference(state) {`: PB-12: pending_org is NOT legacy_unbound. It must be refused on every route including free models, whereas a grandfathered key is free-only. Conflating them would either brick new keys or grant grandfathered ones an admission they should not have.
- `second, err := svc.Create(ctx, CreateAPIKeyInput{User: identity.User{ID: 7}, Name: "second"})`: PP-4: a second key by the same zero-org user joins the SAME intent. Two personal orgs for one user is unrecoverable — BS-4/BS-5 forbid retiring either public_id.

### `TestActivatedIntentBindsSubsequentMintsImmediately`

TestActivatedIntentBindsSubsequentMintsImmediately: once provisioning has completed, a further key for the same user must bind straight away rather than being parked behind an intent that has nothing left to do.

The mechanism is worth stating because it is NOT a special case in the provisioning code. PP-3 gates ACTIVE on the auth mirror, the membership and the RBAC grant all being confirmed — so by the time an intent is ACTIVE the user HAS a membership, and the next mint resolves through the ordinary sole-org path without ever consulting an intent. The fake therefore registers the membership at activation, which is what core does.

- `bound, ok, err := repo.FindAPIKeyByID(ctx, first.Key.ID)`: The first key acquired its binding as part of activation.
- `repo.withOrg(7, 55, "org_000000000000b001")`: Core writes the membership as part of the handshake; PP-3 will not let an intent reach ACTIVE until it exists.
- `if len(repo.intents) != 1 {`: And exactly one intent ever existed for this user.

### `TestActiveIntentMintRevalidatesOwnerView`

TestActiveIntentMintRevalidatesOwnerView is change 1 at the service layer: when the bind-instead-of-park shortcut fires, the mint must go through the verifying INSERT — and a stale owner view must produce NOTHING: not a bound key, not a parked key, not a rival intent.

Activation proved PP-3's facts once. Between then and this mint the org can be archived, the membership removed, or the owner grant revoked, and the binding this mint would write is IMMUTABLE (PB-2) — so a key created against a stale fact is permanently unusable and unrepairable.

WHAT MAKES THE HEALTHY CASE HONEST. An earlier version of it registered the user's membership so the revalidation would pass — which sent resolveBinding down the ordinary SOLE-ORG path and never reached the shortcut at all. It asserted a bound key and got one, from code that had nothing to do with the change under test. The shortcut is only reachable while the membership is INVISIBLE to sole-org resolution, so the fake registers the read-back's facts separately (withOwnerView) and the test asserts on the recorded revalidation rather than on the outcome alone.

- `newActivated := func() *fakeAPIKeyRepo {`: A user whose personal org is provisioned and ACTIVE, but who is NOT resolvable through the membership list — the window in which the shortcut is reachable at all.
- `repo.withOwnerView(7, orgID, subject)`: The four facts are satisfiable by the read-back, while the membership list stays empty — so resolveBinding cannot resolve an org and falls through to the provisioning path, which finds the ACTIVE intent.
- `if len(repo.ownerViewChecks) != 1 {`: THE ASSERTION that the shortcut was traversed: the mint went through the verifying INSERT, with the intent's own org, owner and subject.
- `if created.Key.ProvisioningIntentID != "" {`: It is BOUND, not parked, and carries no intent link — a key may not hold both an intent and a binding.
- `if len(repo.intents) != 1 {`: And no rival intent was started for a user who already has one.
- `repo := newActivated()`: The counterpart, and the reason the assertion above is meaningful: a user whose membership IS visible resolves through sole-org and never touches the shortcut, so no revalidation should be recorded. Without this, "the shortcut ran" and "any mint ran" would look the same.
- `_, err := provisioningService(repo).Create(ctx, CreateAPIKeyInput{`: No owner view registered -> the revalidation fails, standing in for a removed membership / archived org / revoked grant.
- `if len(repo.intents) != 1 {`: And no rival intent was created either.
- `repo := newActivated()`: The facts are registered and the read-back still refuses: this is the grant revoked between activation and the mint, which must surface as the retryable read-back error rather than as a mint failure.

### `TestUnboundKeyMutationRequiresBindingFirst`

TestUnboundKeyMutationRequiresBindingFirst is the migration-window seam (PB-1a). The asymmetry is the interesting part: property edits are refused, revoke and delete are not.

- `newLegacy := func() (*APIKeyService, *fakeAPIKeyRepo, string) {`: Simulate a grandfathered key: present in the store with no binding and no intent, exactly as a pre-A2b row appears.
- `t.Run("disable is permitted", func(t *testing.T) {`: Turning a key OFF must never require attaching it to a payer — the same rule that exempts revoke and delete. Gating the reversible off switch too left the owner of a grandfathered key unable to pause it without either binding it or destroying it, which is the trap that rule forbids.
- `t.Run("re-enable is refused until bound", func(t *testing.T) {`: Re-enabling IS gated: it restores capability, so it is a fair place to ask for the binding the migration window wants. The owner is never trapped — the key is already off, and binding brings it back.
- `if _, err := svc.Bind(ctx, user, keyID, 31); err != nil {`: Binding is the way out, and it re-enables cleanly.
- `svc, _, keyID := newLegacy()`: Refusing this would trap the user with a credential they can neither use for paid inference nor turn off.

### `TestBindIsNotAMoveOperation`

TestBindIsNotAMoveOperation pins PB-2 at the application layer. The same-org case is deliberately refused too: succeeding there would make Bind look idempotent and invite callers to use it as a setter.

- `legacy := repo.seedLegacyKey(7, "legacy")`: Binding to an org the caller does not belong to is refused before the immutability check even matters.
- `pendingRepo := newFakeAPIKeyRepo()`: A pending_org key's binding belongs to the provisioning path; a manual bind would race that write.

### `TestBindingDeadlineIsOptional`

TestBindingDeadlineIsOptional: absent means nothing is advertised. The deadline is an operational decision, and a date compiled into the binary could not be moved without a release.

- `*got = got.Add(time.Hour)`: The accessor must hand back a COPY: a caller mutating the returned value would otherwise silently reconfigure the service.

### `TestProvisioningTransitionIdempotency`

TestProvisioningTransitionIdempotency covers the two redelivery shapes core's at-least-once dispatcher produces. They need different mechanisms, which is why both are asserted.

- `repeat, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{`: Redelivery WITHOUT a version: the state machine has no self-loops, so without the same-state short circuit this would be refused as illegal — turning at-least-once delivery into a permanent error for an operation that succeeded.
- `if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{`: Redelivery at a STALE version: reported as a conflict so the caller re-reads rather than blindly retrying.
- `if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{`: A redelivery that names a DIFFERENT org is NOT a duplicate — it is PP-3's public_id divergence, and treating it as a no-op would attribute the key to whichever payer arrived first.
- `if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{`: An illegal jump is refused outright.

### `TestProvisioningReadBackIsEnforcedPerStep`

TestProvisioningReadBackIsEnforcedPerStep is PP-3 on the auth side. Each state must assert the fact it is NAMED for, and the refusal happens at the FIRST step that cannot — not only at activation.

The weaker version of this (activation-only) let a driver walk an intent through empty intermediate states and then activate it with an arbitrary payer: with no subject recorded earlier there was nothing for the divergence check to contradict, so any well-shaped string became the immutable binding on every key of that intent.

- `provisioning, id := newIntent(t)`: Core mints the public_id, so this is the step at which it becomes knowable — and the step that must record it.
- `provisioning, id := newIntent(t)`: Deliberate asymmetry, forced by the core-first flow: the intent's organization_id references AUTH's mirror, which the outbox may not have written yet. Requiring it here would make the FK fail for a correct transition.
- `if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{`: "Confirm the auth view" is only a checkable claim if the numeric mirror id is produced here.
- `for _, bad := range []string{" ", "42", "org_", "org_ZZZZZZZZZZZZZZZZ", "org_000000000000b001x"} {`: Auth cannot verify that a well-shaped id names a real org — core owns the value — but it can refuse one that cannot possibly be a subject, which is what stops an arbitrary string becoming an immutable payer.

### `TestProvisioningDeadlineRevokesParkedKeys`

TestProvisioningDeadlineRevokesParkedKeys is PP-5's terminal action. Without it a zero-org user's key answers 503 forever when core never completes the handshake, and the user cannot tell that from a transient fault.

- `expired := repo.intents[created.Intent.ID]`: Backdate the deadline rather than configuring a negative one: NewAPIKeyService treats a non-positive ProvisioningDeadline as "unset" and substitutes the contract default, so a negative config value would silently produce a 15-minute deadline and this test would assert nothing.

## api_key_service_test.go

### `fakeAPIKeyRepo`

fakeAPIKeyRepo is the package's single in-memory APIKeyRepository. It mirrors the SQL semantics the Postgres store implements: CreateAPIKey defaults a blank class to inference (the column DEFAULT), disabling is idempotent so the original instant survives, and neither disable direction touches a revoked key. It also implements OrgBindingRepository and the provisioning-intent port, because A2b makes the org binding part of every mint: a repository that cannot answer org questions makes Create refuse outright (see ErrOrgBindingUnsupported), so there is no useful key-only fake any more.

### `fakeAPIKeyRepo.teams`

teams holds the (user, org, team) triples this store accepts as a key's default team attribution.

### `fakeAPIKeyRepo.created`

created records mints in order, for tests that assert on what was persisted rather than on the returned key.

### `fakeAPIKeyRepo.orgs`

orgs maps user id -> the orgs they are an active member of, in the order ListUserOrganizations would return them.

### `fakeAPIKeyRepo.subjects`

subjects maps org id -> mirrored public_id. An org absent from here resolves to ErrOrgSubjectUnresolved, which is how the "core has not mirrored the org yet" case is exercised.

### `fakeAPIKeyRepo.intents`

intents is the provisioning-intent store, keyed by id.

### `fakeAPIKeyRepo.ownerViews`

ownerViews maps org id -> the user the PP-3 read-back would find as its active owner (membership + org/owner grant).

Deliberately SEPARATE from `orgs`, which is the membership list resolveBinding walks. Production reads these facts with different queries against different tables, and keeping them apart here is what lets a test reach the ACTIVE-intent shortcut at all: that path is only reachable while the membership is invisible to sole-org resolution, and it must still be able to prove the owner view.

### `fakeAPIKeyRepo.ownerViewBroken`

ownerViewBroken forces the read-back to fail whatever is registered, standing in for an org archived or an owner grant revoked after activation.

### `fakeAPIKeyRepo.ownerViewChecks`

ownerViewChecks records every owner-view revalidation, so a test can prove the mint went through it rather than inferring it from the outcome.

### `ownerViewCheck`

ownerViewCheck is one recorded revalidation: the triple the store would have re-proved under lock before inserting the row.

### `fakeAPIKeyRepo.seedLegacyKey`

seedLegacyKey fabricates a PRE-MIGRATION unbound key, bypassing CreateAPIKey on purpose.

It has to bypass it: the fake now mirrors the database's PB-4 guard, which refuses to create an unbound key through any normal path. That is the same friction insertUnboundAPIKey imposes on the DB-backed suite, and for the same reason — anything wanting such a row is explicitly simulating history.

### `fakeAPIKeyRepo.withOrg`

withOrg registers an org the user is a member of, together with its mirrored public_id (the billing subject).

### `fakeAPIKeyRepo.withTeam`

withTeam registers a team attribution the user is eligible for. The real store answers this with a live same-org membership carrying team.view; the fake records the triple the service asks about.

### `fakeAPIKeyRepo.EnsureLiveProvisioningIntent`

- `for _, intent := range f.intents {`: Mirrors the partial unique index: at most one LIVE intent per user, and a second concurrent request converges on it (PP-4).
- `for id, intent := range f.intents {`: Mirrors the store: an existing ORG-BEARING intent is reused rather than rivalled. A revivable one comes back REQUESTED with a fresh deadline; an ACTIVE one is returned as-is so the caller binds to its org instead of parking a key behind a finished intent.

### `fakeAPIKeyRepo.withOwnerView`

withOwnerView registers the PP-3 facts the read-back proves — the mirrored public_id, and the org's active owner — WITHOUT adding the org to the user's membership list.

That asymmetry is the point: it reproduces the only window in which the ACTIVE-intent shortcut is reachable in production (the membership row not yet visible to sole-org resolution, while the read-back can still see the four facts).

### `fakeAPIKeyRepo.CreateAPIKeyVerifyingOwnerView`

CreateAPIKeyVerifyingOwnerView mirrors the store: the owner-view read-back and the INSERT are ONE step, so no test can pass against a fake that verifies and then writes as two — which is the very window this method exists to close.

### `fakeAPIKeyRepo.BindAPIKey`

- `if !ok || k.RevokedAt != nil || k.OrganizationID != 0 || k.BillingSubjectID != "" {`: Mirrors the conditional UPDATE: only an unbound live key matches.

### `fakeAPIKeyRepo.TransitionProvisioningIntent`

- `for keyID, key := range f.keys {`: The store performs the key-side effect inside the same transaction, so the fake performs it here too — otherwise a test could pass against a fake that activated an intent while leaving its keys pending.

### `fakeAPIKeyRepo.ExpireProvisioningIntents`

- `closed = append(closed, updated)`: No separate revoke here: FAILED(timeout) revokes inside the transition, exactly as the store does. The fake mirrors that so a test cannot pass against a fake whose atomicity differs from production's.

### `fakeAPIKeyRepo.CreateAPIKey`

- `switch {`: Mirror the database guards, so a test cannot pass against a fake that is laxer than production. The shape rules are the whole point of PB-4.

### `newTestAPIKeyService`

newTestAPIKeyService gives testUser exactly one org, so the pre-A2b tests (class defaults, reversible disable, system keys) exercise the ordinary bound path. The zero-org, multi-org and unresolved-subject cases each build their own repo.

### `TestSetDisabledIsIdempotentAndReversible`

- `again, err := svc.SetDisabled(ctx, testUser, id, true)`: Idempotent: a second disable succeeds and keeps the original instant, so a double-click cannot rewrite the audit trail.

### `TestRevokedKeyCannotBeReEnabled`

TestRevokedKeyCannotBeReEnabled is the core lifecycle invariant: revocation is terminal, so the reversible-disable machinery must never resurrect a revoked credential.

### `TestSetDisabledRejectsNonOwnerAndMissing`

TestSetDisabledRejectsNonOwner: ownership is enforced with the same shape Revoke/Delete use — "not yours" is indistinguishable from "not found", so the endpoint cannot be used to probe other principals' key ids.

### `lostRowRepo`

lostRowRepo makes the conditional disable-write miss, simulating the row changing between findOwnedKey's read and the UPDATE. `vanish` decides whether the row is also gone by the time the service re-reads it.

### `TestSetDisabledClassifiesLostRow`

TestSetDisabledClassifiesLostRow: a conditional write that matches nothing must not be reported as "revoked" on faith. The store's WHERE covers both "revoked" and "no such row", and the row really can vanish (a concurrent permanent delete, or the owner being deleted and the FK cascading), so the service re-reads to find out which happened.

- `base := newFakeAPIKeyRepo().withOrg(testUser.ID, testOrgID, testOrgSubject)`: Case 1: the row is GONE on re-read -> not found, never "revoked". The org matters: an unbound key is refused by the mutation guard before SetDisabled ever reaches the conditional write this test is about.
- `base2 := newFakeAPIKeyRepo().withOrg(testUser.ID, testOrgID, testOrgSubject)`: Case 2: the row is still live and NOT revoked on re-read -> a retryable conflict, not a fabricated terminal state.
- `base3 := newFakeAPIKeyRepo().withOrg(testUser.ID, testOrgID, testOrgSubject)`: Case 3: the row IS revoked on re-read -> ErrRevoked, the terminal state.

### `TestGetOrCreateSystemSkipsDisabledKey`

TestGetOrCreateSystemSkipsDisabledKey: "get or create an ACTIVE system key" must not hand back a credential every validation path refuses.

### `TestOwnerCannotReEnableAKeyAnOrganizationDisabled`

TestOwnerCannotReEnableAKeyAnOrganizationDisabled: a key disabled with its owner's membership (disable or removal) is the organization's to turn back on, never the owner's.

## app_access_service_test.go

### `TestEligibilitySeparatesRefusalsFromOutages`

A sign-in rule that refuses the person is an answer; only a failure to find out is an outage.

## cli_credentials_test.go

### `TestCLIApprovalSelectsAndFreezesOrganization`

- `claim, err := svc.Claim(ctx, session.ID, testVerifier)`: User resolver still says active org 3, but the approved key must bind to 9.

### `TestCLIApprovalCannotChangeRequestedOrganization`

- `keys.orgs[7] = []identity.OrganizationMembership{{ID: 3, PublicID: "org_00000000000000c1"}}`: Revoking membership between approval and claim must block issuance.

## cli_login_service_test.go

The in-memory APIKeyRepository lives in api_key_service_test.go — one fake per interface, so the CLI flow exercises exactly the store semantics the key-lifecycle tests assert.

### `fakeCLISessionRepo.takenCreates`

takenCodes forces ErrUserCodeTaken for the first N creates.

### `newCLILoginFixture`

- `keyRepo := newFakeAPIKeyRepo().withOrg(7, 3, "org_00000000000000c1")`: The approving user's active org must be a real membership with a mirrored public_id: CLI keys bind like every other inference key (contract PB-1), so a fixture with no orgs would park the key on a provisioning intent and the flow under test would return a pending key.

### `TestCLILoginCreateAndClaimHappyPath`

- `claim, err := svc.Claim(ctx, sess.ID, testVerifier)`: Pending poll with the right verifier reports pending, mints nothing.
- `if keyRepo.created[0].OrganizationID != 3 {`: A2b REVERSES the previous assertion, which required organization_id = 0 ("floating": ValidateAPIKey resolved the owner's live active org per request). A floating payer is a MUTABLE payer, which contract PB-2 forbids — it makes historical spend un-attributable and lets a caller shift cost by switching their active org. A CLI key now binds to the approving user's org at mint, immutably, and carries the billing subject that identifies the payer.
- `if keyRepo.created[0].Kind != apikey.KindInference {`: CLI keys call the LLM dialects, so they must mint as inference-class — a management-class CLI key would be refused by the gateway on every inference route.
- `if _, err := svc.Claim(ctx, sess.ID, testVerifier); !errors.Is(err, ErrCLILoginExpired) {`: Second claim is burned.
- `wrong := strings.Repeat("z", 43)`: A wrong verifier against the burned session must NOT reveal that it settled: the verifier gate answers before any state is disclosed.

### `TestCLILoginClaimRejectsWrongVerifier`

- `if claim, err := svc.Claim(ctx, sess.ID, testVerifier); err != nil || claim.Status != clisession.StatusAppr...`: The mismatch must not burn the session: the real CLI still claims.

### `TestCLILoginDeniedAndExpired`

- `if _, ok, _ := svc.Lookup(ctx, sess.UserCode); ok {`: Settled sessions no longer resolve on the approve page.
- `expired, err := svc.Create(ctx, s256Challenge(testVerifier), "")`: Expired session claims as expired even with the right verifier.
- `if _, err := svc.Claim(ctx, "00000000-0000-0000-0000-0000000000ff", testVerifier); !errors.Is(err, ErrCLILo...`: Unknown session ids read the same as expired ones.

### `TestCLILoginCarriesTheApprovedTeam`

TestCLILoginCarriesTheApprovedTeam: a key's default team is immutable once minted, and the mint happens in Claim — long after the approval page is gone. So the choice has to be recorded at approval and travel with the session, which is the whole reason cli_login_sessions grew the column.

### `TestCLILoginRefusesATeamTheApproverIsNotOn`

TestCLILoginRefusesATeamTheApproverIsNotOn: refuse while the approver is still on the page. Deferring to the mint would surface as a failed poll in a terminal, with the browser closed and nobody to tell.

### `TestCLILoginRefusesATeamTheCLIAndApproverDisagreeOn`

TestCLILoginRefusesATeamTheCLIAndApproverDisagreeOn mirrors the payer rule: `tokevo auth --team` pre-declares a team on the session, and an approver choosing a different one is a disagreement about what is being authorised, not something to resolve silently.

## email_login_service_test.go

### `memChallenges`

memChallenges mirrors the repository's redeem semantics in memory.

### `TestCodeSignInDoesNotVerifyAnAccountHoldingAnAttackersPassword`

An attacker registers the owner's address with a password of their own. The owner later signs in by code. The account must not come out verified AND still holding the attacker's password.

- `signer, _ := passwordauth.NewLinkSigner("test-secret")`: The attacker uses the real sign-up path against the victim's address.
- `res, err := f.svc.Start(ctx, "victim@example.com")`: The owner, who proves the inbox, signs in by code.

### `TestAVerifiedAccountKeepsItsPassword`

An already-verified account is not touched: its password is its owner's.

### `TestCodeSignInRefusesAccountsThatAskForMoreThanAnInbox`

An emailed code is one factor: the inbox. An account that asks for more at its own sign-in must not be reachable around that.

### `TestAPendingEmailConfirmationDoesNotBlockCodeSignIn`

Confirming the address is the one pending action a proven code satisfies.

## idp_sync_service_test.go

### `fakeSyncStore`

fakeSyncStore mirrors the SQL contract of the Postgres store: the same candidate filter and the same conditional updates.

### `fakeIdPDirectory`

fakeIdPDirectory answers per subject; unknown subjects are enabled.

### `TestIdPSyncRestoresOnlyItsOwnSuspensions`

- `legacy := human(3, "c")`: suspended before the source column existed

### `TestIdPSyncPercentageGuard`

- `store = newFakeSyncStore(human(1, "a"), human(2, "b"))`: One suspension is always allowed by the percentage, so a small deployment can still lose one person.

## invite_service_test.go

### `fakeInviteRepo`

fakeInviteRepo implements InviteRepository for service-level tests. Only the methods exercised here carry behavior; the rest satisfy the interface.

### `TestInviteService_EnsureApproved`

- `repo.ensuredEmail = ""`: Invalid email is rejected before the repo is touched.

## local_password_service_test.go

### `memLocalCredentials.failureHashes`

failureHashes records the hash each failure was charged against.

### `memLocalCredentials.afterLookup`

Hooks that simulate a concurrent writer between the steps of a login.

### `memLocalCredentials.failureCtxErr`

Context state seen by the accounting writes.

### `memLocalCredentials.LocalCredentialStillCurrent`

- `<-ctx.Done()`: A recheck stuck behind a lock until its own deadline passes.

### `TestLocalPasswordSuccessNeverOverridesALockInstalledMeanwhile`

A wrong password from a concurrent request may lock the account after this request read it: finalization sees the live lock and refuses.

### `TestLocalPasswordStaleHashIsRefusedAtFinalization`

A password replaced before finalization makes the verified hash stale.

### `TestLocalPasswordSessionIssuedAcrossAResetIsRevoked`

A password replaced after finalization but before the session is confirmed: the session just issued is revoked and the sign-in refused.

### `TestLocalPasswordRevocationSurvivesARecheckTimeout`

A recheck that exhausts its own deadline still gets the just-issued session revoked: the revocation runs on a fresh bounded context of its own.

### `TestLocalPasswordAccountingSurvivesCancellation`

A client that disconnects once verification started still has its wrong password counted, and a right one still finalizes.

### `TestLocalPasswordReportsTheAccountsEmailVerification`

The sign-in response reports the account's own verification state, never a hard-coded true.

### `TestLocalPasswordSharedAddressIsRefused`

An address several people share signs no one in: it is refused like a wrong password, never as an outage, and issues no session.

### `TestLocalPasswordStaleFailureIsNotCharged`

A wrong password checked against a hash that was replaced meanwhile is not charged to the new credential.

### `TestLocalPasswordVerificationIsBoundedProcessWide`

Argon2 work is bounded process-wide: with every slot taken, a sign-in is refused as unavailable (503) without reading the store or hashing.

- `v.slots <- struct{}{}`: another verification is in flight
- `<-v.slots`: the other verification finishes

### `TestLocalPasswordConcurrencyNeverExceedsBudget`

Concurrent sign-ins never run more verifications than the budget allows.

## mcp_clients_test.go

### `mcpClientStore`

mcpClientStore keeps registered clients in memory; every other store method panics (nil embedded Store), so a test touching one fails loudly.

### `TestMCPRegisteredClientRedirectMatching`

- `"http://localhost:61000/callback":                 true,`: RFC 8252 §7.3: any loopback port
- `"http://127.0.0.1:53682/callback":                 false,`: host must match the registration
- `"https://client.example.test:8443/oauth/callback": false,`: non-loopback is exact
- `"https://client.example.test/callback?integration=tokevo":  true,`: A registered query is part of the URI: exact over https, and over loopback only the port may differ.
- `request.ClientID, request.RedirectURI = RegisteredClientPrefix+"AAAAAAAAAAAAAAAAAAAAAA", "http://localhost:...`: An unknown (or cleaned up) registration is invalid_client, so the client registers again; never unavailable or a bare invalid_request.
- `request.ClientID, request.RedirectURI = "configured", "https://configured.example.test/cb"`: Configured clients stay exact-match and never loopback-relaxed.

### `grantStore`

grantStore adds what approval needs to the client store and records which clients approval touched.

### `grantStore.createErr`

createErr refuses approval the way the Postgres store does (cap, membership, MCP switched off) before anything is recorded.

### `grantStore.CreateMCPGrant`

CreateMCPGrant records a registered client's use with the grant, as the Postgres store does in one transaction.

### `grantStore.ExchangeMCPGrant`

ExchangeMCPGrant redeems a code the fake issued; PKCE and expiry are the Postgres store's job and tested there.

### `exchangeCallback`

exchangeCallback redeems the code in an approval callback.

### `TestMCPConfiguredClientInRegisteredNamespace`

A client an operator configured keeps its configured rules even when its id has the shape Register issues: neither approval nor token exchange looks for or touches a registration. A registered client's exchange does record use.

- `registration, err := service.Register(context.Background(), MCPRegistrationRequest{RedirectURIs: []string{"...`: Control: a registered client's exchange records its use.

### `TestMCPCallbackKeepsRegisteredQuery`

A registered query reaches the client byte for byte, with the response parameters after it; approval and denial build the callback alike.

### `TestMCPAuthorizeDefaultsAnAbsentScope`

A client that names no scope asks for usage and insights, never summaries; a scope that is present is validated as sent.

### `TestMCPRegisteredClientUseAndExpiry`

A refused approval does not count as a use: the registration keeps the one-day unused retention. A registration that expired is invalid_client on approval and on refresh, so the client registers again.

## mcp_service_test.go

### `TestMCPAuthorizationValidation`

- `valid.OrganizationID = 0`: A standard client sends no organization_id: validation passes (the member picks one on the consent page), approval refuses without one.

## org_invite_service_test.go

### `fakeOrgInviteRepo`

fakeOrgInviteRepo implements both InviteRepository (unused here) and OrgInviteRepository, mirroring the real store where one type satisfies both.

### `TestCreateOrgInvite_IsBornApprovedWithAToken`

An organization invitation is issued by an admin, so there is nobody left to approve it — it must be born approved and carry its token immediately, or the recipient has nothing to redeem. It also has to read as approved so the platform access gate admits an external address invited into an org.

### `TestAcceptOrgInvite_RefusesADifferentAddress`

The reason acceptance is not simply "bearer of the token joins": a link forwarded to the wrong person, or pasted into a shared channel, must not enrol whoever opens it.

### `TestAcceptOrgInvite_RefusesAPlatformAccessRequest`

A platform access request has no organization on it. Redeeming one through the organization path would be a membership grant nobody authorized.

## org_provisioning_bootstrap_test.go

### `TestEnsureIntentForUserCreatesExactlyOneIntent`

- `if _, err := svc.EnsureIntentForUser(ctx, 7); !errors.Is(err, ErrOrgProvisioningNotWired) {`: Flag off: refused before anything is written, exactly like the key path.
- `for _, step := range []struct {`: Once the intent is ACTIVE, the bootstrap sees the finished handshake rather than starting a new one.
- `done, err := svc.EnsureIntentForUser(ctx, 7)`: Once ACTIVE, a bootstrap sees the finished handshake — same intent, state ACTIVE with the org and subject core reported — rather than a new one.

## password_auth_service_test.go

### `fakeDirectory`

fakeDirectory is an in-memory CredentialDirectory. Its password grant mirrors Keycloak with the realm's verify-email requirement on: right credentials on an unverified account answer "account not fully set up".

### `fakeDirectory.clearFails`

clearFails makes ClearPassword fail, to prove nothing is verified when the password cannot be removed.

### `fakeDirectory.order`

order records the mutating calls, so tests can pin the sequence.

### `unverifiedTokenDirectory`

unverifiedTokenDirectory issues a session even though the address is not verified, as Keycloak would with the realm's verify-email switch off.

### `TestRegisterThenVerifyRequiresPassword`

- `if _, err := svc.VerifyEmail(ctx, link.token, "not the password", ""); !errors.Is(err, passwordauth.ErrInva...`: Someone holding only the link (the inbox owner, when a stranger registered their address) cannot verify the stranger's account.
- `if _, err := svc.VerifyEmail(ctx, link.token, "correct horse battery", ""); err != nil {`: Idempotent: a second click signs in again.

### `TestResetPasswordEndsTokevoSessionsAndSaysWhenItCannot`

A reset ends the Tokevo-issued sessions as well as the provider's, and reports truthfully when it could not.

- `revoker.err = errors.New("db down")`: The password still changes when the revocation fails, but the answer must not claim every session was ended.

## service_account_service_test.go

### `fakeServiceAccountRepo.orgTeams`

orgTeams are the teams of org 1; agents are the live agents GetServiceAccount finds.

### `TestServiceAccountCreate`

- `if k.AgentAssigned() || k.AgentLabel != "" || k.AgentID != "" {`: The agent is the identity: its keys carry no personal-key classification (ck_api_keys_service_inference), so the client is observed, not declared.
- `if ttl := time.Until(k.ExpiresAt); ttl > 181*24*time.Hour || ttl < 179*24*time.Hour {`: 400 days is clamped to the 180-day ceiling.

### `TestServiceAccountCreateInOwnTeam`

A team's owner/admin creates agents in that team only.

### `TestServiceAccountAuthority`

Authority narrows a caller's team.admin buckets to the active org's teams.

### `TestServiceAccountManageFollowsOwner`

Every write and manager-only read refuses an agent whose owner the caller does not reach, before anything is written.

### `TestServiceAccountCaptureMode`

An agent's capture ceiling is normalized on the way in: empty is inherit, case and spaces are forgiven, anything else is refused before a write.

- `mode = "off"`: Whoever cannot manage the agent cannot change its ceiling either.

## signin_policy_test.go

### `TestSignInPolicyEffectiveIsCapableAndOverrideElseDefault`

- `limited := NewSignInPolicy(&fakeOverrides{values: map[string]bool{"email_code": true, "self_signup": true}},`: A method the deployment cannot serve stays off, whatever is stored.

### `TestPasswordServiceFollowsLiveSwitches`

The services consult the policy on every call, so a console change takes effect without a restart.

### `TestEmailCodeServiceFollowsLiveSwitches`

- `src.values["email_code"] = false`: Switching the method off also stops redemption of a code already sent.

## sso_service_test.go

### `fakeFetcher`

fakeFetcher returns the URL as the document, and refuses any URL on a blocked host.

### `declaredProvenance`

declaredProvenance is the user-profile declaration Save requires.

### `TestSSOServiceSaveOIDCThenSAML`

- `in.ClientSecret, in.Enforced = "", true`: Editing without re-entering the secret keeps Keycloak's stored one.
- `if _, err := svc.Save(ctx, 8, SSOInput{Protocol: "saml", MetadataURL: "https://idp.other.test/md", Domains:...`: Another org cannot take the domain.
- `kc.mappers = nil`: SAML gets attribute mappers, and every provider the provenance stamp.
- `if _, err := svc.Save(ctx, 8, SSOInput{Protocol: "oidc", MetadataURL: "https://idp.other.test/oidc", Client...`: Switching protocol replaces the Keycloak provider (its type cannot change).
- `if err := svc.RemoveDomain(ctx, 8, "other.test"); err != nil {`: Losing the last domain disables the connection in Keycloak as well.

### `TestSSOServiceRefusesInternalDestinations`

- `if _, err := svc.Save(ctx, 7, SSOInput{Protocol: "saml", MetadataURL: "https://169.254.169.254/latest", Dom...`: The metadata URL itself.
- `svc = NewSSOService(store, kc, fakeFetcher{blocked: "/token"}, "http://kc.test/realms/tokevo")`: A public document whose token endpoint points inside.
- `svc = NewSSOService(store, kc, fakeFetcher{}, "http://kc.test/realms/tokevo")`: SAML: Keycloak is told never to re-fetch metadata on its own.

### `TestSSOServiceCheckAccountProvenance`

- `kc.linkErr = errors.New("must not be called")`: No connection has ever existed: no Keycloak call, nothing refused.
- `if err := svc.CheckAccountProvenance(ctx, "kc-mallory", "mallory@victim.test"); !errors.Is(err, sso.ErrDoma...`: An account the org provider created for a foreign address, now signing in with a password (no identity_provider claim): refused.
- `delete(kc.links, "kc-mallory")`: Unlinked, and the connection deleted: the account's origin still holds.
- `kc.linkErr = errors.New("keycloak down")`: Keycloak unavailable: refuse rather than trust.

### `TestSSOServiceCanceledFirstSaveKeepsProvenance`

A first save that dies after Keycloak has the provider but before the policy is written must still leave history behind, or the orphan provider's accounts would skip the provenance check entirely.

# tokevo-services/services/auth/internal/repository/postgres: tests

## admin_seed_test.go

### `TestCatalogSeedMigration`

TestCatalogSeedMigration pins the RBAC catalog seed: a fresh auth schema must contain the full system catalog without any help from core. The counts asserted below are the CURRENT ones for this train (10 roles, 26 permissions, 58 grants) — measured, not derived. When a migration moves roles, permissions or grants, re-measure and update them.

- `if counts["roles"] != 10 {`: 9 seeded ranks (owner/admin/member at platform, org and team) plus billing_admin at org scope. manager is retired. The agents permission adds no role: a team's agents are managed through team.admin.
- `if counts["perms"] != 27 {`: The fixed-role catalog contains 27 permissions and 60 grants, including org.providers.manage for owner and admin (bring your own key) and org.agents.manage for owner and admin; the platform and organization prompt template permissions are absent.
- `for _, scope := range []string{"platform", "org", "team"} {`: The seed must be resolvable by the primitives the store relies on.

### `TestEnsurePlatformOwnerByEmail`

TestEnsurePlatformOwnerByEmail pins the SYSTEM_ADMIN_EMAIL startup seed: allowlisted operators receive a durable platform/owner assignment in the authoritative store, idempotently, across duplicate user rows that share an email.

- `aliceDup, err := store.UpsertUser(ctx, identity.ExternalIdentity{`: Duplicate account sharing the email (different subject) — the pre-consolidation identity-sync era produced these; the seed must cover every row so admin standing survives whichever the session hits.
- `granted, err = store.EnsurePlatformOwnerByEmail(ctx, "alice@example.com")`: Idempotent re-run: nothing new to grant.
- `claimed := mustUser(t, store, "claims-bob", "bob@example.com")`: An unverified address proves nothing about who holds it.
- `granted, err = store.EnsurePlatformOwnerByEmail(ctx, "nobody@example.com")`: Unknown email: no rows, no error — operator hasn't logged in yet.

## apikey_agent_test.go

### `TestAgentClassificationRoundTripsThroughStoreAndCredential`

TestAgentClassificationRoundTripsThroughStoreAndCredential drives the agent classification end to end against a real Postgres: mint with an agent, the CAS edit, the revision audit written by trigger, and — the part that makes attribution request-time — the classification surfacing on ValidateAPIKey exactly as it stands for the NEXT request.

- `typ, label, key := "custom", "Support assistant", agentattr.Identity(agentattr.TypeCustom, "Support assista...`: Mint with a custom agent: revision 1, identity derived from the label.
- `plain, err := store.CreateAPIKey(ctx, apikey.Key{`: A plain mint stays unassigned at revision 0 and writes no audit row.
- `identity, ok, err := store.ValidateAPIKey(ctx, "sk_test_agent_custom")`: The credential path reports the live classification.
- `updated, ok, err := store.SetAPIKeyAgent(ctx, minted.ID, 1, "codex", "", "codex", uid)`: CAS edit: reassign to a built-in type at revision 1 → 2.
- `identity, _, _ = store.ValidateAPIKey(ctx, "sk_test_agent_custom")`: The NEXT credential validation observes the new revision.
- `if _, ok, err := store.SetAPIKeyAgent(ctx, minted.ID, 1, "opencode", "", "opencode", uid); err != nil || ok {`: A stale expectation matches nothing and writes nothing.
- `var revisions int64`: The audit trail has one row per revision, append-only.
- `if err := store.RevokeAPIKey(ctx, minted.ID, futureExpiry().Add(-time.Hour)); err != nil {`: A revoked key is excluded from the write.
- `` if _, err := store.db.ExecContext(ctx, `UPDATE api_keys SET agent_type = 'custom', agent_key = 'custom:zz',... ``: The shape CHECK refuses a direct write that bypasses the Go normaliser.
- `` if _, err := store.db.ExecContext(ctx, `UPDATE api_keys SET agent_type = 'codex', agent_key = 'codex' WHERE... ``: And a silent change without a revision bump is refused by trigger.
- `views, err := store.ListOrganizationAgentKeys(ctx, orgID)`: The organization projection sees both keys; the historical view knows the retired custom identity even though no key carries it any more.

## apikey_default_team_test.go

### `TestPersonalDefaultTeamKeyLifecycle`

- `if err := s.RevokeAPIKey(c, created.ID, time.Now()); err != nil {`: Refused attribution must never prevent revocation.

## apikey_derived_team_test.go

### `TestPersonalKeyDerivesFirstTeamWhenNoneChosen`

TestPersonalKeyDerivesFirstTeamWhenNoneChosen covers the read-side attribution for keys minted without a default_team_id: the identity carries the owner's lowest-numbered team in the key's OWN organization, chosen fresh on every authentication and never written to api_keys. The contract is the mirror image of the explicit path — an explicit team refuses the key when its grant disappears; a derived team simply moves or goes away, because nothing was ever promised.

- `for _, team := range []struct{ id, org int64 }{{30, 910}, {31, 910}, {40, 911}} {`: Two teams in org 910 (31 sorts after 30) and one in org 911.
- `if _, err := s.db.ExecContext(c,`: Backdated behind rbac_meta.team_derivation_cutoff, because derivation is for keys that PREDATE the team question. A key minted today was asked and its NULL is an answer — see TestDerivationRespectsAnExplicitDeclineAfterTheCutoff.
- `listed := listedKey(t, s, member.ID, created.ID)`: The owner-facing listing must report the SAME team the claim will carry — that is the whole point of attributed_team_id — while the stored column stays NULL so nothing about derivation is frozen.
- `if err := s.SetActiveOrganization(c, member.ID, 911); err != nil {`: The key is pinned to org 910; the owner's active org must not pull team 40 (org 911) into the derivation.
- `if err := s.SyncTeamMemberRemoval(c, 30, member.ID); err != nil {`: Losing the derived team moves attribution instead of refusing the key.
- `if err := s.SyncTeamMember(c, 31, member.ID, 910, "member"); err != nil {`: Rejoining picks the derivation straight back up.
- `if _, err := s.db.ExecContext(c,`: A stored grant persists in api_keys even when it no longer authorises anything: an expired team grant must not be derived either.

### `TestExplicitDefaultTeamOutranksDerivation`

TestExplicitDefaultTeamOutranksDerivation: a chosen team is honoured even when the owner's lowest-numbered team is a different one, and it keeps the explicit path's refusal semantics.

- `if created.AttributedTeamID != 51 || created.DefaultTeamID != 51 {`: The create response (INSERT ... RETURNING) and the listing both report the explicit team as the attributed one, equal to default_team_id — the shape the UI reads as "fixed at creation".

### `TestManagementKeyNeverDerivesATeam`

TestManagementKeyNeverDerivesATeam: derivation is limited to the keys that could have carried an explicit default_team_id (ck_api_keys_default_team), so a control-plane key stays unattributed however many teams its owner is on.

### `TestDerivationRespectsAnExplicitDeclineAfterTheCutoff`

TestDerivationRespectsAnExplicitDeclineAfterTheCutoff: every creation path now ASKS for a team and "no team attribution" is one of the answers, so on a key minted after rbac_meta.team_derivation_cutoff a NULL default_team_id records a decision rather than a gap. Deriving anyway would override it — and because the team travels into the delegation claim and core selects team rate-limit buckets and shared budgets from it, the decline is about enforcement, not only reporting.

- `mint("sk_test_after_cutoff", "tarc")`: A key minted now is "after the cutoff" — the migration stamped it when it ran, which is before this test created anything.
- `mint("sk_test_before_cutoff", "tbrc")`: The same key, backdated to before the cutoff: it could not have been asked, so it derives.
- `` if _, err := s.db.ExecContext(c, `UPDATE rbac_meta SET team_derivation_cutoff = NULL WHERE id = 1`); err !=... ``: No cutoff recorded is the world before the attribution cutoff: derive for everything.

### `listedKey`

listedKey returns the owner's view of one key through ListAPIKeys — the projection the /auth/api-keys handlers serve.

## apikey_issuance_test.go

### `TestCLIRotationRollbackPreservesCredential`

- `key.ReplaceKeyID = old.ID`: Force the INSERT to violate hash uniqueness after the old key was revoked.

## apikey_last_used_test.go

### `TestLastUsedDebouncerClaimsOncePerInterval`

- `if !d.claim("k1", t0.Add(-time.Hour), 5*time.Minute) {`: A clock that stepped backwards must not suppress writes forever.

### `TestLastUsedDebouncerIsBounded`

- `d = newLastUsedDebouncer(2)`: Expired entries are reclaimed before live ones are dropped.

### `TestValidateAPIKeyDebouncesLastUsedAt`

TestValidateAPIKeyDebouncesLastUsedAt is the DB-backed contract: the first accepted validation stamps, repeats inside the interval do not write, a stamp another replica made recently is not rewritten, an old stamp is refreshed, and a refused credential is never stamped.

- `store.lastUsed = newLastUsedDebouncer(lastUsedMaxKeys)`: Another replica (an empty process map) stamped it moments ago: the conditional UPDATE matches nothing and writes no tuple.
- `` if _, err := store.db.ExecContext(ctx, `UPDATE api_keys SET last_used_at = now() - interval '10 minutes' WH... ``: A stamp older than the interval is refreshed.
- `` if _, err := store.db.ExecContext(ctx, `UPDATE api_keys SET last_used_at = NULL WHERE id::text = $1`, id); ... ``: A refused (disabled) key is never stamped, even with an empty map.
- `if _, ok, err := store.SetAPIKeyDisabled(ctx, id, false); err != nil || !ok {`: Interval 0 restores the write on every validation.

### `rowVersion`

rowVersion is the row's xmin: it changes exactly when a new tuple is written.

## app_access_race_test.go

### `TestLeavingAnOrganizationEndsConsent`

TestLeavingAnOrganizationEndsConsent: a delegation does not survive its member leaving, by any path, so being restored later needs fresh consent.

- `first := delegate()`: Removed by the core mirror, then restored by it before the consent would have expired: the application may not act for her again.
- `second := delegate()`: A soft removal (status or deleted_at) ends it too.

### `TestRoleAssignmentUpdatesAreEvents`

TestRoleAssignmentUpdatesAreEvents: renewing an assignment (Store.Assign upserts expires_at) and moving its expiry into the past are role changes in the feed; an update that changes nothing about the role is not.

- `` update(`expires_at = now() + interval '1 day'`) ``: renewed after it lapsed
- `` update(`granted_at = now()`) ``: nothing about the role

### `TestIssuanceSeesTheDisableItWaitedFor`

TestIssuanceSeesTheDisableItWaitedFor: a directory token or a delegation requested while the application is being disabled waits for the organization lock and then sees the application disabled. Checked in the statement that waited, it saw the enablement as of before the wait and left a live credential behind the revocation sweep.

- `disable, err := store.db.BeginTx(ctx(), nil)`: The disable, held open: SetApplicationEnabled's own statements.
- `t.Cleanup(func() { _ = disable.Rollback() })`: A failure below must not leave the lock held under cleanup.

### `TestConsentRacingARemoval`

TestConsentRacingARemoval: a delegation requested while the member is being removed waits for the removal and is refused; it is never inserted after the removal's revocation ran.

## app_access_test.go

### `readAll`

readAll reads the feed once every transaction now running has finished. The feed serves nothing newer than the oldest running transaction of the whole database server, so another test's transaction would otherwise hide events this one committed. A test that holds a transaction open itself uses readServed.

### `TestIdentityEventsFeed`

TestIdentityEventsFeed pins the change feed: every membership, role, account and application change is written by trigger in the change's own transaction, scoped to each organization it concerns, in commit-safe order.

- `if got := eventKinds(func() []appaccess.Event { e, _ := readAll(t, store, b, appaccess.Cursor{}); return e ...`: Org b sees only what concerns it: the person joined, was suspended and restored. Nothing from org a leaks.
- `first, _, _ := store.ListEvents(ctx(), a, "org", appaccess.Cursor{}, 3)`: Paging resumes exactly after the cursor.
- `slow, err := store.db.BeginTx(ctx(), nil)`: A change whose transaction is still open holds back every later change, so a cursor can never pass it.
- `` if _, err := store.db.ExecContext(ctx(), `UPDATE identity_events SET created_at = now() - interval '40 days... ``: Pruning raises the floor: a cursor below it must start again.

### `TestApplicationAccessLifecycle`

TestApplicationAccessLifecycle covers enablement, directory tokens, delegations and eligibility facts, and that disabling an application revokes what was issued under it.

- `newToken := func(org int64, hash string) (appaccess.DirectoryToken, error) {`: Directory tokens: only while enabled, capped, resolvable while live.
- `delegate := func(org, user int64) (appaccess.Delegation, error) {`: Delegations: members only, application enabled, one live each.
- `if err := store.SetApplicationEnabled(ctx(), on, "example-app", false, alice); err != nil {`: Disabling the application revokes its tokens and delegations at once.
- `if err := store.SetApplicationEnabled(ctx(), on, "example-app", true, alice); err != nil {`: Re-enabling does not resurrect what was revoked.
- `page, err := store.ListMembers(ctx(), on, 0, 10)`: The member snapshot: humans with an active membership, by id.

## cli_login_sessions_test.go

### `TestCLILoginSessionLifecycle`

TestCLILoginSessionLifecycle exercises the real SQL against a throwaway schema: create → find → decide → one-time claim → expiry sweep. Skipped unless TOKEVO_AUTH_TEST_DB_DSN is set (see testdb_test.go).

- `if _, err := store.CreateCLILoginSession(ctx, clisession.Session{`: Duplicate user code maps to the domain error.
- `if decided, _ := store.DecideCLILoginSession(ctx, created.ID, false, user.ID, now); decided {`: Second decision is a no-op.
- `if _, ok, _ := store.ClaimCLILoginSession(ctx, created.ID, now); ok {`: One-time: a raced second claim reports false.
- `if _, err := store.CreateCLILoginSession(ctx, clisession.Session{`: Expired rows are swept.

## email_login_test.go

### `TestEmailLoginChallengeLifecycle`

- `a := issue("ann@example.com")`: Wrong guesses are counted and spend the challenge.
- `b := issue("ann@example.com")`: A newer request supersedes the older live one (case-insensitively).
- `var wg sync.WaitGroup`: The right link consumes it exactly once, even under concurrency.
- `` if _, err := store.db.ExecContext(ctx, `UPDATE email_login_challenges SET expires_at = now() - interval '2 ... ``: Long-expired rows are pruned on the next request.

## frozen_model_seed_test.go

Phase 2 froze four write paths: custom-role creation, role inheritance and scope-role attachment involving system roles, and direct Owner assignment at org or team scope.

Several existing tests used those paths to \*construct\* a state, not to test them — a second live team owner, a custom role to hang inheritance off, a scope-role grant to resolve through. Those states are still reachable (a transfer holds two owners between its promote and demote, and any row seeded before the freeze survives until Phase 7 drops the tables), so the behaviour they cover still needs testing. The helpers below seed such rows directly, which keeps those tests honest about \*resolution\* while the API refuses the \*write\*.

Seeding directly in a test is deliberate and narrow. Production code must go through the store: R8 exists because raw writes bypass the floor, the audit log and the version bump.

### `TestRoleModelIsFrozen`

TestRoleModelIsFrozen pins all four closed write paths. Each was a way to change what a principal may do without going through the per-principal assignment the owner floor and the audit log watch.

- `if _, err := store.AddRoleInheritance(c, memberID, adminID); !errors.Is(err, rbac.ErrRoleModelFrozen) {`: Re-parenting `member` onto `admin` would silently widen what every member holds — a role edit by another name.
- `if _, err := store.AttachScopeRole(c, AttachScopeRoleInput{`: Attaching a role to a scope grants it to every current and future member at once, bypassing the per-principal path.
- `user := mustUser(t, store, "frozen-platform", "frozen-platform@example.com")`: The guard is scoped to org and team. Platform assignment is how admin seeding and first-user bootstrap grant standing, and both must keep working.

  Asserted with OWNER, not member. The carve-out being pinned is specifically "owner is still assignable AT PLATFORM SCOPE" — member was never a candidate for ErrOwnerNotAssignable, so a member assignment succeeds whether the carve-out holds or not and the subtest would keep passing while the thing it names breaks.

## identity_review_regression_test.go

### `TestIdentityFeedInvalidationsRequireAuthoritativeSnapshot`

The feed is a no-loss invalidation stream, NOT chronological state deltas. An earlier allocated xid can mutate a row after a newer transaction. The notifications arrive in xid order; consumers must refresh current authority rather than replay a late user.restored notification as a permission grant.

- `var xid string`: Allocate T1's xid without locking the user being changed by T2.
- `first, next, err := store.ListEvents(c, org, "org", start, 1)`: Pagination must retain both committed notifications, including the later mutation by the older xid; sorting by event id alone loses this property.

### `TestReviewConcurrentRebindCannotReplaceCurrentSubject`

Both requests initially see an eligible legacy binding. The second waiter must recheck the target after the first one binds it to the current issuer.

- `ticker := time.NewTicker(10 * time.Millisecond)`: Observe both UPDATE statements actually waiting on this schema's users relation; a fixed sleep would not prove they shared the old snapshot.

## idp_sync_test.go

### `TestIdPSyncStoreLifecycle`

- `if got := candidateIDs(t, store, 0, 10); len(got) != 1 || got[0] != active {`: Candidates: the issuer's live humans that are active or sync-held.
- `` if _, err := store.db.Exec(`INSERT INTO refresh_tokens (user_id, token_hash, expires_at) VALUES ($1, 'rt-ac... ``: A live refresh token, to prove suspension ends sessions.
- `cs, err := store.ListIdPSyncCandidates(ctx, kcIssuer, 0, 10)`: Still a candidate (sync-held), flagged as such.
- `var action, actorKind, reason, requestID string`: The audit row names the system actor and the run.
- `if applied, err := store.ApplyIdPSyncChange(ctx, kcIssuer, runID, idpsync.Change{`: Restoring an operator-held user is refused by the store itself.
- `if _, err := store.SetUserDisabled(ctx, active, true); err != nil {`: An operator who suspends a sync-held user takes it over.
- `if _, err := store.SetUserDisabled(ctx, active, false); err != nil {`: Operator re-activates, sync suspends again, directory comes back: the sync lifts its own suspension.
- `wrong := idpsync.Change{Candidate: idpsync.Candidate{UserID: other, Subject: "g-1"}, Action: idpsync.Action...`: A change aimed at the wrong issuer never lands.

## local_credentials_test.go

### `TestLocalPasswordLifecycle`

- `for i := 0; i < 2; i++ {`: Failures count up and lock at the threshold, which resets the counter.
- `if ok, err := store.FinalizeLocalLogin(ctx, user.ID, h1); err != nil || ok {`: A verified password never finalizes under a LIVE lock, and never clears it.
- `` if _, err := store.db.ExecContext(ctx, `UPDATE local_credentials SET locked_until = now() - interval '1 sec... ``: Once the lock has expired, success clears it and the counter.
- `` if _, err := store.db.ExecContext(ctx, `INSERT INTO refresh_tokens (user_id, token_hash, expires_at) VALUES... ``: A password change keeps the account, clears the lock and revokes refresh tokens.
- `` if _, err := store.db.ExecContext(ctx, `UPDATE users SET disabled_at = now() WHERE id = $1`, user.ID); err ... ``: A disabled account is reported as such.

### `TestLocalPasswordConditionalModes`

- `if _, outcome, err := store.SetLocalPassword(ctx, LocalPasswordInput{Email: "other@example.com", Hash: h2, ...`: OnlyIfMissing leaves an existing password alone.

### `TestLocalPasswordFailureAccountingIsConditional`

Failures are charged only to the credential they were checked against and never while a lock is active.

### `TestLocalPasswordProvisioningIsSerialized`

Concurrent provisioning of one address converges on one account, and of several OnlyIfMissing runs exactly one writes.

### `isPlatformOwner`

isPlatformOwner checks for the platform Owner role exactly (Admin is not Owner).

### `TestLocalBootstrapRunsOnce`

The bootstrap runs once: after it completes, a second run is a no-op even when every local credential and the first owner have been removed.

### `TestLocalBootstrapRepairsAnInterruptedRun`

An interrupted bootstrap is recorded as pending for its account; a retry for the same address resumes it, keeping the password it set.

### `TestLocalBootstrapPendingRefusesAnotherAddress`

A pending bootstrap is resumed only for its own address: a restart configured with another email is refused and grants nothing.

### `TestLocalBootstrapNeverGrantsAnAccountItDidNotProvision`

Once the bootstrap has completed, naming another account grants it nothing.

### `TestLocalBootstrapRefusesAnAccountProvisionedFirst`

Bootstrap never adopts a password it did not set: an ordinary write that commits first (bootstrap waits for it on the deployment lock) makes the bootstrap refuse, with no pending record, approval or grant.

- `wctx, cancel := context.WithTimeout(ctx, 5*time.Second)`: The session lock was released: an ordinary write proceeds at once.

### `TestLocalBootstrapExistingAccounts`

An existing account WITHOUT a local password (and an ambiguous address) is handled: the first gets its password attached and Owner exactly, even when it is already a platform Admin; the second is refused.

### `TestEnsurePlatformOwnerByUserIDIsExact`

The CLI's Owner grant is exact and by user ID: an Admin gets Owner, an existing Owner is left alone, and an ambiguous address cannot be resolved.

### `TestLocalBootstrapConcurrentRunsProvisionOnce`

Concurrent bootstraps for different addresses: exactly one provisions.

### `TestLocalPasswordRecheckWaitsForAReset`

A sign-in that finalized against the old hash rechecks it while a reset is in flight: the recheck waits for the reset to commit and sees it.

- `tx, err := store.db.BeginTx(ctx, nil)`: Hold the credential row lock the way a reset does while it revokes.

### `TestLocalBootstrapRefusesADisabledAccount`

A disabled account is never a bootstrap target: refused fresh (with no duplicate account created beside it) and refused on resume.

- `other := openTestStore(t)`: Resume: the account is disabled after the interrupted run.

### `TestLocalBootstrapResumeRevalidatesTheTarget`

On resume the recorded address must still resolve to the recorded user, and the credential must still be the one bootstrap set.

- `` if _, err := store.db.ExecContext(ctx, `UPDATE local_credentials SET password_hash = $2 WHERE user_id = $1`... ``: set-password itself refuses this while bootstrap is pending (TestLocalPasswordResetWaitsForPendingBootstrap); a replacement made outside it is still caught by the fingerprint on resume.

### `TestLocalPasswordProvisioningLocksTheSelectedAccount`

Provisioning row-locks the account it selects: a concurrent rename of that account is waited for and re-checked, so the password never lands on an account that no longer carries the address.

### `TestEnsurePlatformOwnerMakesAnExpiringOwnerDurable`

An expiring Owner assignment does not satisfy the explicit grant: it is made durable before success is reported.

### `TestLocalBootstrapBlocksANewMatchUntilComplete`

Once bootstrap has verified its target, no other account can acquire the address until bootstrap has completed: an insert of a second account with the same email waits on the users table lock, so the uniqueness bootstrap verified still holds when it approves, grants and records completion.

### `TestWithLockedLocalAccount`

The operator CLI's approval and grant run with the address bound to the selected account: a rename of that account, and any write that would give another account the address, wait until both writes have finished.

- `bob, err := store.UpsertUser(ctx, identity.ExternalIdentity{Provider: "keycloak", Issuer: "https://id.examp...`: A competing writer that would give a second account the address (a new account, or another account renamed to it) waits until BOTH real writes (approval and the audited Owner grant, in the locking transaction) have committed and the binding is released.

### `TestLocalPasswordWriteFreezesAddressMembership`

While the password is being written, no other account can acquire the address: a new account with it and a rename of another account to it both wait until the credential transaction commits. Covers the update and the create path.

- `if _, found, err := store.LocalCredentialByEmail(ctx, "ann@example.com"); !errors.Is(err, ErrAmbiguousLocal...`: The address is now shared (by accounts without a password, too): it signs no one in.

### `TestLocalCredentialLookupCountsPasswordlessDuplicates`

Credential lookup decides uniqueness across every live human with the address, not only those with a password: a passwordless duplicate makes the address ambiguous, so sign-in refuses it. Deleted and non-human rows do not count.

- `if _, err := store.UpsertUser(ctx, identity.ExternalIdentity{Provider: "keycloak", Issuer: "https://id.exam...`: One live human without a local password: not found, not an error.

### `TestLocalBootstrapRefusesAnUnverifiedExternalAccount`

Bootstrap never adopts an external identity whose address is unverified: the refusal leaves its credential, verification state, invite and roles untouched and records nothing. A verified external account is adopted.

- `` if _, err := store.db.ExecContext(ctx, `UPDATE users SET email_verified = true WHERE id = $1`, ext.ID); err... ``: Verified by its identity provider: the operator's stated target.

### `TestLocalPasswordRefusesUnverifiedExternalIdentities`

No local-password path adopts an external identity whose address is unverified: set-password (plain, --create on the existing account, --if-missing) and the approval/grant step all refuse it and change nothing. A local account whose flag is somehow unset is still verified by the write.

- `` if _, err := store.db.ExecContext(ctx, `INSERT INTO local_credentials (user_id, password_hash) VALUES ($1, ... ``: The --if-missing fast path's approval/grant step, even for an account that already holds a credential.
- `` if _, err := store.db.ExecContext(ctx, `UPDATE users SET email_verified = true WHERE id = $1`, ext.ID); err... ``: A verified external identity is the operator's stated target.
- `var localID int64`: A local account with an unset flag is verified by the operator's write.

### `TestLocalBootstrapResumeRefusesLostVerification`

A pending bootstrap whose adopted external account loses its verification before the retry stays pending: no approval and no Owner grant.

- `` if _, err := store.db.ExecContext(ctx, `UPDATE users SET email_verified = true WHERE id = $1`, ext.ID); err... ``: Verified again: the same pending bootstrap completes.

### `TestLocalPasswordResetWaitsForPendingBootstrap`

While a bootstrap is pending, set-password will not replace the password it recorded (the resume would then be refused forever); the bootstrap resumes with no password at all, after which the reset works.

- `if _, outcome, err := store.SetLocalPassword(ctx, LocalPasswordInput{Email: "ann@example.com", Hash: h2, On...`: \--if-missing writes nothing, so it is not in the way.

### `TestLocalBootstrapWithoutPasswordNeedsAPendingRecord`

Without a pending record, bootstrap needs a password and writes nothing without one.

### `TestLocalPasswordRefusesMalformedHashes`

A string that only starts with "$argon2id$" is never stored: set-password and a fresh bootstrap refuse it before any write.

### `TestLocalPasswordRefusesInvalidEmails`

The store applies sign-in's address rule itself: an address login would reject never receives a password or completes a bootstrap.

- `if user, _, err := store.SetLocalPassword(ctx, LocalPasswordInput{Email: "  Ann@Example.COM ", Hash: h, Cre...`: Surrounding space and case are normalised, as sign-in does.

### `rbacState`

rbacState reads what an audited assignment leaves behind: the version counter and the number of audit rows.

### `TestWithLockedLocalAccountLostSessionCommitsNothing`

The operator CLI's approval and Owner grant commit with the locking, verifying transaction or not at all: when that session is killed after both writes, neither the invite, nor the assignment, nor its audit row, nor the version bump survives.

- `if err := store.WithLockedLocalAccount(ctx, "ann@example.com", ann.ID, func(ctx context.Context, tx *sql.Tx...`: And on success both commit, with the audit row and the version bump.

### `TestLocalBootstrapLostSessionCommitsNothing`

Bootstrap's approval, Owner grant and completion commit in one transaction: killing its session after the grant leaves the bootstrap pending with no approval and no Owner, and a retry completes it.

- `var pid int`: Terminate exactly the verifying transaction's own backend, read through that transaction; no other session is touched.
- `_, auditsAfter := rbacState(t, store)`: The baseline Member grant for the new account is its own audited write (committed with the account); the Owner grant left nothing behind.

### `TestLocalBootstrapRunsOnASingleConnectionPool`

Bootstrap needs exactly one connection: with the store's pool limited to one, a fresh bootstrap (account, Member baseline, approval, Owner grant, completion) and a resumed one finish instead of waiting forever for a second connection while holding the first.

- `h, _ := localpassword.Hash("a password value")`: An ordinary account creation on the same one-connection pool too.
- `other := openTestStore(t)`: A resume on one connection.

## mcp_application_regression_test.go

### `TestApplicationMCPTokenLiveEnablementAndIssuanceRace`

- `disable, err := store.db.BeginTx(c, nil)`: An operator-side enablement deletion must fail closed even without the service's revocation sweep. Keep the deleting transaction open so a new issuance demonstrably waits for it and must re-read after the lock wait.
- `if err := store.SetApplicationEnabled(c, org, "example-app", false, actor); err != nil {`: The supported disable path permanently revokes only app-bound tokens.

## mcp_clients_test.go

### `mcpOrganization`

mcpOrganization mirrors one organization with an owner and no MCP settings row, so its default decides.

### `TestMCPPersonalOrganizationDefaultsOn`

AC4: a personal organization is on with no settings row; an explicit row decides; a shared (team) organization stays off until enabled.

- `if settings, err := store.SetMCPIdentityDomains(ctx, personal.ID, 911, []string{}); err != nil || !settings...`: Another setting creating the row keeps the personal default on.
- `if _, err := store.SetMCPOrganizationSettings(ctx, personal.ID, 911, false); err != nil {`: The owner can still switch it off: the explicit row decides, and switching off revokes the grant.
- `if err := store.CreateMCPGrant(ctx, mcpgrant.Grant{ID: "00000000-0000-4000-8000-000000000912", UserID: team...`: Even a grant row written behind the service's back cannot be created for a shared organization without a settings row.

### `TestMCPPersonalOrganizationServiceToken`

A personal organization's owner can issue a service token without first switching MCP on: the default is written down with the token's principal.

### `TestMCPClientCleanupKeepsAClientBeingUsed`

Concurrency guard: cleanup and a use of the same client. Cleanup picks the rows it deletes with FOR UPDATE SKIP LOCKED, so a client whose use is in flight (row locked by the touching transaction) is skipped without waiting, and once that use commits the client is young again and kept. Without SKIP LOCKED the cleanup DELETE waits on the row lock and this test fails on its 30-second deadline instead of returning.

- `use, err := store.db.BeginTx(ctx, nil)`: An approval in flight: the use is written but not committed.
- `if err := service.Cleanup(ctx); err != nil {`: Cleanup runs while the row is locked and must neither block nor delete.

## mcp_review_regression_test.go

Regressions for standard MCP clients. Each test orders two writers through the server's own lock state (advisory gates and pg_stat_activity), never through sleeps.

### `mcpGate`

mcpGate holds an advisory lock on its own connection; a trigger the test installs waits on it, pausing a writer at a chosen point in its transaction.

### `waitForMCPLockWait`

waitForMCPLockWait polls until a backend waits on a lock matching where, or fails when a watched call finished first.

### `repeatableMCPStore`

repeatableMCPStore opens a second store on the same schema whose connections default to REPEATABLE READ, so only an MCP transaction's own explicit READ COMMITTED keeps it on statement snapshots.

- `parsed.RawQuery = strings.ReplaceAll(query.Encode(), "+", "%20")`: The driver reads a "+" in a DSN literally, so spaces must be %20.

### `TestMCPDisableWinsBeforeFirstToken`

a disable that writes a personal organization's first settings row wins over a first token issuance waiting for the organization lock. The gate pauses the disable after its insert, still holding the lock; issuance queues behind it and, once the disable commits, must read the row it wrote. The same order also runs with a REPEATABLE READ database default, which only issuance's explicit READ COMMITTED survives.

### `TestMCPDisableAfterFirstIssueAtRepeatableReadDefault`

The inverse order: a first issuance holds the organization lock and has written the default settings row; a disable on a REPEATABLE READ default connection queues on the organization. Once issuance commits, the disable must succeed and revoke the new token. Without the switch's explicit READ COMMITTED its snapshot predates the settings row and the token, and it fails with a serialization error (40001).

### `TestMCPFirstTokenAndFirstSettingsRowDoNotDeadlock`

the first token and another setting's first settings row (identity domains or the legacy email actor) do not deadlock. The gate pauses issuance just before its settings insert, holding the organization lock; the settings save runs then, and both must succeed.

- `var saveErr error`: The save either completes or queues behind issuance; then let issuance insert.

### `TestMCPConnectionCapAtRepeatableReadDefault`

the 25-connection cap holds when the database default isolation is REPEATABLE READ. Two approvals queue on the owner lock at 24 grants; exactly one succeeds.

- `` if _, err := owner.ExecContext(ctx, `SELECT id FROM organizations WHERE id = $1 FOR UPDATE`, request.Organi... ``: Approval locks the organization first (then the user).

### `TestMCPCleanupKeepsUpWithAdmittedRegistrations`

one cleanup tick removes more expired registrations than one tick's admission (600 a minute per process), of both kinds, and keeps live ones; its work is bounded, so a larger backlog drains over later ticks.

- `insert(2001, 12250, "interval '2 days'", "NULL")`: Bounded: a backlog beyond one tick's budget (10,000 per kind) drains over the next tick.

### `TestMCPClientTouchKeepsTheLatestUse`

uses touch a client out of order. A newer use holds the row (paused by a gate) while an older one queues behind it; the older use must not move last_used_at back.

### `cleanupBeforeTouch`

cleanupBeforeTouch is a store whose CreateMCPGrant first lets normal cleanup remove the client: approval paused between its client lookup and the grant transaction that records the use.

### `TestMCPApprovalRefusedWhenCleanupRemovesTheClient`

a client cleaned up after approval looked it up gets no grant.

### `TestMCPRefusedApprovalDoesNotRecordClientUse`

A refused approval records no use, so the registration keeps the one-day unused retention; a granted one records it with the grant.

### `TestMCPApprovalLockOrderMatchesTokenIssuance`

Token issuance and the MCP switch lock the organization and then take a key-share lock on a user (the updated_by / created_by foreign key). Approval locks the organization first and the user only FOR NO KEY UPDATE, so a writer holding the organization lock can still take that key-share lock while approval waits: no deadlock.

- `` if _, err := writer.ExecContext(ctx, `SELECT id FROM users WHERE id = $1 FOR KEY SHARE`, user.ID); err != n... ``: What an insert naming the user through a foreign key takes.

## mcp_service_tokens_test.go

### `TestMCPServiceTokenLifecycle`

- `var kind, issuer, provider, email string`: The organization's MCP principal: a service row with the organization's MCP issuer, no email, no membership, no role and no agent.
- `other, _, err := service.CreateServiceToken(ctx, mcpTestTokenInput(user.ID))`: Every token of one organization acts as the same principal.

### `TestMCPServiceTokenLiveness`

- `agent, _, err := store.CreateServiceAccount(ctx, postgres.CreateServiceAccountParams{Account: serviceaccoun...`: No agent's lifecycle can end an organization's token.
- `` if _, err := store.db.ExecContext(ctx, `UPDATE mcp_service_tokens SET created_at = now() - interval '2 days... ``: An expired token does not resolve.
- `_, secret = issue()`: A disabled organization principal stops every token.
- `` if _, err := store.db.ExecContext(ctx, `UPDATE organizations SET archived_at = now() WHERE id = 901`); err ... ``: An archived organization's tokens do not resolve.
- `if _, err := store.SetMCPOrganizationSettings(ctx, user.ID, 901, false); err != nil {`: Turning MCP off revokes every token; turning it on again does not bring them back, and nothing is issued while it is off.

### `TestMCPServiceTokenMember`

A service token acts only for a live member of its own organization: a human with that verified email and an active membership.

### `TestMCPServiceTokenMemberIdentityDomains`

Identity domains let an alias name a member — the exact address first, and the alias only when exactly one live member answers on the other domains.

- `for _, email := range []string{"casey@other.test", "nobody@acme.test"} {`: Not an identity domain, or no one by that name: still nobody.
- `exact := member("ana-acme", "ana@acme.test")`: The exact address wins over an alias.
- `if _, err := store.SetMCPIdentityDomains(ctx, owner.ID, 901, []string{"jan.test", "acme.test", "acme.vn.tes...`: Two people the alias could mean: refused rather than guessed.
- `if settings, err := store.SetMCPIdentityDomains(ctx, owner.ID, 901, []string{}); err != nil || len(settings...`: Clearing the domains goes back to exact matching.

## membership_round4_test.go

A disabled membership is no membership, enforced at the point of use, with the membership row locked first by every writer. Real Postgres (TOKEVO_AUTH_TEST_DB_DSN).

### `TestOwnerReEnabledKeyStaysRefusedWhileMembershipDisabled`

Item 1: a key its owner switched off before the org disabled them cannot be switched back on while the membership is disabled (the refusal keeps the key's instant and NULL reason), and a user-owned key bound to that org never validates while the membership is disabled, whatever its own state. The personal-org key is untouched; after the membership is re-enabled the owner can switch the key back on and it works.

- `` if _, err := s.db.ExecContext(ctx(), `UPDATE api_keys SET disabled_at = NULL, disabled_reason = NULL WHERE ... ``: Point of use: the key row switched on behind the store's back (a race, an old writer) still does not validate.

### `TestKeyEnableWaitsForAConcurrentMembershipDisable`

Item 1, concurrency: a membership disable that has written but not committed when the owner re-enables a key. The re-enable waits on the membership row and, once the disable commits, refuses. Without the lock it read the old enabled row and switched the key on.

### `TestStateFactReconcilesTeamGrantsWithoutOrganization`

Item 2: historical team grants without organization_id, both grants of a two-person team. The state fact carries core's team ids; auth fills the column before the owner floor and the RBAC filter read it. Team 95: the member is its only owner → the disable is refused. Team 96: the member is an admin → after the disable they resolve no team permission there.

- `if err := s.TransferOwnershipInOrg(ctx(), "team", ownedTeam, f.orgID, f.member, f.owner, f.owner); err != n...`: Hand team 95 to the owner (core's transfer), then the disable goes through and the admin grant on team 96 stops resolving.

### `TestTeamTransferWaitsForAConcurrentDisableOfTheRecipient`

Item 3, disable first: a disable of the recipient that has written but not committed when a TEAM transfer starts. The transfer waits on the recipient's membership row in the team's organization and refuses.

### `TestDisableWaitsForAConcurrentTeamTransferToTheMember`

Item 3, transfer first: a team transfer holding the recipient's membership row (parked on rbac_meta, which a blocker holds) when the recipient's disable starts. The disable waits for the transfer, then its owner floor sees the recipient as the team's only owner and refuses. Without the membership lock the disable passed the floor (the recipient owned nothing yet) and both committed: a disabled member owning the team.

## membership_state_review_test.go

The auth half of items 2, 4, 5, 6 and the missing tests M2, M3. Real Postgres (TOKEVO_AUTH_TEST_DB_DSN).

### `waitBlockedBy`

waitBlockedBy polls until n backends of this database wait on a lock, the first of them behind blockerPID. A second waiter on the same rows is reported blocked by the FIRST waiter (the tuple-lock queue), not by the blocker, so the count is of all lock waiters here. The bound is 30 s; the membership transactions' own lock_timeout (5 s) ends a wait earlier, so callers release the blocker as soon as this returns.

### `TestMembershipStateFactNeverReplacesTheRole`

Item 2 / D2: a state fact never writes a role. The owner changed the role after the disabling admin read it; the disable's fact (even one that still names the older role) must leave the newer role in place.

- `if err := s.SyncMembershipMirror(ctx(), f.orgID, f.member, "member"); err != nil {`: Newer role fact: admin -> member.
- `if err := s.SyncMembershipMirrorState(ctx(), f.orgID, f.member, "admin", boolPtr(true)); err != nil {`: Older-read disable fact arriving after it, naming the old role.
- `if err := s.SyncMembershipMirrorState(ctx(), f.orgID, f.member, "", boolPtr(false)); err != nil {`: And a state fact without any role is accepted (the wire shape core sends).

### `TestMembershipDisableRefusesTheLastHealthyTeamOwner`

Item 4: disabling the only healthy owner of a team under the org is refused, and nothing changes.

- `if err := s.SyncTeamMember(ctx(), team, f.owner, f.orgID, "owner"); err != nil {`: A second healthy owner makes the disable acceptable.

### `TestOwnerFloorDoesNotCountADisabledMembership`

Item 4 (liveness shared with the other floor paths): an owner whose membership is disabled does not count as the remaining owner, so the last HEALTHY owner cannot be revoked out from under the team either.

- `if err := s.SyncMembershipState(ctx(), f.orgID, f.member, true); err != nil {`: Disable the member (the owner remains a healthy owner of team 79).
- `err := s.SyncTeamMemberRemoval(ctx(), team, f.owner)`: Now the owner is the only healthy owner: removing their team grant must trip the floor although the disabled member still holds a row.

### `TestTwoOwnersDisabledConcurrentlyAtMostOneSucceeds`

Item 4, concurrency: two owners of the same team disabled at once — at most one succeeds. Deterministic: a blocker holds the team's owner rows, both disables queue behind it (pg_blocking_pids), then the blocker lets go. Without the two-statement count in lockScopeOwners, the second disable re-reads the locked rows against its old snapshot, still counts the first owner as healthy, and both succeed.

### `TestSwitchRacingADisableCannotSelectTheDisabledOrg`

Item 5: an org switch racing a disable cannot leave the disabled org selected. The "disable" (blocker) has changed the membership and cleared the active org but not committed; the switch must wait on the membership row and then refuse. Without the FOR SHARE lock the switch read the old 'active' status, waited only on the users row, and wrote the disabled org back after the disable committed.

- `if err := s.SetActiveOrganization(ctx(), f.member, f.personalID); err != nil {`: The personal org stays selectable.

### `TestRemovalKeepsTheOriginalDisabledAtOfAnEarlierKey`

Item 6: removal gives EVERY unrevoked key bound to the org the permanent reason, keeping the original disabled_at of a key that was already off.

### `TestDisableAndEnableBumpRBACVersionWithTheRoleUnchanged`

M3: rbac_version moves on disable AND on enable although the role row is unchanged, so a warmed permission snapshot is refreshed both ways.

### `TestOwnerFloorRefusesRepeatableRead`

Isolation guard: the owner floor refuses to run outside READ COMMITTED, where its counting statement would miss a concurrent disable.

## membership_state_test.go

Per-organization member disable / removal. These need a real Postgres (TOKEVO_AUTH_TEST_DB_DSN): what is under test is the SQL — the conditional key writes, the status predicate and the RBAC filter.

### `disableFixture.orgID`

- `orgID      int64`: the shared organization that disables the member

### `disableFixture.personalID`

- `personalID int64`: the member's own organization

### `disableFixture.keyOrg`

- `keyOrg     string`: live key bound to orgID

### `disableFixture.keyEarly`

- `keyEarly   string`: key bound to orgID the member disabled earlier

### `disableFixture.keyOwn`

- `keyOwn     string`: key bound to personalID

### `newDisableFixture`

- `if _, ok, err := store.SetAPIKeyDisabled(ctx(), f.keyEarlyID, true); err != nil || !ok {`: The member switched one org key off themselves before any of this.

### `TestMembershipDisableIsNoMembershipAndEnableRestoresOnlyItsKeys`

- `if keyWorks(t, s, f.keyOrg) {`: Keys: the org-bound key is refused at once, the personal-org key works, the key the member disabled earlier keeps its own (NULL) reason.
- `if hasPermissionAt(t, s, f.member, orgScope, "org.admin") {`: Scope: no org or team authority there, no switch, no active org.
- `if got := roleAtScope(t, s, f.member, "org", f.orgID); got != "admin" {`: The RBAC rows are kept for re-enable.
- `if _, ok, err := s.SetAPIKeyDisabled(ctx(), f.keyOrgID, false); !errors.Is(err, apikey.ErrDisabledByOrganiz...`: The member cannot re-arm the org key themselves. (The store refuses with ErrDisabledByOrganization while the membership is disabled, the same 409 the service answered before.)
- `if err := s.SyncMembershipMirror(ctx(), f.orgID, f.member, "member"); err != nil {`: A routine role write while disabled keeps the membership disabled.

### `TestOrgMemberRemovalDisablesOnlyThatOrgsKeys`

- `if err := s.SyncMembershipMirrorState(ctx(), f.orgID, f.member, "admin", boolPtr(true)); err != nil {`: Disable first, so removal must override the reversible reason.
- `if d, r := keyState(t, s, f.keyEarlyID); !d || r != apikey.DisabledReasonOrgMembershipRemoved {`: The key the member had switched off themselves takes the permanent reason too, so they cannot switch it back on after leaving; its original disabled_at is kept.
- `if err := s.SyncMembershipMirrorState(ctx(), f.orgID, f.member, "member", boolPtr(false)); err != nil {`: A re-invite re-enables nothing: removal keys stay off.

### `TestLosingAMembershipClearsTheActiveOrgAndKeepsTheSession`

Leaving an organization, by removal or disable, clears it as the active one and leaves the person signed in: refresh tokens belong to the account.

### `TestMembershipSyncFailsFastWhenBlocked`

A membership sync blocked behind another transaction's lock fails with lock_not_available within lock_timeout instead of hanging the outbox dispatcher. Deterministic: the blocker holds the membership row lock before the sync starts; the 30 s context bound only catches a hang.

- `"transfer": func() error { return s.TransferOwnership(c, "org", f.orgID, f.owner, f.member, f.owner) },`: The org transfer locks the membership rows under the same lock_timeout.
- `"team transfer": func() error {`: The team transfer and the key re-enable take the same membership lock under the same lock_timeout.

## membership_sync_org_repair_test.go

### `TestResyncRepairsAGrantWhoseOrgDegradedToNULL`

TestResyncRepairsAGrantWhoseOrgDegradedToNULL: outbox events are independent and unordered, so a team grant can land before its organization mirror row. replacePrincipalAtScope deliberately degrades organization_id to NULL in that window rather than failing the write on the FK — but the "already exact" short-circuit used to match on principal/scope/role alone, which made the degradation permanent: a later re-sync of the same role saw an exact match and returned without repairing it.

That is not cosmetic. Every reader that scopes by organization — the API key's derived default team, and per-org custom roles — requires the column, so such a grant silently answers "no team" with nothing to distinguish it from a user who genuinely has none.

- `if err := s.SyncTeamOwner(c, 80, owner.ID, 950); err != nil {`: The grant arrives BEFORE the organization mirror row, which is the whole window this is about.
- `org := OrgMirror{ID: 950, PublicID: "org_0000000000000950", Slug: "org-repair", Name: "R"}`: The org mirror catches up, and the membership is re-synced with the same role — the ordinary steady-state write, and the only chance to repair.
- `before, err := s.rbacVersion(c)`: And the repair is not a rewrite treadmill: a third identical sync is still recognised as exact and changes nothing.

## membership_sync_test.go

### `roleAtScope`

roleAtScope returns the system role name the user holds at the scope, or "".

### `TestTeamMembershipSync`

TestTeamMembershipSync pins the single-writer team membership semantics: replace-at-scope role changes, owner never demoted by member sync, owner floor on removal, purge on team deletion.

- `if err := store.SyncTeamOwner(ctx(), teamID, owner.ID, orgID); err != nil {`: Team creation seeds the owner.
- `if err := store.SyncTeamMember(ctx(), teamID, member.ID, orgID, "member"); err != nil {`: Every synced member lands on the role core sent, and replace-at-scope means a second sync OVERWRITES rather than accumulating.

  The two syncs must use DIFFERENT roles or this proves nothing: with the same role either side, an insert-only regression that never replaced anything would still leave the expected row and pass. member -> admin is a real transition. (It used to be manager -> admin; when the schema retired manager, substituting admin on both sides quietly removed the assertion's teeth.)
- `if n := assignmentCountAtScope(t, store, member.ID, "team", teamID); n != 1 {`: And exactly one assignment survives: a replace that inserted instead of replacing would leave both.
- `if err := store.SyncTeamMember(ctx(), teamID, owner.ID, orgID, "member"); err != nil {`: Member sync never demotes the standing owner.
- `if err := store.SyncTeamMemberRemoval(ctx(), teamID, owner.ID); !errors.Is(err, rbac.ErrScopeOwnerFloor) {`: Removing the last healthy owner violates the floor (R8).
- `if err := store.SyncTeamMemberRemoval(ctx(), teamID, member.ID); err != nil {`: Non-owners can leave freely.
- `if err := store.SyncTeamOwner(ctx(), teamID, member.ID, orgID); err != nil {`: Ownership replacement (transfer-style): seed a new owner, old owner can leave.
- `if err := store.PurgeScopeAssignments(ctx(), "team", teamID); err != nil {`: Team deletion purges the scope without floor checks.
- `if err := store.PurgeScopeAssignments(ctx(), "platform", 1); !errors.Is(err, rbac.ErrInvalidScopeKind) {`: Platform scope is never purgeable.

### `TestOrgMemberRemovalSync`

TestOrgMemberRemovalSync pins removal of org membership: both the membership mirror row and the org-scope grant disappear; the last org owner is floor-protected.

- `if err := store.SyncOrgMemberRemoval(ctx(), orgID, ownerU.ID); !errors.Is(err, rbac.ErrScopeOwnerFloor) {`: The org's only owner cannot be removed.
- `if err := store.SyncOrgMemberRemoval(ctx(), orgID, adminU.ID); err != nil {`: A non-owner removal clears grant + membership row.

### `TestRemoveOwnerFloorConcurrent`

TestRemoveOwnerFloorConcurrent pins the FOR UPDATE serialization of the owner-floor check: two sessions concurrently removing a scope's last two owners must not both succeed (the unlocked two-SELECT form let each count the other as "remaining" and strip the scope of every owner).

- `seedOwnerAssignmentDirect(t, store, b.ID, "team", teamID)`: Two live owners is the state this test needs. Direct Owner assignment is refused since Phase 2, but the state still occurs — a transfer holds two owners between its promote and demote — so it is seeded directly rather than through the refused API.

### `assignmentCountAtScope`

assignmentCountAtScope counts a principal's live assignments at one scope. Replace-at-scope is only observable as a COUNT: checking the role name alone cannot tell a replace from an insert that happens to be read back first.

### `TestMemberSyncLeavesExactlyTheMirroredRole`

An admin can hold a second role at a scope through a direct assignment, and an assignment can lapse. The mirrored role must still end up as the only live one, or a demotion leaves the old permissions in place.

### `TestMemberSyncWaitsForAnOwnershipTransfer`

A member write that starts while an ownership transfer to the same person is committing must not take the ownership away again.

- `gate, err := store.db.Conn(ctx())`: The transfer pauses after writing the new owner, on this advisory lock.

## org_invites_workflow_test.go

### `TestPlatformInviteCallsLeaveOrgInvitationsAlone`

Organization invitations share a table with platform access requests. The platform calls must neither show nor change them.

## principal_scopes_test.go

### `TestListPrincipalScopes`

TestListPrincipalScopes pins the bulk row-filtering read: explicit team grants surface as scope ids, org-admin standing surfaces separately for the caller's fallback expansion, platform admins are flagged, and the rbac_version tracks grant churn so version-keyed caches invalidate.

- `for _, teamID := range []int64{10, 11} {`: member: manager of teams 10 and 11, plain member of team 12.
- `if err := store.SyncOrganizationMirror(c, OrgMirror{ID: 5, PublicID: "org_scopes5", Slug: "s5", Name: "Org ...`: orgAdmin: org.admin of org 5 (via membership sync role 'admin').
- `` if _, err := store.db.ExecContext(c, `UPDATE users SET email_verified = true WHERE id = $1`, platform.ID); ... ``: platform: seeded platform owner, which needs a verified address.
- `scopes, err := store.ListPrincipalScopes(c, member.ID, "team", "team.view")`: team.view: managers and members both hold it -> all three teams.

  team.view is held by every team role. (DB-backed tests only run when TOKEVO_AUTH_TEST_DB_DSN is set.)
- `scopes, err = store.ListPrincipalScopes(c, member.ID, "team", "team.members.remove")`: team.members.remove: the member role does NOT grant it -> none.
- `scopes, err = store.ListPrincipalScopes(c, orgAdmin.ID, "team", "team.view")`: orgAdmin: owner of teams 10-12 + org.admin of org 5.
- `before := scopes.RBACVersion`: rbac_version moves when grants change (cache invalidation contract).
- `if _, err := store.ListPrincipalScopes(c, member.ID, "platform", "admin.users.manage"); !errors.Is(err, rba...`: platform scope kind is rejected (use IsPlatformAdmin for that).

## rbac_admin_ext_test.go

### `TestRoleInheritanceResolution`

TestRoleInheritanceResolution pins the ported hierarchy semantics: a custom role holds permissions ONLY via inheritance, and the closure makes them resolve in the snapshot, the bulk scope reads, and role details.

- `custom := rbac.RoleDefinition{ID: seedCustomRoleDirect(t, store, "release-captain", "team")}`: Custom roles are frozen since Phase 2a, but inheritance resolution must keep working for rows predating the freeze until the tables drop — so seed the role directly.
- `second := rbac.RoleDefinition{ID: seedCustomRoleDirect(t, store, "release-deputy", "team")}`: Cycle prevention: manager inheriting back from the custom role loops.
- `orgAdminID, err := store.systemRoleID(c, "org", "admin")`: Cross-scope inheritance is rejected.
- `captain := mustUser(t, store, "captain", "captain@example.com")`: Assign the custom role and verify resolution end to end.
- `if !snap.Permissions["team:300"]["team.usage.view"] {`: team.usage.view is a TEAM ADMIN grant in the team vocabulary. (DB-backed tests only run with TOKEVO_AUTH_TEST_DB_DSN set.)
- `if err := store.DeleteRoleInheritance(c, custom.ID, teamAdminRoleID); err != nil {`: Detach the edge: the inherited access disappears.

### `TestTransferOwnershipAndAudit`

TestTransferOwnershipAndAudit pins the atomic transfer and the audit trail the admin surfaces read.

- `const orgID = 5550`: Only the current owner can be transferred from. The team's organization comes from core (a team whose organization auth cannot resolve is refused).
- `var strayMemberships int`: A TEAM transfer must not touch org memberships. memberships.organization_id is bound from scopeID, which is only an organization id at org scope — so this block used to insert a membership for "organization 555", granting the new owner OWNER of whatever unrelated org shared that number (and 500ing where none existed). Nothing here should have written one.
- `if err := store.TransferOwnership(c, "platform", 1, founder.ID, successor.ID, founder.ID); !errors.Is(err, ...`: Platform transfer is refused.
- `page, err := store.ListAuditLog(c, AuditLogQuery{Action: "ownership.transfer"})`: The audit log recorded the mutations, newest first, filterable.
- `if all.Total < 3 {`: assignment creates + transfer at minimum

### `TestReassignPrincipalGrants`

TestReassignPrincipalGrants pins the user-merge grant move: rows move to the surviving user, collisions are dropped not duplicated, idempotent.

- `if err := store.SyncTeamOwner(c, 801, survivor.ID, 0); err != nil {`: Collision: both hold manager on team 801.
- `if err := store.SyncTeamOwner(c, 803, legacy.ID, 0); err != nil {`: survivor is owner of 802 (member sync doesn't demote) — give legacy a non-colliding manager grant at 803 instead for the move count.

## rbac_admin_owner_floor_test.go

### `ownerAssignmentPublicID`

ownerAssignmentPublicID returns the public id of the user's org-scope assignment, which SyncMembershipMirror creates as a side effect.

### `TestRevokeOrgOwnerFloor`

TestRevokeOrgOwnerFloor pins the scoped owner floor (R8) on the RBAC-admin revoke path.

Before this test's fix, Store.Revoke checked a floor only when scope_kind == "platform" and deleted org- and team-scope assignments unconditionally. Because core authorizes an org-scope revoke for anyone holding org.admin at that org (handlers/rbac/authority.go), an org admin could strip their own organization's last owner through the very API R8 tells callers to use, leaving the org with no owner and no transfer path. membership_sync's removePrincipalAtScope guarded only the \*membership removal\* route; this covers the RBAC-admin route with the same semantics.

- `if err := store.Revoke(ctx(), ownerAssignment); !errors.Is(err, rbac.ErrScopeOwnerFloor) {`: The org's only owner cannot be revoked through the admin path.
- `if got := roleAtScope(t, store, ownerU.ID, "org", orgID); got != "owner" {`: Still there — the refusal must not have deleted anything.
- `if err := store.SyncMembershipMirror(ctx(), orgID, secondU.ID, "owner"); err != nil {`: With a second owner present the floor is satisfied and the revoke lands.

### `TestOrgRoleSyncOwnerFloor`

TestOrgRoleSyncOwnerFloor pins the floor on the third path: the roster sync that \*replaces\* an org assignment. It deletes the prior grant outright, so a roster demotion of the last owner (owner -> member) would orphan the org without ever calling the membership-removal path that R8's floor lived in.

Ownership transfer is unaffected: it promotes the incoming owner first, so a second live owner exists by the time the outgoing one is demoted.

- `if err := store.SyncMembershipMirror(ctx(), orgID, ownerU.ID, "member"); !errors.Is(err, rbac.ErrScopeOwner...`: Demoting the sole owner through the roster is refused.
- `if err := store.SyncMembershipMirror(ctx(), orgID, otherU.ID, "owner"); err != nil {`: Promote-then-demote (the transfer shape) succeeds.

### `TestOrgRoleSyncOwnerFloorConcurrent`

TestOrgRoleSyncOwnerFloorConcurrent is the regression test for the race a review caught on this PR.

The first version of the org_sync floor check was a plain SELECT EXISTS. That reads like the locked version and is not equivalent: under READ COMMITTED, two sessions demoting the org's last two owners each run their check before the other commits, each sees the other as "remaining", and both proceed — leaving the org with no owner at all.

removePrincipalAtScope documented exactly this hazard and used FOR UPDATE; the new copy dropped it. All three paths now share lockScopeOwners, so the lock cannot be omitted by one of them again.

With the lock, one demotion wins and the other trips the floor.

- `var owners int`: The org must still have an owner.

### `TestOwnerFloorIgnoresUnusableOwners`

TestOwnerFloorIgnoresUnusableOwners pins the attack the floor was open to: satisfying it with a principal nobody can log in as.

The floor's purpose is that SOMEBODY can still administer the scope. Counting assignment rows alone let that be defeated through the check rather than around it — leave a second "owner" whose account is suspended, revoke the real one, and the count reports an owner remaining while the org is in practice ownerless.

- `if _, err := store.db.ExecContext(ctx(),`: Two live owners: the floor is satisfied and a revoke would land. Suspend one and it must stop counting.
- `if _, err := store.db.ExecContext(ctx(),`: Re-enable, and the same revoke is allowed: the predicate is liveness, not a blanket refusal.

### `TestDeleteRoleCannotEmptyThePlatformFloor`

TestDeleteRoleCannotEmptyThePlatformFloor pins the third path into the floor.

Revoke checks it. DeleteRole did not, and deleting a role cascades its assignments — so the floor could be emptied by a sequence in which every individual step was allowed:

1. create a custom platform role carrying admin.workspace.manage
2. assign it (now two platform admins)
3. revoke the system Owner — permitted, the custom role holds the floor
4. delete the custom role — nobody can administer the deployment

- `if err := store.DeleteRole(c, roleID); !errors.Is(err, rbac.ErrLastPlatformAdminFloor) {`: This role is now the deployment's only platform administrator. Deleting it would cascade that assignment away.
- `second := mustUser(t, store, "floor-delete-2", "floor-delete-2@example.com")`: With a second, independent platform admin the delete is allowed again — the check is "would this empty the floor", not "is this role special".

### `TestReplaceRoleGrantsCannotEmptyThePlatformFloor`

TestReplaceRoleGrantsCannotEmptyThePlatformFloor pins the quieter sibling of the DeleteRole path. Nothing is deleted: the assignments survive and simply stop conferring administration.

- `if err := store.ReplaceRoleGrants(c, roleID, []int64{harmlessPerm}); !errors.Is(err, rbac.ErrLastPlatformAd...`: This role is now the only platform administrator. Stripping its floor permission would leave the deployment unadministrable without deleting a single row.
- `var stillFloor bool`: The refusal must have rolled back, not just reported: the role still carries the floor permission.
- `if err := store.ReplaceRoleGrants(c, roleID, []int64{floorPerm, harmlessPerm}); err != nil {`: A replace that KEEPS a floor permission is still allowed.

### `TestRevokeMachineOwnerCannotEmptyScope`

TestRevokeMachineOwnerCannotEmptyScope pins the principal-kind gap.

AssignInput.Validate lets an api_key or service principal hold `owner`, and the floor branch used to run only for user principals — so a scope whose SOLE owner was a machine principal fell through to the unconditional delete and ended with zero owner rows. Ownership then cannot be transferred, because transfer promotes from an incumbent and there is none.

The machine principal still does not satisfy the RECOVERY floor: it cannot log in. Both facts hold at once, which is why the check tests two invariants rather than one.

- `machinePublicID := newRBACPublicID("rba")`: The scope's only owner is a service principal.

  Seeded with raw SQL on purpose. Assign now refuses `owner` at org/team scope outright (ErrOwnerNotAssignable — ownership moves by transfer), so this row cannot be created through the API any more. That does NOT make the case hypothetical: rows like it predate the freeze, and Revoke is the path that has to cope with what is already in the table. A floor that only defends states the current API can still produce is not a floor.
- `human := mustUser(t, store, "floor-machine", "floor-machine@example.com")`: Give the org a real human owner, and the machine grant becomes removable: rows remain AND a usable human owner remains.
- `humanAssignment := ownerAssignmentPublicID(t, store, human.ID, orgID)`: And the human owner is still protected — a machine principal must never be what stands between a scope and having no usable owner.

## role_code_test.go

### `TestRoleCodeStaysInStepWithoutWriterChanges`

TestRoleCodeStaysInStepWithoutWriterChanges pins the transitional trigger.

The obvious Phase 7 sequence — add role_code, rebuild the uniqueness indexes on it, drop the FK — breaks every writer the moment the indexes change: Store.Assign upserts with ON CONFLICT on role_id, and the membership-sync paths INSERT raw SQL that has never heard of role_code. Both fail outright.

So the migration is non-breaking: a trigger fills role_code in, and the role_id indexes keep owning uniqueness until writers are converted.

- `if _, err := store.Assign(c, rbac.AssignInput{`: Store.Assign knows nothing about role_code.

### `TestRecoveryRolesCannotExpire`

TestRecoveryRolesCannotExpire pins Q16.

Assignments carry expires_at and permission resolution simply stops reading the row once it passes — there is no revoke transaction for the owner floor or the platform-admin floor to intercept. An expiring sole Owner therefore lapses silently, and the scope is then stuck: transfer rejects an expired incumbent, and the orphan-claim path does not apply because owner_id is still set. Refusing where the expiry would be SET is the only place this can be caught.

- `member, err := store.systemRoleID(c, "platform", "member")`: A non-recovery role may still expire — temporary access is a real use case and this guard must not swallow it.

### `TestRecoveryRoleGuardIsGrantBased`

TestRecoveryRoleGuardIsGrantBased pins a review finding: matching by role NAME missed custom platform-scope roles that carry the floor's permissions.

The platform floor is grant-based — it counts any assignment whose role grants admin.users.manage / admin.workspace.manage / org.admin at platform scope. ReplaceRoleGrants lets a role take those, so a role not literally named "admin" can hold the floor. A name comparison would let it be assigned with an expiry and silently lapse out, which is the exact failure the guard exists to prevent.

- `var roleID int64`: A platform role that is NOT named "admin" but grants a floor permission.

### `TestReplaceRoleGrantsCannotCreateALapsingFloor`

TestReplaceRoleGrantsCannotCreateALapsingFloor pins the same guard from the OTHER direction.

Assign refuses to give an expiry to a role that already holds the floor. That closes one order and leaves its mirror open: assign a harmless custom role WITH an expiry first, then grant it a floor permission. Both writes are individually legal, and the result is the state Assign exists to prevent — a floor holder whose only assignment silently lapses.

- `var roleID int64`: A platform role carrying nothing interesting yet.
- `if _, err := store.Assign(c, rbac.AssignInput{`: Legal today: the role holds no floor permission, so an expiry is fine.
- `var permID int64`: Now make it a floor holder. This is the write that must be refused.
- `var granted int`: And the refusal must have rolled the grant back, not just reported it.

### `TestRecoveryRoleGuardOwnerCannotExpire`

TestRecoveryRoleGuardOwnerCannotExpire covers the owner side of the Q16 guard, which the other tests in this file leave to the grant-based arm.

The guard's owner arm matches the floor exactly — r.name = 'owner' AND r.is_system (lockScopeOwners) — rather than by name alone, so a custom role a tenant happens to call "owner" is not swept in. That distinction is not reachable through a realistic Assign: org/team owners are refused earlier by ErrOwnerNotAssignable, and a platform-scope custom role named "owner" would need an owning org to dodge the (scope_kind, name) uniqueness of the system owner — a fixture that represents nothing real. What IS realistic, and what this asserts, is that the seeded system platform owner cannot be handed an expiry. (Holding the platform floor it also trips the grant arm; the point here is the invariant, not which arm enforces it — the is_system alignment itself is pinned by the migration/guard comments and the shared floor.)

## scope_role_grants_test.go

### `TestScopeRoleGrantsAndSnapshot`

TestScopeRoleGrantsAndSnapshot pins the entity-attached grant semantics ported from core: a grant binds a role to a scope and every member of the scope inherits it via the permission snapshot; platform grants apply to everyone; the snapshot also carries the new-user platform Member baseline.

- `snap, _, err := store.PermissionSnapshot(c, strconv.FormatInt(alice.ID, 10))`: New-user baseline: every principal is born a platform Member.
- `if err := store.SyncTeamOwner(c, 77, bob.ID, 0); err != nil {`: Team roster: alice on team 77 as manager; bob not on the team.
- `adminRoleID, err := store.systemRoleID(c, "team", "admin")`: Attach the team admin role to team 77: every member inherits it.
- `scopeID := int64(77)`: Attaching a SYSTEM role to a scope is refused since Phase 2 (see TestRoleModelIsFrozen). Resolving and detaching rows that predate the freeze must still work until Phase 7 drops the table — which is what this test covers — so the grant is seeded directly.
- `if !snap.Permissions["team:77"]["team.admin"] {`: team.admin, not team.members.remove: this migration deletes the latter as unenforced, and openTestStore runs the real migrations — so asserting a deleted string here fails for anyone with TOKEVO_AUTH_TEST_DB_DSN set.
- `outsider := mustUser(t, store, "srg-outsider", "srg-outsider@example.com")`: A non-member does not inherit a scoped grant.
- `orgRoleID, err := store.systemRoleID(c, "org", "admin")`: Role/scope mismatch is rejected.
- `if err := store.DetachScopeRole(c, grantPublicID); err != nil {`: Detach removes the inherited permissions.

### `TestSweepExpiredGrantsOwnerFloor`

TestSweepExpiredGrantsOwnerFloor pins the sweep's R8 guard: an expired assignment is hygiene-deleted unless it is the scope's last owner, in which case it is kept (inert) and reported so operators transfer ownership instead of losing the owner of record silently.

- `` if _, err := store.db.ExecContext(c, ` ``: Expire both team assignments behind the store's back.
- `seedOwnerAssignmentDirect(t, store, erin.ID, "team", teamID)`: A second live owner releases the floor: the expired row sweeps away. Owner is no longer directly assignable, but a second live owner is the state that lets the expired row sweep, so seed it directly.

## service_account_key_test.go

### `TestServiceAccountKeyOwnership`

TestServiceAccountKeyOwnership pins the key-ownership model P1 introduces: exactly one owner, team keys are machine credentials, and the container is fixed at creation.

Before this, api_keys.user_id was NOT NULL and there was no principal in the request path that was not a person — so "an organization can hold a key" was simply false, and no schema on api_keys alone made it true.

- `if err := insertKey("h_none", nil, nil, nil); err == nil ||`: Neither owner: authenticates as nobody.
- `if err := insertKey("h_both", owner.ID, svcID, nil); err == nil ||`: Both owners: two answers to "whose spend is this?".
- `if err := insertKey("h_human_team", owner.ID, nil, 20); err == nil ||`: A shared bearer secret cannot identify who holds it, so per-member policy, budget, usage and revocation-on-removal are impossible. Human traffic uses a personal key.
- `` _, err := store.db.ExecContext(c, `UPDATE api_keys SET team_id = 21 WHERE hash = 'h_team_ok'`) ``: A movable key makes every historical usage row ambiguous, which defeats the point of capturing the container at all.
- `if _, err := store.db.ExecContext(c,`: The trigger must be surgical: revocation and last-used tracking are ordinary writes and must not trip it.
- `if _, err := store.db.ExecContext(c,`: Freezing the key side alone is not enough, and the gap is not reachable by any trigger on api_keys: moving the ACCOUNT touches no key row, so nothing on api_keys fires. UPDATE service_accounts SET team_id = 21 would leave every key that account owns still recording team 20, and usage attribution reads the key's container — the same desynchronisation the key-side freeze exists to prevent, entered through the other table.
- `if _, err := store.db.ExecContext(c,`: Surgical, like the key trigger: renaming an account is an ordinary write and must not trip it.
- `var orgSvcID int64`: plpgsql substitutes NULL as the empty string, so an org-level account (team_id NULL) promoted to team-scoped used to abort with "its keys already record team ," — which reads as a truncation bug rather than a refusal, in the one message an operator sees.

### `TestServiceAccountKeyTeamMatchesOwner`

TestServiceAccountKeyTeamMatchesOwner pins the pairing a review caught: the single-owner CHECK only requires service_account_id to be set, so a key owned by a team-20 service account could claim team 21 — and the immutability trigger would then freeze that mismatch in, making an incoherent container authoritative once usage attribution reads it.

## service_account_names_test.go

### `TestServicePrincipalNamesIncludesInactiveAndRetainsIdentity`

- `if row.OrganizationID != uint(901+index%2) || row.Deleted != (index == 1) {`: Core checks a budget's target agent against these two fields.

## sso_test.go

### `TestSSOConnectionStore`

- `acme.Domains, acme.Enforced, acme.PublicID = []string{"acme.test"}, true, "sso_ignored_on_update"`: Update in place: same row, new domain set, enforcement on.
- `other := &sso.Connection{PublicID: "sso_other", OrganizationID: 8, Alias: sso.AliasFor(8), Protocol: sso.Pr...`: One domain, one connection.
- `if err := sso.CheckLogin(ctx, store, "alice@acme.test", ""); !errors.Is(err, sso.ErrRequired) {`: The policy check against the real store.
- `if err := store.RemoveSSODomain(ctx, 7, "acme.test"); err != nil {`: Removing the last domain disables the connection.
- `if any, err := store.AnySSOProvenance(ctx); err != nil || !any {`: The alias keeps every domain it ever covered, after removal and deletion.
- `if err := store.RecordSSOAliasDomains(ctx, sso.AliasFor(99), []string{"pending.test", "pending.test"}); err...`: History can be recorded ahead of any connection, and only grows.

## store_apikey_binding_test.go

### `seedOrgWithPublicID`

seedOrgWithPublicID inserts an organization mirror row with an EXPLICIT public_id and returns its numeric id.

The sibling seedOrg (store_is_org_member_test.go) derives public_id from the name, which is fine for membership tests but not here: the public_id IS the billing subject, so these tests need to state it verbatim and assert on that exact string.

### `seedOwnerView`

seedOwnerView writes the two rows PP-3's read-back requires beyond the organizations mirror: the owner's ACTIVE OWNER MEMBERSHIP and the org/owner RBAC assignment. Core writes both from the same outbox event in production.

Activation refuses without them, which is the point — a mirror row alone does not mean "the auth view is complete", and blessing it would hand the user a usable key for an org they cannot act in.

- `` if _, err := store.db.ExecContext(ctx, ` ``: principal_id is TEXT in rbac_assignments, so the numeric user id is formatted in Go rather than cast in SQL — the driver has no encode plan from int64 to a text column.

### `seedBoundKey`

seedBoundKey inserts a key already bound to org/subject, bypassing the service so the DB-level guards are tested rather than the application ones.

- `insertBypassingBindingGuard(t, store, insert)`: An unbound fixture is a PRE-MIGRATION row by definition — the PB-4 guard refuses to create one otherwise.

### `TestOrgDeleteIsRefusedUntilKeysAreRevoked`

TestOrgDeleteIsRefusedUntilKeysAreRevoked is the Q8 acceptance test, and the order of the assertions IS the contract: the database refuses the delete while a bound key exists, the explicit revocation path clears the block, and only then does the delete succeed.

The pre-A2b behaviour it replaces was silent: ON DELETE SET NULL let the delete through and quietly un-bound the keys, turning a paying org's credentials into free-tier ones (PB-3) with no audit record. So the test also asserts what must NOT happen — that no key is left un-bound-but-alive.

- `` if _, err := store.db.ExecContext(ctx, `DELETE FROM organizations WHERE id = $1`, orgID); err == nil { ``: 1. The FK refuses the delete. This is the whole point of RESTRICT: a referential action cannot be forgotten, whereas an application-level "revoke first" step can.
- `key, ok, err := store.FindAPIKeyByID(ctx, keyID)`: The key must still be bound after the refused delete — the failure mode being fixed is precisely a key that survives with organization_id NULL.
- `if live, err := store.CountLiveAPIKeysForOrganization(ctx, orgID); err != nil || live != 1 {`: 2. Count reports the blocker so a caller can explain it instead of surfacing a raw constraint violation.
- `revoked, err := store.RevokeAPIKeysForOrganization(ctx, orgID)`: 3. The explicit revocation path clears it.
- `if again, err := store.RevokeAPIKeysForOrganization(ctx, orgID); err != nil || again != 0 {`: Idempotent: a redelivered call revokes nothing and reports 0, which is what lets core poll it as a gate.
- `revokedKey, _, err := store.FindAPIKeyByID(ctx, keyID)`: The revoked key keeps its binding for audit (PB-2) — revocation is not un-binding.
- `var perKey int`: 4. The audit trail NAMES the key, one row per credential. An aggregate "revoked: 1" cannot answer which keys an org deletion killed, and correlating by revoked_at afterwards is inference rather than audit — an owner revoking their own key in the same second is indistinguishable. The summary row is kept as well, so both must exist.
- `` if _, err := store.db.ExecContext(ctx, `DELETE FROM api_keys WHERE id::text = $1`, keyID); err != nil { ``: 5. Now the delete is legal. A revoked key still references the org, so this also proves the revocation path — not the FK — is what unblocks it, i.e. the row is deleted by cascading through the revoked keys.

### `TestAPIKeyBindingIsImmutable`

TestAPIKeyBindingIsImmutable drives the migration's trigger, which is the enforcement PB-2 asks for. Application discipline is not enough here: a backfill migration or a repair script is exactly the actor that re-points a binding, and the consequences are un-attributable spend plus a cost-shifting escalation (bind to a funded org, spend, rebind).

- `if _, err := store.db.ExecContext(ctx,`: Re-point to another org: refused.
- `if _, err := store.db.ExecContext(ctx,`: Un-bind: refused. This is the Q8 hazard again, now blocked even if some future referential action tried to reintroduce it.
- `if _, err := store.db.ExecContext(ctx,`: Re-point the subject: refused.
- `if _, err := store.db.ExecContext(ctx,`: Writing the SAME values is a no-op and must be allowed: an idempotent repair or a redelivered activation must not fail.
- `if _, ok, err := store.SetAPIKeyDisabled(ctx, keyID, true); err != nil || !ok {`: Unrelated columns still update — the trigger's WHEN clause must not make the whole row read-only. disable/enable and last_used_at run through here on the hot path.
- `unboundID := seedBoundKey(t, store, uid, 0, "", "sk_test_unbound_bind")`: An UNBOUND key may acquire a binding exactly once (NULL -> value), which is what keeps the migration window and the provisioning activation legal.
- `if _, ok, err := store.BindAPIKey(ctx, unboundID, orgA, "org_0000000000000a01"); ok || err != nil {`: A second bind finds no unbound row — the conditional UPDATE is what makes two racing binds resolve to one winner rather than last-write-wins.

### `TestUnboundKeyCannotBeCreated`

TestUnboundKeyCannotBeCreated is PB-4 at the database layer, and it is the assertion that makes PB-1a's "closed set" true rather than aspirational.

Before the guard, runtime classification never consulted the cutover watermark, so ANY insert with no subject and no intent produced a key that read as grandfathered — a permanent free-tier credential. The concrete path was a rolling deploy, where an old auth pod keeps running its old INSERT after the new columns exist. Metrics could observe that; only a constraint can prevent it.

- `intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))`: A key with an intent is fine (pending_org), and so is one with a subject (bound). The guard closes the unbound case only.

### `activateIntent`

activateIntent walks an intent all the way to ACTIVE, seeding the owner view PP-3 requires. Returns the activated intent.

### `insertUnboundKeyReferencing`

insertUnboundKeyReferencing attempts the raw INSERT the PB-4 guard governs, WITHOUT disabling the guard. Returns the error so callers can assert it.

### `TestUnboundKeyRequiresItsOwnLiveIntent`

TestUnboundKeyRequiresItsOwnLiveIntent closes the hole that "some non-null intent" left open. Requiring only non-nullness let a key be inserted against somebody else's intent, or against an ACTIVE or terminal one, with both binding columns null — an unbound key no activation would ever bind, i.e. exactly the permanent free-tier credential PB-4 exists to prevent.

- `if err := insertUnboundKeyReferencing(store, owner, intent.ID, "sk_test_own_live"); err != nil {`: A live intent belonging to the key's own owner is the one accepted case.
- `if err := insertUnboundKeyReferencing(store, stranger, intent.ID, "sk_test_foreign"); err == nil {`: Somebody ELSE'S live intent is refused: activation binds the intent's keys, so this would bind a stranger's key to the owner's personal org.
- `if err := insertUnboundKeyReferencing(store, owner, "00000000-0000-0000-0000-000000000000", "sk_test_ghost"...`: A non-existent intent is refused with our message rather than a raw FK violation.
- `activated := activateIntent(t, store, intent, orgID, "org_0000000000003a01")`: Once the intent is ACTIVE it is no longer a valid target: activation has already bound the keys it could see, so a later unbound key attached to it is never revisited.

### `insertBoundKeyReferencing`

insertBoundKeyReferencing attempts the shape that is now forbidden outright: a key carrying BOTH a provisioning intent and a binding.

### `TestBoundKeyWithIntentIsRefused`

TestBoundKeyWithIntentIsRefused closes the last route past activation's post-binding verification.

The guard used to return early on ANY non-null billing_subject_id and never look at the intent, so a key carrying an intent PLUS an arbitrary payer could be inserted into an intent's key set at any moment — including after activation had finished verifying that every key in that set carries the activated org and subject. Activation cannot check a row that does not exist yet, so the verification was not a closure over the set; it was a snapshot.

The combination has no legitimate producer (resolveBinding yields either a subject or an intent, never both; provisioning keys are bound by activation's UPDATE), so the shape is rejected rather than validated — there is no ordering in which a late insert can smuggle a second payer through.

- `if err := insertBoundKeyReferencing(store, uid, other, "org_0000000000009b01", intent.ID, "sk_test_bi_live"...`: While the intent is LIVE: refused, even though every other constraint would be satisfied.
- `if err := insertBoundKeyReferencing(store, uid, orgID, "org_0000000000009a01", intent.ID, "sk_test_bi_same"...`: Even with the intent's OWN org/subject — the shape is what is rejected, so there is no read-time agreement check to get wrong.
- `` if _, err := store.db.ExecContext(ctx, ` ``: And organization_id alone, with no subject, is refused too (it would otherwise be a half-binding smuggled in beside an intent).
- `activated := activateIntent(t, store, intent, orgID, "org_0000000000009a01")`: AFTER activation, the same insert is still refused — this is the case the post-binding verification could not see.
- `var wrong int`: The intent's key set is unchanged: nothing with a foreign payer got in.

### `TestBoundKeyWithIntentRefusedDuringActivation`

TestBoundKeyWithIntentRefusedDuringActivation forces the interleaving the snapshot problem depended on: the insert is attempted WHILE activation holds the intent locked, i.e. after activation has verified its key set.

The shape rejection fires before the intent is ever consulted, so this insert does not even block — which is the strongest possible outcome, and worth asserting explicitly rather than leaving as an inference.

- `tx, err := store.db.BeginTx(ctx, nil)`: Hold the intent locked as an activation mid-verification would.
- `case <-time.After(2 * time.Second):`: Refused without waiting on the lock: the shape is rejected before the intent is read at all.

### `TestCreateActivateRaceIsSerialized`

TestCreateActivateRaceIsSerialized is the race the FOR SHARE lock exists for, and it is the reason the ownership/state check alone was not enough.

The sequence with no misuse at all: key creation resolves a LIVE intent, activation commits in between, and the insert then lands referencing a now-ACTIVE intent. The FK, the pair CHECK and a lock-free state check all pass, and activation has already bound the keys it could see — so the key is unbound forever.

The test pins the interleaving deterministically: activation is held open in one transaction (holding the intent's row lock), the insert is attempted from another connection and must BLOCK, then activation commits and the insert must wake and be REFUSED.

- `tx, err := store.db.BeginTx(ctx, nil)`: Hold the intent row locked as an in-flight activation would.
- `select {`: The insert must be BLOCKED on the intent's row lock, not racing past it.

### `TestNullToNonNullIntentAttachIsRefused`

TestNullToNonNullIntentAttachIsRefused: the intent link is insert-only in BOTH directions. Permitting NULL -> non-NULL contradicted the claim and was exploitable — a key already bound to org A could be attached to another user's intent for org B, unseen by the insert guard (this is an UPDATE) and skipped by activation (its binding columns are not null).

- `legacyID := seedBoundKey(t, store, uid, 0, "", "sk_test_attach_legacy")`: And a legacy unbound key cannot be attached either.

### `TestActivationCatchesWrongPayerKey`

TestActivationCatchesWrongPayerKey covers the post-binding invariant in its strong form. Counting "rows still lacking a subject" passed a key already bound to a DIFFERENT payer; asserting that every live key carries EXACTLY the activated org and subject catches it, whatever route it took.

- `if _, err := store.CreateAPIKey(ctx, apikey.Key{`: One correctly-pending key...
- `insertBypassingBindingGuard(t, store, func() error {`: ...and one that is in the intent's key set carrying the WRONG payer.

  This shape is now rejected at insert (intent + binding together), the intent link is insert-only, and the binding is immutable — so it is unreachable through every supported path AND through the raw INSERT. It is fabricated with the guard suspended precisely because the point of the post-binding check is that activation does not have to TRUST those other guards: it asserts its own end state.
- `reread, _, rerr := store.FindProvisioningIntent(ctx, current.ID)`: The whole activation must have rolled back.

### `TestRevivalRacesConcurrentProgression`

TestRevivalRacesConcurrentProgression: two callers reviving the same org-bearing intent must converge, and the loser must NOT clobber the winner's state.

The bug this pins: the non-live predicate used to sit in an uncorrelated scalar subquery, already evaluated by the time the waiter acquired the lock. The outer UPDATE then re-checked only the id, so the loser dragged a freshly-REQUESTED intent back to REQUESTED and reset its deadline — or worse, pulled back one a concurrent driver had already advanced.

- `current := intent`: Give it an org, then fail it retryably, so it is a revival candidate.
- `tx, err := store.db.BeginTx(ctx, nil)`: The interleaving is FORCED rather than hoped for. Two bare goroutines almost always serialize so that the second one's findLive() succeeds and never reaches the revive UPDATE at all — the test then passes with or without the CAS and proves nothing. (Verified: it passed 5/5 runs against the broken query.)

  So: hold the intent row locked, advance it to ACTIVE inside that transaction, let the revival block on the lock, then commit. The revival wakes to find a state it must not touch.
- `select {`: It must be BLOCKED on the row lock, not racing past it.
- `final, _, err := store.FindProvisioningIntent(ctx, intent.ID)`: THE ASSERTION. The concurrently-progressed intent must be untouched: the loser re-checked the state after acquiring the lock and matched no row. Without the outer predicate it would have dragged this ACTIVE intent back to REQUESTED and reset its deadline.
- `if r.intent.ID != intent.ID {`: NO RIVAL INTENT. After the CAS miss the caller re-reads instead of inserting, so the user still has exactly ONE intent and it is the org-bearing one. Previously the miss fell straight through to the INSERT: the rival could never acquire an org (the durable anchor forbids it), but a PENDING KEY was minted against it, and that key waits on an intent nobody will ever drive — 503 until the reaper revokes it, for a user whose personal org already exists.
- `if r.intent.OrganizationID != orgID || r.intent.BillingSubjectID != "org_0000000000007a01" {`: The ACTIVE intent is returned so the caller BINDS to its org rather than parking a key: it carries the resolved org and subject.

### `TestConcurrentRevivalsBumpStateVersionOnce`

TestConcurrentRevivalsBumpStateVersionOnce is the IDEMPOTENCY oracle for the revival CAS: when two revivals race for the SAME org-bearing intent, exactly ONE revival write may be durably applied, and the losing caller must converge on it rather than re-applying it.

It is deliberately a different race from TestRevivalRacesConcurrentProgression above, and the difference is what the winner does. There the winner advances the intent to ACTIVE — a state whose loss is visible in `state` alone. Here the winner performs the REVIVAL ITSELF, so the loser wakes to find a row already in exactly the state it was going to write. That is the interleaving an uncorrelated subquery cannot see: the outer `WHERE id = <constant>` still matches a row that is already REQUESTED, so the loser re-applies the same write — bumping state_version a SECOND time and overwriting the winner's deadline_at with its own (last-writer-wins). Nothing about `state` looks wrong afterwards, which is why the oracle here has to be the version counter and the deadline rather than the state.

state_version is not cosmetic: it is the CAS token every TransitionProvisioningIntent carries (ExpectedVersion), so a spurious bump invalidates the version a concurrent driver is holding and turns its next legal transition into a version conflict.

SCOPE, stated precisely so the test is not read as more than it is. The winner is a held transaction executing the revival's effect by hand, not a second call through EnsureLiveProvisioningIntent. That is sufficient for what is under test — once the loser reaches its revive statement the database sees exactly the two-reviver conditions (the old committed terminal version visible to the loser's snapshot; the new REQUESTED version and its row lock uncommitted) — but it exercises only the LOSING call's SQL path.

- `current := intent`: Give it an org, then fail it retryably: an org-bearing terminal intent is precisely the revival candidate PP-6's operator retry lands on.
- `winnerDeadline := time.Now().UTC().Add(3 * time.Hour).Truncate(time.Microsecond)`: The two deadlines are hours apart so a last-writer-wins overwrite cannot be mistaken for clock skew. Truncated to microseconds because that is timestamptz's resolution — an untruncated nanosecond value would not round-trip and the comparison would fail for the wrong reason.
- `tx, err := store.db.BeginTx(ctx, nil)`: The interleaving is FORCED, for the reason spelled out in the test above: two bare goroutines serialize so that the second one's findLive() succeeds and it never reaches the revive UPDATE at all. So the WINNER is a held transaction performing the revival's exact effect, and the loser is the real code path racing into it.
- `defer func() { _ = tx.Rollback() }()`: Unconditional, because several assertions below can t.Fatal while this transaction still holds the intent's row lock — including inside waitUntilBlockedBy. Rollback after a successful Commit returns sql.ErrTxDone and is a no-op, so this is safe on the happy path too.
- `loserCtx, cancelLoser := context.WithCancel(ctx)`: The loser's context is cancellable so a timed-out assertion below cannot leave a query running against the shared schema after the test returns.
- `waitUntilBlockedBy(t, store, winnerPID)`: POSITIVE SYNCHRONIZATION, not a sleep. "It did not finish in 300ms" would also be true of a goroutine that has not been scheduled yet, or one still waiting on a pool connection — and such a caller, resumed AFTER the commit, finds the row already live in findLiveProvisioningIntent and returns without ever reaching the revive statement. Every assertion below would then pass against the broken query too: a false green.

  So the test waits until Postgres itself reports a backend BLOCKED BY THIS TRANSACTION's backend, which can only be the loser waiting on the intent's row lock inside the revive statement. Reaching that state is the precondition the rest of the test asserts on, so failing to reach it is a test failure, not a pass.
- `if final.StateVersion != baseline+1 {`: THE ORACLE. Exactly one transition happened.
- `if skew := absDuration(final.DeadlineAt.UTC().Sub(winnerDeadline)); skew > time.Millisecond {`: ...and it was the WINNER's, not the loser's. This is the half that a state-only assertion cannot see, since both writers write REQUESTED.
- `if r.intent.ID != intent.ID {`: The loser CONVERGES on the winner's row rather than creating a rival, and reports what the winner actually left behind — a caller acting on a stale view here would fail its own next transition (or bind against the wrong deadline).

### `waitUntilBlockedBy`

waitUntilBlockedBy blocks until Postgres reports at least one backend waiting on a lock held by blockerPID, and FAILS the test if that never happens.

This is the difference between a concurrency test and a concurrency-shaped sleep. `pg_blocking_pids` is the server's own answer to "who is stuck behind whom", so a green here means the racing statement really did reach the row lock — not that a goroutine merely had not been scheduled yet. A caller that never blocks would sail past the lock, find the row already live after the commit, and satisfy every downstream assertion without ever executing the statement under test.

### `TestActiveIntentBindsInsteadOfParkingAKey`

TestActiveIntentBindsInsteadOfParkingAKey is change 2 seen from the service layer: when the user's personal org is already provisioned, a mint must bind to it rather than create a rival intent and park a doomed key on it.

This is reachable whenever the membership is briefly invisible to resolveBinding — outbox lag on the membership row, or a stale active-org fall-through — which is precisely when the old code minted a key that could only ever 503.

- `again, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))`: Asking again must return the SAME, already-ACTIVE intent — not a rival.

### `TestActivationRequiresOwnerMembershipAndGrant`

TestActivationRequiresOwnerMembershipAndGrant is the other half of PP-3's read-back. A mirror row alone does not mean "the auth view is complete": the membership and the org/owner RBAC grant are separate rows written by the same outbox event, and activating without them hands the user a usable key for an org they cannot act in.

### `boundMintKey`

boundMintKey is the row the ACTIVE-intent shortcut asks the store to insert: bound at insert and carrying NO intent link, since a key holding both is a shape the schema refuses outright.

### `TestBoundMintVerifiesOwnerViewInItsInsertTransaction`

TestBoundMintVerifiesOwnerViewInItsInsertTransaction is change 1: the bind-instead-of-park shortcut re-proves PP-3's four facts and writes the key in ONE transaction, because activation proved them ONCE and "once" is not "still".

Between activation and a later mint the org can be archived, the owner's membership removed, or their owner grant revoked. The binding written by that mint is IMMUTABLE (PB-2), so a key created against a stale fact can never be repaired — the user ends up owning a permanently unusable credential bound to an org they no longer belong to.

Each refusal therefore asserts TWO things: the error, and that NO key row survives it. A refusal that still left a row would be the same defect wearing a 503.

- `refused := func(t *testing.T, uid, orgID int64, subject, raw string, want error) {`: The activation above binds the intent's own keys, so every count below is of keys minted by THIS path only.
- `uid, orgID := newActivated(t, "downgrade", "org_000000000000cc01")`: Still a member, no longer the OWNER. The personal org's payer relationship is an ownership one, so this must fail too.
- `uid, orgID := newActivated(t, "diverged", "org_000000000000cf01")`: Never retryable: this is the BS-3 corruption, distinct from an incomplete view.

### `waitForBlockedAPIKeyInsert`

waitForBlockedAPIKeyInsert blocks until another backend is WAITING for a relation lock on api_keys.

That wait is the observable "the mint has finished its owner-view read-back and is now inside its INSERT" — it cannot be anywhere else, because the read-back touches no api_keys row and nothing else in the test does either. Polling pg_locks rather than sleeping is what makes the interleaving below FORCED instead of hoped for: without this the invalidating statement could win the org row lock first, and the test would then be asserting the opposite ordering while still passing.

### `waitForBlockedStatement`

waitForBlockedStatement blocks until some other backend is WAITING on a lock while running a statement containing `fragment`.

This is what turns "it did not finish within 300ms" into an assertion. A non-result proves nothing on its own: it is equally consistent with the statement being blocked (what the test claims) and with the goroutine not having reached that statement yet, or being slow, or the pool handing it a fresh connection. Reading the WAITING state out of pg_stat_activity states the claim directly.

The fragment must be specific enough to name one statement — the contended one — because other backends in the same database are running their own queries.

### `TestOwnerViewCannotBeInvalidatedBetweenReadBackAndInsert`

TestOwnerViewCannotBeInvalidatedBetweenReadBackAndInsert forces both orderings.

The defect: the revalidation ran as its own statement and the INSERT followed as another. Everything the read-back proved was therefore true at some instant BEFORE the row was written, and the interval between them was wide enough for the org to be archived, the membership removed or the owner grant revoked. The binding the INSERT then wrote is immutable (PB-2), so the key it produced is permanently unusable and unrepairable — 503 for as long as its owner keeps it.

```text
ordering 1 (below): the mint verifies FIRST, and the invalidation arrives
while its INSERT is in flight. The share locks the read-back holds must make
that invalidation WAIT for the commit.
```

```text
ordering 2: the invalidation gets there first. The read-back must SEE it and
refuse, leaving no row.
```

Neither is left to chance. Ordering 1 parks the mint inside its INSERT with a table lock and waits for pg_locks to confirm it; ordering 2 holds the invalidation uncommitted so the mint provably blocks on it.

- `invalidators := []struct {`: The invalidators used for ordering 1 all touch rows api_keys has no foreign key to, so the only thing that can make them wait is the mint's FOR SHARE. (Archiving the org is the remaining fact and is used for ordering 2, where the mint never reaches its INSERT.)

  `waitingOn` is the statement fragment the blocked invalidator must be found running: naming it is what makes "it is blocked" an assertion rather than an inference from a timeout.
- `restore func() error`: restore undoes an invalidation that outlives its subtest. Only the role-definition case needs it: that row is the shared catalog row every later subtest's owner view depends on.
- `{"org/owner role definition renamed", "org_000000000000d301", "UPDATE rbac_role_definitions",`: The fact the assignment lock alone did NOT cover: what makes that row an org/owner grant is the role DEFINITION's name and scope_kind, and UpdateRole can rename it while DeleteRole removes it and lets the FK cascade take the assignment along. Neither touches the assignment row this read-back used to be the only thing locking.
- `hold, err := store.db.BeginTx(ctx, nil)`: Park the mint inside its INSERT: an EXCLUSIVE table lock blocks INSERT (ROW EXCLUSIVE) while leaving the read-back's SELECTs — which touch other tables entirely — free to run and take their share locks.
- `t.Cleanup(func() { _ = hold.Rollback() })`: Registered immediately, so a FAILING assertion still releases the table lock. Without it the mint goroutine stays blocked on it until the pool is closed, which turns a one-line failure into a two-minute hang — and hides the failure message behind the timeout.
- `invalidated := make(chan error, 1)`: THE ASSERTION. The mint has proved the four facts and is writing the row. Invalidating one of them now must not be possible until it commits — otherwise the row lands bound to a fact that stopped holding while the INSERT was in flight.

  Asserted as an OBSERVED WAIT, not as a timeout: the invalidator must be found in pg_stat_activity waiting on a lock while running its own statement. "It did not return within 300ms" would also be satisfied by a goroutine that had not started, and would pass against a mint that took no locks at all if the scheduler were slow enough.
- `if err := hold.Rollback(); err != nil {`: Release the INSERT. The mint commits against facts that were still true, and only then does the invalidation land.
- `hold, err := store.db.BeginTx(ctx, nil)`: Hold the archive uncommitted: it owns the org row's exclusive lock, so the mint's FOR SHARE must block on it rather than reading the stale pre-archive snapshot and minting against it.
- `waitForBlockedStatement(t, store, "FROM organizations")`: Observed, again: the mint must be found waiting on a lock inside the read-back's own SELECT of the organizations row.

### `TestRivalIntentIsRefusedByTheDatabaseAnchor`

TestRivalIntentIsRefusedByTheDatabaseAnchor is change 2, and it targets the window the application convergence path could not close on its own.

Two SEPARATE partial unique indexes (org-bearing, live) each hold only within their own predicate, so an ACTIVE org-bearing intent and an org-LESS live rival satisfied different predicates and could coexist. The application re-reads to avoid creating such a rival, but a concurrent progression landing between that final read and the INSERT reopened it — and a key minted against the rival waits on an intent nobody will drive.

The interleaving is FORCED: a rival INSERT is held uncommitted in one transaction so it owns the anchor's index entry, the real caller's INSERT blocks on that entry, and on commit it must get a unique violation and CONVERGE on the winner rather than creating a second row.

- `tx, err := store.db.BeginTx(ctx, nil)`: Hold an uncommitted REQUESTED intent: it occupies the anchor entry for this user without being visible to any reader.
- `t.Cleanup(func() { _ = tx.Rollback() })`: So a failing assertion releases the anchor entry instead of leaving the ensure goroutine blocked on it until the pool closes.
- `waitForBlockedStatement(t, store, "INSERT INTO org_provisioning_intents")`: It must BLOCK on the uncommitted unique index entry, proving the anchor is what serializes the two — not luck. Asserted as an OBSERVED wait on that INSERT, because a 300ms non-result is also what a goroutine still sitting in its preliminary reads looks like.
- `if r.intent.ID != rivalID {`: CONVERGENCE, not a second row: the unique violation is handled by re-reading the winner.

### `TestOrgLessLiveRivalCannotCoexistWithAnOrgBearingIntent`

TestOrgLessLiveRivalCannotCoexistWithAnOrgBearingIntent is the invariant the COMBINED anchor adds over two separate partial indexes: the pair that used to be legal is now refused outright.

- `` if _, err := store.db.ExecContext(ctx, ` ``: ACTIVE + org-bearing is in the anchor's predicate; a live org-less rival is too, so the two cannot coexist. Under two separate indexes this INSERT succeeded.
- `other := seedUser(t, store, "uuid-coexist-2", "coexist2@example.com")`: A terminal ORG-LESS intent for a different user stays legal: nothing was provisioned for them, so there is no second org to fear.

### `TestAnchorConflictsAllConvergeIdentically`

TestAnchorConflictsAllConvergeIdentically is change 2. Every statement that can take the combined anchor's unique violation must answer with the SAME convergence — live intent first, then the org-bearing/ACTIVE one — instead of each losing statement inventing its own outcome.

The gap this closes: the fresh INSERT's 23505 handler re-read only the LIVE intent. When the winner was an ACTIVE org-bearing intent — the user's personal org, already provisioned and usable — there was no live row to find, so the mint came back as a bare version conflict. The caller retried into the same wall instead of binding to the org it already had, and the CAS-miss path one statement earlier would have converged on it correctly.

- `tx, err := store.db.BeginTx(ctx, nil)`: The winner is held UNCOMMITTED, so every read the ensure performs sees nothing and it genuinely reaches its INSERT — which is the only way to exercise the anchor's unique violation rather than the read paths in front of it.
- `t.Cleanup(func() { _ = tx.Rollback() })`: So a failing assertion cannot leave the ensure goroutine blocked on the anchor entry until the pool closes.
- `waitForBlockedStatement(t, store, "INSERT INTO org_provisioning_intents")`: THE ORDERING THIS TEST DEPENDS ON, asserted rather than assumed: the ensure must be found BLOCKED inside its own INSERT, waiting on the winner's uncommitted anchor entry.

  A 300ms non-result would not do. It is equally consistent with the goroutine still being in its preliminary READS — and if the winner then commits while it is there, those reads find the ACTIVE intent and return it without the INSERT ever running. The test would pass with the 23505 handler completely broken, which is the one thing it exists to check.
- `if r.intent.State != billingcontract.ProvisioningActive ||`: Returned ACTIVE and resolved, which is what makes the caller BIND to the existing personal org instead of parking a key.
- `var intents int`: NO RIVAL, and nothing waiting on a dead intent.
- `if err := insertUnboundKeyReferencing(store, uid, winnerID, "sk_test_conv_dead"); err == nil {`: And a key cannot be parked on the winner either: it is no longer live, so the PB-4 guard refuses the shape outright. "Converged" therefore means "bind", with no route back to a doomed pending key.
- `uid := seedUser(t, store, "uuid-conv-retry-1", "convretry@example.com")`: The third statement that can hit the anchor. An org-LESS terminal intent sits OUTSIDE the anchor's predicate, so it may legally coexist with a live one (nothing was provisioned for it, so there is no second org to fear) — but PP-6's operator retry would drag it back in.
- `if !strings.Contains(err.Error(), live.ID) {`: The message names the survivor, so an operator is not left guessing which intent reserved the anchor.
- `reread, _, rerr := store.FindProvisioningIntent(ctx, terminalID)`: And the refused transition changed nothing.

### `TestBindingPairAndShapeAreEnforced`

TestBindingPairAndShapeAreEnforced covers the constraint that stops a half-populated or malformed binding from existing at all.

The whitespace case is the one that mattered most: Go trims the subject and would call " " unbound, while a naive non-empty check in the trigger saw a value and locked it forever — producing a key that reports unbound, refuses every mutation, and cannot be bound because it is already "bound".

- `` if _, err := store.db.ExecContext(ctx, ` ``: The well-formed pair is accepted.

### `TestProvisioningIntentLinkIsImmutable`

TestProvisioningIntentLinkIsImmutable: the intent link is part of the binding's provenance, not a scratch field. Activation binds BY intent id, so re-pointing it is a second route to the org switch PB-2 forbids.

### `TestOnePersonalOrgPerUserIsDurable`

TestOnePersonalOrgPerUserIsDurable is the PP-4 hole Codex found: the live-intent index alone only guarantees "one in flight now", so a FAILED intent that had already caused core to mint an org left the door open for a SECOND personal org — unrecoverable, since BS-4/BS-5 forbid retiring either public_id.

- `current := intent`: Core reports the org, then the intent fails for a retryable reason.
- `revived, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))`: The next key creation must REVIVE the org-bearing intent, not start a rival one — otherwise core mints a second personal org.
- `if !revived.DeadlineAt.After(time.Now().UTC()) {`: And the deadline was extended, or the reaper would close it again on its very next sweep — which made PP-6's retry useless for the failure mode most likely to need it.
- `var rivalID string`: The durable anchor: even a hand-crafted second intent cannot acquire an organization for the same user.

### `TestActivationVerifiesSubjectAgainstTheMirror`

TestActivationVerifiesSubjectAgainstTheMirror is PP-3's divergence check on the auth side. Without it, an authorized transition caller could activate an intent with any well-shaped payer string and that value would be stamped onto every key of the intent as an IMMUTABLE binding.

- `current := intent`: Walk to PROVISIONED_BOTH carrying a subject that does NOT match the mirror's public_id for that org.
- `reread, ok, err := store.FindProvisioningIntent(ctx, current.ID)`: The intent must NOT have advanced — the whole transaction rolled back.

### `TestValidateAPIKeyResolvesPayerIndependentlyOfScope`

TestValidateAPIKeyResolvesPayerIndependentlyOfScope is the PB-8/PB-3 pair on a real database, and it is the assertion that most easily regresses: a floating (unbound) key resolves a numeric org for RBAC and must resolve NO payer, because the alternative is silently spending whichever org its owner last switched to.

- `const floatingRaw = "sk_test_floating_payer"`: Floating legacy key: no binding at all.
- `if ident.OrganizationID != orgID {`: The RBAC scope still resolves through the owner's active org — that behaviour is unchanged and load-bearing for authorization.
- `if ident.BillingSubjectID != "" {`: The PAYER must be empty. If this ever reports the active org's public_id, an unbound key has silently become a spending credential.
- `const boundRaw = "sk_test_bound_payer"`: Bound key: payer resolves.

### `TestSessionBillingSubjectRequiresLiveMembership`

TestSessionBillingSubjectRequiresLiveMembership pins the payer rule for SESSION credentials, which the OIDC bearer path resolves through sessionBillingSubject rather than through sessionIdentityColumns.

The rule under test is admissibility, not authentication. users.active_organization_id is a plain FK with no membership invariant: it survives the org being archived AND it survives the caller's membership being removed. Resolving the payer from that column alone (which the OIDC path did before this test existed, via organizationPublicID) let a FORMER member keep charging an organization indefinitely — they selected it while a member, lost access, and every later delegation token still named that org as payer. PB-5 was satisfied and admissibility was not.

Each case below is one way the membership or the org can stop being admissible while active_organization_id keeps pointing at it. Every one must answer empty (unbound ⇒ free-models-only, PB-3), never the public_id.

- `if _, err := store.db.ExecContext(ctx,`: Soft-delete the membership, leaving active_organization_id pointing at the org. This is the former-member case.
- `t.Run("the HMAC projection agrees", func(t *testing.T) {`: The HMAC session path must agree with the OIDC one. sessionIdentityColumns encodes the same rule inline, so this asserts the two projections cannot drift apart without a test failing.

### `TestPendingProvisioningKeyIsRefusedDistinctly`

TestPendingProvisioningKeyIsRefusedDistinctly is contract PP-2 end to end: a key waiting on provisioning is LIVE (not revoked, not disabled, not expired) so it passes every credential predicate, and it must still be refused — with an answer that says "not yet" rather than "invalid".

- `again, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(15*time.Minute))`: PP-4: a second call converges on the SAME intent. Two personal orgs for one user is unrecoverable — BS-4/BS-5 forbid retiring either public_id.
- `if created.ProvisioningState != string(billingcontract.ProvisioningRequested) {`: The provisioning state is resolved through a CORRELATED SUBQUERY in the shared api_keys projection, which has to work in three different syntactic positions — INSERT ... RETURNING, a plain SELECT, and a list query. Asserting all three matters because BindingState() would report "pending_org" even if the subquery silently returned nothing (an unknown state is not usable-for-inference either), so a broken projection would pass every other assertion in this file.
- `if _, ok, err := store.ValidateAPIKey(ctx, raw); ok || !errors.Is(err, apikey.ErrOrgProvisioningPending) {`: REQUESTED -> 503-class refusal, distinct from a bad credential.
- `if used := lastUsedAt(t, store, created.ID); used != nil {`: A refused attempt must not stamp last_used_at, exactly as for a disabled key — a credential that was refused was not used.

### `TestDisabledPendingKeyStillBindsAndRevokes`

TestProvisioningActivationBindsKeysAtomically walks the happy path of the state machine and asserts the side effect that makes it meaningful: at ACTIVE, the keys waiting on the intent acquire their binding. TestDisabledPendingKeyStillBindsAndRevokes pins the seam where the two review lines meet.

One line made an UNBOUND key disableable (only the re-enable is gated), and `pending_org` keys are unbound — so a key awaiting provisioning can now be switched off by its owner, which was previously refused. The other line owns what happens to that key when the intent finishes. Nothing had asserted that the two agree.

They do, and the reason is structural rather than lucky: activation's binding UPDATE filters on `revoked_at IS NULL` and the two binding columns being NULL and never looks at disabled_at; the immutability trigger's WHEN clause fires only when a binding or intent column changes, so a disable write does not trip it; and the post-binding verification counts by binding columns alone. A disabled pending key is therefore bound like any other, and a closed intent revokes it like any other. Asserting it means neither line can quietly change that without the other noticing.

### `TestProvisioningActivationBindsKeysAtomically`

- `bound, _, err := store.FindAPIKeyByID(ctx, created.ID)`: The key is now bound, and usable.
- `stale := orgprovisioning.Merge(current, orgprovisioning.Transition{State: billingcontract.ProvisioningActiv...`: The version conditional makes a redelivered command a no-op rather than a second application: replaying the activation at the STALE version matches no row.

### `TestProvisioningFailureRevokesKeys`

TestProvisioningFailureRevokesKeys covers the two closing paths PP-5/PP-7a require, because they differ and the difference is easy to get wrong: BLOCKED revokes through the state's own effect, while the deadline sweep revokes on the way to FAILED (which is NOT a revoking state, so that PP-6's operator retry stays possible).

- `current := intent`: REQUESTED -> PROVISIONED_CORE -> PROVISIONED_BOTH -> BLOCKED
- `var audited int`: The revocation is audited PER KEY, and the reason carries the intent's own failure reason so an investigation can tell a BLOCKED subject apart from a timeout sweep without joining back to the intent.
- `t.Run("a retryable failure keeps the key", func(t *testing.T) {`: A retryable failure must NOT revoke: PP-6 lets an operator return the intent to REQUESTED, and the key has to survive that. This is the other half of the reason-sensitive rule, and getting it wrong destroys keys a retry was about to revive.
- `intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(-time.Minute))`: A deadline in the past: the reaper must pick it up on the next sweep.
- `uid2 := seedUser(t, store, "uuid-timeout-2", "timeout2@example.com")`: ATOMICITY. The revocation must happen inside the state transition, not in a follow-up statement. A crash between two statements would commit FAILED with the keys still live, and because the intent is no longer live the next sweep never re-examines it — leaving a key that answers 403 forever while reporting status "active".

  Asserted by driving the transition DIRECTLY (no sweep wrapper): if the revoke lived in ExpireProvisioningIntents, this would not revoke.
- `if _, ok, err := store.ValidateAPIKey(ctx, raw); ok || err == nil {`: The refusal is now terminal rather than retryable.
- `if again, err := store.ExpireProvisioningIntents(ctx, time.Now().UTC(), 0); err != nil {`: A second sweep is a no-op: the intent is no longer live.

### `TestUnboundAPIKeyCountsSplitLegacyFromPostCutover`

TestUnboundAPIKeyCountsSplitLegacyFromPostCutover pins the two-counter shape of the migration-window check. One combined counter could not tell a benign rolling-deploy artefact (post-cutover, transient) from a closed population that is failing to shrink (legacy, PB-4) — it would go up for a harmless reason and stay up for a serious one.

- `legacyID := seedBoundKey(t, store, uid, 0, "", "sk_test_legacy_count")`: A key created "before" the cutover is grandfathered. Backdating the row is the only way to simulate it: in a real database these are the rows that already existed when the migration ran.
- `seedBoundKey(t, store, uid, 0, "", "sk_test_post_cutover_count")`: A key created after the cutover with no binding is the bug/deploy-window case.
- `intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(15*time.Minute))`: A pending_org key is NOT counted in either bucket: PB-12 keeps it distinct from legacy_unbound, and counting it would make the migration backlog look like it was growing every time somebody created a first key.

### `TestRevokeOrganizationKeysCoversAgentKeys`

An agent's key has no user; revoking an organization's keys must cover it.

### `TestAPIKeyIdentityCarriesEmailVerification`

The admin allowlist reads the verified flag, so a key's identity carries it.

## store_apikey_class_test.go

### `seedClassedAPIKey`

seedClassedAPIKey inserts a live key with an explicit class and returns its id. It goes through raw SQL (not CreateAPIKey) so the test also proves the column's DEFAULT/CHECK behave as the migration intends.

- `insertBypassingBindingGuard(t, store, func() error {`: These fixtures carry no binding, which the schema's PB-4 guard forbids for any new key — so they are inserted as pre-migration rows. The class/disable behaviour under test is orthogonal to the binding.

### `TestAPIKeyKindDefaultsToInferenceAndRejectsUnknown`

TestAPIKeyKindDefaultsToInferenceAndRejectsUnknown drives migration the schema's column contract against a real Postgres: the DEFAULT backfills pre-existing rows as inference, and the CHECK closes the value set.

- `id := seedClassedAPIKey(t, store, uid, "sk_test_kind_default", "")`: No kind supplied -> DEFAULT 'inference'.
- `mgmtID := seedClassedAPIKey(t, store, uid, "sk_test_kind_mgmt", string(apikey.KindManagement))`: Explicit management class round-trips.
- `` _, err = store.db.ExecContext(ctx, ` ``: The CHECK constraint refuses anything else, so an unvalidated write path can never invent a third class.

### `TestValidateAPIKeySurfacesClassAndRefusesDisabled`

TestValidateAPIKeySurfacesClassAndRefusesDisabled is the fail-closed acceptance test for reversible disable:

- a live key resolves and reports its class;
- a disabled key is refused with exactly the revoked/expired shape;
- a refused attempt does NOT move last_used_at;
- re-enabling restores resolution (reversible);
- revoking is terminal — SetAPIKeyDisabled cannot bring it back.

- `if after := lastUsedAt(t, store, id); after == nil || !after.Equal(*usedBefore) {`: The refused attempt must leave the usage trail untouched — otherwise a disabled key would look "in use" to any per-key accounting built on it.
- `again, ok, err := store.SetAPIKeyDisabled(ctx, id, true)`: Idempotent: the original instant survives a repeat disable.

### `TestSetAPIKeyDisabledMissingKey`

TestSetAPIKeyDisabledMissingKey: an unknown id is reported as "no live row" so the HTTP layer can 404 rather than silently succeeding.

## store_disabled_test.go

### `seedUser`

seedUser provisions a live user and returns its numeric id.

### `seedAPIKey`

seedAPIKey inserts a live (non-revoked, unexpired) API key for a user and returns the raw secret that ValidateAPIKey expects. seedAPIKey inserts an unbound key. The user-suspension gates under test are orthogonal to the org binding, so these fixtures stay pre-migration rows rather than acquiring an organization they do not need — which also keeps this suite exercising the grandfathered population's credential path.

### `hmacBearer`

hmacBearer mints an HS256 token whose numeric subject drives the findUserForToken lookup (the delegation/HMAC identity path).

### `TestUserDisabledGatesAllCredentialPaths`

TestUserDisabledGatesAllCredentialPaths is the core of the deactivation feature: suspending a user in tokevo_auth must reject BOTH their API keys and their live bearer sessions, and re-activating must restore both. It drives the real SQL gates (ValidateAPIKey, findUserForToken via IdentityFromBearer) against a real Postgres, then confirms the lifecycle is reversible and side-effect-free for other users.

- `otherID := seedUser(t, store, "uuid-active-1", "active@example.com")`: A second, always-active user proves the gate is per-user, not global.
- `if id, ok, err := store.ValidateAPIKey(ctx, rawKey); !ok || err != nil || id.ID != strconv.FormatInt(uid, 1...`: while active: every path resolves
- `if id, ok, err := store.ValidateAPIKey(ctx, rawKey); ok || !errors.Is(err, ErrIdentityNotFound) {`: API key is now rejected (mirrors deleted_at: no row -> ErrIdentityNotFound).
- `if id, ok, err := store.IdentityFromBearer(ctx, bearer); ok || !errors.Is(err, ErrInvalidCredential) {`: Live bearer session is rejected on the next request (findUserForToken filters disabled_at -> HMAC path maps the empty row to ErrInvalidCredential).
- `if disabled, err := store.userDisabledByID(ctx, uid); err != nil || !disabled {`: The predicate the OIDC bearer path consults.
- `got, err := store.DisabledUserIDs(ctx, []int64{uid, otherID})`: The People-list badge source reports exactly the suspended id.
- `if _, ok, err := store.ValidateAPIKey(ctx, otherRawKey); !ok || err != nil {`: The other user is untouched by the suspension.
- `found, err = store.SetUserDisabled(ctx, uid, false)`: re-activate: everything works again (reversible)

### `TestSetUserDisabledIdempotentAndPreservesInstant`

TestSetUserDisabledIdempotentAndPreservesInstant: repeated deactivate is a no-op that keeps the original suspend timestamp (COALESCE), and re-activate clears it. Guards against a double-click resetting the audit trail.

### `TestSetUserDisabledNotFound`

TestSetUserDisabledNotFound: a missing or soft-deleted user yields found=false so the HTTP layer can 404 instead of silently no-op'ing.

## store_is_org_member_test.go

### `seedOrg`

seedOrg inserts an organization and returns its id. archived controls the archived_at column so tests can exercise IsOrgMember's archived-org exclusion.

### `seedMembership`

seedMembership inserts a membership row with the given status.

### `TestIsOrgMember`

TestIsOrgMember pins the predicate that authorizes pinning a new API key to an explicitly-requested org: only an ACTIVE, non-deleted membership in a non-archived org counts. Everything else (no row, inactive/soft-deleted membership, archived org, non-positive ids) must return false so a caller can never mint a key scoped to an org they don't actively belong to.

- `inactiveUser := mustUser(t, store, "inactive", "inactive@example.com")`: An inactive membership must not count, even in an active org.

## store_org_lifecycle_test.go

These tests need a real Postgres (TOKEVO_AUTH_TEST_DB_DSN) because what is under test IS the SQL: the conditional predicates that make each write idempotent and that keep a tombstone terminal. A fake store would prove nothing about them.

### `seedLifecycleOrg`

seedLifecycleOrg wraps seedOrg with two defenses this file needs and the borrowed helper does not provide: a per-run unique name, so re-running the suite against a persistent database cannot collide on public_id; and a sequence bump first, because the org-sync mirror path (org_sync.go) inserts organizations with explicit ids from core without advancing the serial sequence, so a serial insert after those tests would collide on the pkey. Returns the id and the public_id it seeded.

### `TestSetOrganizationMirrorArchivedIsIdempotentAndReversible`

- `later := at.Add(time.Hour)`: A replay must not re-stamp with a later timestamp: the first fact's moment is the one that becomes durable.

### `TestReversibleTransitionsRefuseATombstonedMirror`

TestReversibleTransitionsRefuseATombstonedMirror pins BS-11c on the SQL itself: DELETED is terminal, so a redelivered org.unarchived cannot make a tombstoned org switchable again. At-least-once delivery makes that redelivery a certainty rather than a risk.

### `TestTombstoneOrganizationMirrorStampsBothColumnsAndIsIdempotent`

- `if archived == nil || !archived.UTC().Equal(at) {`: archived_at matters as much as deleted_at: SetActiveOrganization and IsOrgMember gate on archived_at ONLY, so a row tombstoned without it would still be switchable and still bindable by a new key.
- `var exists bool`: The row survives: BS-7 wants a permanent tombstone, and a revoked key's binding must stay resolvable for audit.

### `TestTerminalizeRevokesRatherThanUnbinds`

TestTerminalizeRevokesRatherThanUnbinds is the Q8 hazard in test form: clearing organization_id (the old ON DELETE SET NULL behaviour) would silently turn a paying org's keys into free-tier unbound ones. The binding must survive; only the credential dies.

It also pins that the revocation and the tombstone are ONE transaction, which is what closes the window where a key bound between two separate statements stayed live on an org already recorded as terminal.

- `archived, deleted := mirrorTimes(t, store, orgID)`: The same transaction must have stamped the tombstone — a revocation without it would leave the org bindable by a NEW key.
- `out, err = store.TerminalizeOrganizationMirror(ctx(), orgID, "", time.Now().UTC())`: Idempotent: a replay revokes nothing and re-stamps nothing.

### `TestTerminalizeRefusesASubjectMismatch`

TestTerminalizeRefusesASubjectMismatch: the numeric org id and the canonical subject in one fact name DIFFERENT organizations. Nothing may be tombstoned or revoked on either reading — this is the corruption BS-3 exists to prevent.

- `out, err := store.TerminalizeOrganizationMirror(ctx(), orgID, "org_ffffffffffffffff", time.Now().UTC())`: seedOrg writes public_id = "org_" + name, so any other value mismatches.

### `TestArchiveRefusesASubjectMismatch`

TestArchiveRefusesASubjectMismatch is the same guard on the reversible path.

### `TestLifecycleWritesAcceptAMatchingSubject`

TestLifecycleWritesAcceptAMatchingSubject: the mismatch guard must not refuse the normal path. seedOrg sets public_id to "org_" + the name it was given.

### `TestRecordOrgLifecycleFactIsDurable`

TestRecordOrgLifecycleFactIsDurable: the audit row is the "nothing is silently dropped" guarantee, and it must exist even for the merge alias auth cannot resolve.

- `for _, want := range []string{"org_00000000000000a7", "org_00000000000000a8", "subject_version", "usr_42"} {`: The merge ALIAS lives only in this row — auth has no alias table — so both sides and the actor must be present or the direction is lost.

### `TestLateUpsertKeepsADeletedOrganizationDeleted`

Facts are not ordered: an upsert can arrive after the deletion. It must not make the deleted organization selectable again.

## store_upsert_user_test.go

### `TestUpsertUserRebindOnIssuerSwitch`

TestUpsertUserRebindOnIssuerSwitch pins the verified-email rebind: when an identity arrives from a NEW issuer (Keycloak realm switch, invited-account re-provisioning) and exactly one live user carries that verified email under a different issuer, the existing row is re-keyed instead of duplicated — memberships, RBAC and API keys hang off users.id and survive.

- `again, err := store.UpsertUser(ctx, identity.ExternalIdentity{`: Subsequent logins from the new realm take the fast path.

### `TestUpsertUserNoRebindUnverifiedEmail`

TestUpsertUserNoRebindUnverifiedEmail: an unverified email must never claim an existing account — that would let anyone who can self-register an arbitrary email at the IdP take over the matching user.

### `TestUpsertUserNoRebindAmbiguousEmail`

TestUpsertUserNoRebindAmbiguousEmail: with 2+ live rows sharing the email there is no safe winner; the login must get a fresh row rather than guess.

### `TestUpsertUserNoRebindWithinSameIssuer`

TestUpsertUserNoRebindWithinSameIssuer: inside one realm the subject IS the identity. A second subject reusing an email there must not steal the first subject's row.

### `TestUpsertUserNoRebindSoftDeleted`

TestUpsertUserNoRebindSoftDeleted: a soft-deleted account stays deleted; a new login with its email starts fresh instead of resurrecting the row.

### `TestIdentityFromBearerRejectsUnknownSubject`

TestIdentityFromBearerRejectsUnknownSubject pins the fix for the invite- flow principal runaway: a structurally valid HS256 token whose subject has no users row must be rejected, not answered with a fabricated claims-only identity (which let the gateway mint delegations for nonexistent users and core self-heal placeholder principals on every request).

### `TestIdentityFromBearerResolvesExistingUser`

TestIdentityFromBearerResolvesExistingUser guards the happy path the fallback removal must not break: an HS256 token whose numeric sub is a live users.id still resolves.

### `TestUpsertUserRebindOnlyFromListedIssuers`

TestUpsertUserRebindOnlyFromListedIssuers: a verified email re-keys an account only away from an issuer on the allowlist (exact or prefix\*). An account under any other issuer keeps its identity, and the new sign-in is a new account.

## testdb_test.go

### `openTestStore`

openTestStore provisions a throwaway schema on the Postgres referenced by TOKEVO_AUTH_TEST_DB_DSN, runs the real auth migrations into it, and returns a Store bound to it. The schema is dropped on cleanup, so parallel packages and repeated runs never collide. Tests calling this are skipped when the env var is unset — plain `go test ./...` needs no infrastructure.

Local example:

```text
TOKEVO_AUTH_TEST_DB_DSN=postgres://tokevo_user:pass@localhost:5432/tokevo_db?sslmode=disable
```

### `insertBypassingBindingGuard`

insertBypassingBindingGuard fabricates an api_keys row that the PB-4 insert guard forbids — a pre-migration unbound row, or a shape (intent + binding together) that has no legitimate producer at all.

It has to suspend trg_auth_api_key_requires_binding to do it, and that is the point rather than an inconvenience. The schema closes these shapes at the database layer, so they CANNOT be created by any normal path — including a test. Anything that wants one is either simulating history or constructing a state to prove a later guard catches, and this helper is the single place that says so out loud.

The trigger is re-enabled on the way out even if the insert fails, so one fixture cannot silently disarm the guard for the rest of a test.

## token_security_test.go

### `TestIssuedSessionsCarryTheConfiguredAudience`

With an audience configured, the sessions auth issues must carry it.

## transfer_membership_test.go

Ownership transfer and per-organization disable. Needs a real Postgres (TOKEVO_AUTH_TEST_DB_DSN).

### `TestTeamTransferKeepsTheOrganizationForDisable`

Item 1: a team ownership transfer keeps the team's organization on both replacement grants, so the disable owner floor still protects the new owner and a disabled former owner resolves no team permission. Also covers a legacy incumbent grant without the id (taken from another grant on the team).

- `if err := s.SyncMembershipState(ctx(), f.orgID, f.member, true); !errors.Is(err, ErrMembershipLastTeamOwner) {`: Floor: the new owner is the team's only healthy owner.
- `teamScope := scopeKey("team", team)`: The former owner (now team admin) disabled: no team permission left.
- `legacyOwner := mustUser(t, s, "acme-legacy", "legacy@example.com").ID`: Legacy incumbent grant without organization_id.
- `if err := s.TransferOwnership(ctx(), "team", legacyTeam, legacyOwner, f.owner, f.owner); !errors.Is(err, rb...`: Without core's organization id the team's organization is unknown: refused, nothing written.
- `if err := s.TransferOwnershipInOrg(ctx(), "team", legacyTeam, f.orgID, legacyOwner, f.owner, f.owner); err ...`: Core's id (the path core takes) is written on both grants.

### `TestOrgTransferToADisabledMemberIsRefused`

Item 2: an org ownership transfer to a member disabled in that org is refused and changes nothing; to an enabled member it still works.

### `TestOrgTransferFromADisabledOwnerKeepsThemDisabled`

Item 2: the transfer never writes 'active' over a disabled membership. An incumbent owner disabled in the org (another healthy owner exists) hands ownership over; their membership is demoted to admin and stays disabled.

### `TestOrgTransferWaitsForAConcurrentDisableOfTheRecipient`

Item 2, concurrency: a disable of the recipient that has written but not committed when the transfer starts. The transfer waits on the recipient's membership row and, once the disable commits, sees it and refuses. Without the membership lock the transfer read the old enabled row, made the member owner and wrote status 'active' back over the disable.

## user_directory_platform_roles_test.go

### `TestPlatformRoleHoldersAndSummaries`

The People list's Platform role filter and column read DIRECT, UNEXPIRED platform-scope assignments. An expired grant must not count, or the "Platform staff" filter would list someone whose standing has lapsed.

- `alice := mk("alice-pr")`: UpsertUser grants the platform/member baseline to each new user.

### `TestPlatformRoleHoldersWithANonNumericServicePrincipal`

A service principal's id is TEXT and non-numeric. Holding a platform role must not break the holders read (the join must compare u.id::text = a.principal_id, never cast principal_id to bigint), and the principal is not a user, so it is never reported.

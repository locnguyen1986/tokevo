# tokevo-services/services/core/internal/domain/people/organization: tests

## features_test.go

### `TestFeatureEnabled_MissingKeyMeansEnabled`

- `org := &Organization{}`: A missing key resolves to the key's default: on for the surfaces, off for the member-usage opt-in (TestMemberUsageTransparencyDefaultsOff).

### `TestLegacyFeatureAliasesReadAndWriteAsTheCurrentKey`

- `org := &Organization{EnabledFeatures: map[string]bool{FeatureInsights: true, FeatureInsightsPromptSummaries...`: A row migrated by the schema holds only the current key; the old name reads through to it and is answered beside it, so a launcher built before the rename still sees the prompt-summaries decision.
- `merged, err := MergeFeatures(context.Background(), map[string]bool{}, map[string]bool{"pulse": true})`: A write under the old name lands on the current key.
- `if _, err := MergeFeatures(context.Background(), map[string]bool{}, map[string]bool{"pulse": true, FeatureI...`: Both names with different values is refused, not resolved by map order.

### `TestResolvedFeatures_FillsAllKnownKeys`

- `if len(resolved) != len(KnownFeatures())+len(LegacyFeatureAliases) {`: Every known key, plus each legacy alias beside its current key.

### `TestCreateOrganization_Templates`

- `if !store.orgs[full.ID].FeatureEnabled(FeatureMemberUsageTransparency) {`: A full workspace starts with member usage transparency ON, like every other key. An organization that wants it restricted stores an explicit false through PATCH /features.
- `if len(persisted.EnabledFeatures) != len(KnownFeatures()) {`: All keys are written explicitly so default-true semantics can't silently re-enable a feature later.

### `TestUpdateOrganizationFeatures`

- `resolved, err = svc.UpdateOrganizationFeatures(context.Background(), 7, map[string]bool{FeatureMemberUsageT...`: Partial merge keeps the earlier write.

### `TestMemberUsageTransparencyDefaultsOn`

TestMemberUsageTransparencyDefaultsOn: a missing key, a nil map and a nil organization all resolve member usage transparency to ON, like every other key — and an explicit false is honoured, which is how an organization that wants the usage surface admin-only gets it.

- `org.EnabledFeatures = map[string]bool{FeatureMemberUsageTransparency: false}`: The opt-OUT is the half that carries the privacy decision now: an organization that stored false keeps it, and this default must not reach past it.

## lifecycle_emission_test.go

### `recordedFact`

recordedFact is one lifecycle emission.

### `factEmitter`

factEmitter records what the service emitted, and can fail on demand.

### `txUnitOfWork`

txUnitOfWork models the real transaction boundary: it runs fn and, when fn returns an error, invokes the registered rollback so the test can assert that the store write did NOT survive.

Modelling the rollback rather than just propagating the error is the point. "Emission failed and the call returned an error" is not the property that matters; "emission failed and the org change did not happen" is.

### `TestLifecycleEmission_AccompaniesEveryOrgWrite`

TestLifecycleEmission_AccompaniesEveryOrgWrite covers the four facts core can currently produce, and the actor attribution on each.

- `if emitter.facts[0].Actor != "user_42" {`: A0 BS-16 lists actor / created_by as minimum payload fields, so an unattributed lifecycle change is one billing cannot audit.

### `TestLifecycleEmission_UnattributedIsVisibleNotBlank`

TestLifecycleEmission_UnattributedIsVisibleNotBlank. An untagged context is a real state — a migration, a background repair, a system bootstrap — and recording it as "" would make it indistinguishable from a field nobody populated.

### `TestLifecycleEmission_FailureRollsBackTheOrgWrite`

TestLifecycleEmission_FailureRollsBackTheOrgWrite is the reason the emission is inside the transaction at all.

Best-effort emission would leave core holding an org state billing will never learn, with no journal to recover it from — a permanent, silent divergence. A failed rename is visible, retryable, and costs one error message.

- `working := &factEmitter{}`: A first org, created while emission works, so there is something to rename.
- `before := store.orgs[org.ID].Name`: Now emission fails. The unit of work restores the pre-call name, modelling the rollback a real transaction performs.

### `TestSetBillingLifecycle_RefusesAnEmitterWithoutATransaction`

TestSetBillingLifecycle_RefusesAnEmitterWithoutATransaction. An emitter with no transaction boundary would append lifecycle facts that can commit independently of their cause — the exact failure the outbox pattern exists to prevent — so installing half the pair installs neither.

### `TestLifecycleEmission_IsOptional`

TestLifecycleEmission_IsOptional keeps every environment that has not installed the billing outbox working unchanged.

## member_admin_test.go

fakeStore / fakeSync additions for the People-settings methods

the membership unit of work

### `uOwner`

Roster used by the matrix: 1 is the owner, 2 and 3 admins, 4 a billing admin, 5 and 6 members.

### `runAction`

- `if m := store.members[mkey(orgID, target)]; m != nil {`: Enable acts on a disabled member: put the target in that state.

### `outcome`

outcome is what the rule says: ok, 400 owner row, or a 403 code.

### `TestAuthorizeMemberMutationMatrix`

TestAuthorizeMemberMutationMatrix walks callers (owner, admin, billing admin, member) × targets (owner, admin, billing admin, member) × every action, against the member-administration decisions matrix.

- `case target == "admin" || a == actRoleToAdmin:`: caller is an admin from here on

### `TestAdminCannotPromoteToAdmin`

- `if _, err := svc.ChangeMemberRoleAs(context.Background(), org, uAdmin, uMember2, RoleBillingAdmin); err != ...`: An admin may set member / billing admin.

### `TestImpersonatedOwnerMayChangeAnAdmin`

A platform operator impersonating the owner carries the owner's user id; they act as the owner, so the owner-only branch admits them.

### `TestDisabledAdminCannotAct`

A disabled admin is no admin: their own rows stay, but they cannot act.

### `TestDisableEnableMirrorsTheStateOnce`

- `if _, err := svc.DisableMemberAs(ctx, org, uOwner, uMember); err != nil {`: Idempotent: a second disable changes nothing and emits nothing.
- `if got := store.members[mkey(org, uMember)]; got == nil || got.Role != RoleMember {`: Role and roster row are kept.

### `fakeUOW`

fakeUOW runs fn as one "transaction" over the fake store: on error every roster row is restored, as a database rollback would.

### `TestPeopleActionsRecordAndAwaitTheirOwnFact`

Each action records exactly its fact and awaits THAT fact; a refused or idempotent action records and awaits nothing. A state fact carries no role.

- `if fmt.Sprint(ms.awaited) != "[1 1 2 3 4]" {`: The idempotent repeat records nothing and awaits the disable's fact (1) again, so its answer is auth's.

### `TestPeopleActionsLeaveNoRosterChangeWhenTheFactCannotBeRecorded`

Item 3: the roster write and its fact are one unit. An outbox insert that fails leaves no roster change, for every action, with no compensation write.

### `TestPeopleActionsReportPendingWhenAuthDoesNotAcknowledge`

D1: not acknowledged within the bound -> committed, reported pending.

### `TestRefusedDisableIsUndoneAndReportsTheCode`

Item 4: auth refuses the disable (last_team_owner) -> core undoes its own write and returns the code; nothing else is undone.

### `TestUndoMemberDisableMatchesOnlyItsOwnInstant`

The undo matches its own instant only: a newer disable by someone else is kept.

### `TestPeopleActionsAuthorizeOnTheLockedRows`

D1: authorization uses the values LockMemberMutation returned, and every action takes that lock.

- `store.members[mkey(org, uMember)].Role = RoleAdmin`: The locked row says the target is an admin now: an admin caller is refused.

### `TestPeopleActionsRefuseANonMember`

Every People action needs an existing membership; joining is by invitation.

## organization_admin_test.go

### `fakeStore`

fakeStore is an in-memory organization.Store for the platform-admin ops.

### `fakeStore.usersByDomain`

- `usersByDomain     []UserEmail`: returned by ListUsersByEmailDomains (backfill)

### `fakeStore.slugLookupErr`

slugLookupErr forces GetOrganizationBySlug to fail, so a test can prove the personal-org path does not mint a second org when it cannot tell whether one already exists.

### `fakeStore.memberUpsertErr`

memberUpsertErr forces the owner grant to fail.

### `fakeStore.locks`

locks counts LockMemberMutation calls; afterLock runs right after one.

### `fakeStore.afterSetArchived`

afterSetArchived runs once, immediately after SetOrganizationArchived, so a test can simulate a concurrent request winning the race between the write and the service's re-read.

### `fakeStore.getByIDErr`

getByIDErr makes the next GetOrganizationByID fail once, so a test can interrupt the service exactly at the re-read after a committed write.

### `fakeStore.GetDefaultOrganization`

- `return nil, platformerrors.NewError(context.Background(),`: Mirror the real repository: a missing default org is a platformerrors NOT_FOUND, which AutoEnrollIfAllowed treats as "nothing to enrol into" rather than a failure. A plain fmt.Errorf here would not exercise that.

### `fakeStore.CreateOrganization`

CreateOrganization enforces the UNIQUE slug constraint the real organizations table has. The personal-org handshake uses that constraint as its idempotency key, so a fake without it would let a test pass while production minted two orgs for one intent.

### `fakeStore.SetOrganizationArchived`

- `if f.afterSetArchived != nil {`: afterSetArchived lets a test interleave a concurrent mutation between the write and the service's re-read — the window setArchived leaves open by holding no transaction and taking no row lock.

### `fakeStore.ListAutoJoinDomains`

The fake models AllowedEmailDomains as the org's verified auto-join domains; unverifiedDomains lists names it treats as never verified.

### `fakeStore.UpsertOrganizationMember`

- `if prev := f.members[mkey(m.OrganizationID, m.UserID)]; prev != nil {`: Like the real ON CONFLICT, an upsert changes the role only: a disabled member stays disabled.

### `fakeSync.roles`

- `roles    []string`: RBAC role names reported via MirrorOrgRole, in order

### `fakeSync.disabled`

disabled records MirrorOrgMemberDisabled states, in order; failNext makes the next mirror call fail.

### `fakeSync.roleErr`

roleErr fails every MirrorOrgRole while set.

### `fakeSync.MirrorOrgRole`

fakeSync also implements RBACMirror: with auth as the single RBAC writer, membership facts travel through the mirror port (outbox adapter in prod).

### `emailDomainAllowed`

emailDomainAllowed is the fake store's copy of the exact-domain match the repository does in SQL.

### `TestAddOrganizationAdmin`

- `if _, err := svc.AddOrganizationAdmin(context.Background(), 7, "ghost@example.com", 0); err == nil {`: Unknown email -> not found.
- `if sync.roles[0] != "owner" {`: First admin of an empty org becomes the RBAC owner (owner-floor bootstrap).
- `store.userByEmail["bach@example.com"] = 43`: Second admin (org now has a member) gets the plain admin role.

### `wakingSync`

wakingSync is an OrgSync that also accepts the deliver-now hint, as the live outbox adapter does.

### `TestListOrganizationsForUser`

- `if orgs[0].Role != RoleAdmin {`: organization_members.role is constrained to admin/manager/member — the RBAC "owner" distinction for the org creator lives only in auth's mirror (sync.roles), not in this column. See upsertMemberForOrg's doc comment.

### `TestMemberManagementForOrg`

TestMemberManagementForOrg pins the org-scoped member methods that back the Organization Admin surface: an explicit orgID targets that org, and orgID==0 falls back to the default org.

- `if after, _ := svc.ListMembersForOrg(context.Background(), 0); len(after) != 1 {`: Default org membership is untouched by the org-7 removal.

### `TestAllowedEmailDomainsForOrg`

TestAllowedEmailDomainsForOrg pins the org-scoped allow-list read/write that backs the Organization Admin settings page, plus domain normalization.

- `got, err := svc.UpdateAllowedEmailDomainsForOrg(context.Background(), 7, []string{" Foo.COM ", "foo.com", "...`: Normalize: lowercase, trim, drop blanks, de-duplicate.
- `store.unverifiedDomains = map[string]bool{"squatted.com": true}`: A domain the org has not verified cannot be switched on here.
- `if _, err := svc.UpdateAllowedEmailDomainsForOrg(context.Background(), 7, []string{"a@b.com"}); err == nil {`: Reject malformed domains (containing '@' or whitespace).

### `TestBackfillMembersForOrg`

TestBackfillMembersForOrg pins the org-scoped domain backfill: users whose email matches the org's allow-list are enrolled into THAT org, idempotently.

- `if n, err := svc.BackfillMembersForOrg(context.Background(), 0); err != nil || n != 0 {`: Default org has no allow-list -> nothing to backfill.
- `if n2, _ := svc.BackfillMembersForOrg(context.Background(), 7); n2 != 0 {`: Idempotent: existing members are skipped on a re-run.

### `TestBackfillLeavesNoRowAuthWasNotToldAbout`

A membership auth was never told about would stay unknown to it: the next run skips rows that exist. So a failed enqueue ends the backfill and leaves none.

### `fakeTransferrer`

fakeTransferrer records ownership transfers routed to auth's atomic transfer-ownership endpoint.

### `TestCreateOrganizationWithOwnerEmailRecordsOwner`

- `if len(sync.roles) != 1 || sync.roles[0] != "owner" {`: The RBAC grant must be `owner`, not `admin` — the membership row carries admin (the roster CHECK), RBAC carries the owner distinction.

### `TestCreateOrganizationWithUnknownOwnerArchivesTheOrg`

An owner email that matches no account must not leave a live, ownerless org behind — under the hard-wall nobody could administer it.

### `TestAddOrganizationAdminRecordsFirstOwner`

The first admin added to an empty org becomes its owner (the owner floor), and owner_id must follow that grant.

- `if _, err := svc.AddOrganizationAdmin(context.Background(), org.ID, "second@example.com", 0); err != nil {`: A second admin is just an admin — ownership does not move.

### `TestSetOrganizationOwnerTransfersThroughAuth`

Transfer must go through auth's atomic endpoint, never a demote/promote pair on the membership outbox — the owner floor rejects the first ordering and the second can strand the org with two owners.

### `TestSetOrganizationOwnerRefusesADisabledMember`

A member disabled in the organization cannot receive its ownership. Refused before anything is written or sent to auth; once re-enabled the same transfer goes through.

### `TestSetOrganizationOwnerDoesNotPreGrantOwnerBeforeTransfer`

The incoming owner must NOT be mirrored as "owner" before the transfer runs. The membership mirror is replace-at-scope per principal, so an early owner grant installs a SECOND owner; auth's transfer then refuses the hand-over ("from_user is not the current owner") and core is left pointing at the incumbent while auth has already moved. Found against a live stack.

- `if got := sync.roles[rolesBefore:]; len(got) != 0 {`: Nothing at all may be mirrored: the mirror is an async replace-at-scope that lands after the synchronous transfer and would overwrite the owner grant the transfer just made.

### `TestSetOrganizationOwnerLeavesNoSplitStateOnTransferFailure`

A failed hand-over must leave BOTH stores on the incumbent: the target holds only admin, so nothing has to be undone.

- `if _, ok := store.members[mkey(org.ID, 2)]; ok {`: The roster row created for the failed hand-over is rolled back, so core never shows a member auth has no grant for.

### `TestSetOrganizationOwnerOnOrphanedOrgIssuesNoTransfer`

Recovering an ORPHANED org (owner account deleted → owner_id NULL) is a plain promotion: there is no incumbent to demote, so no transfer is issued.

### `TestSetOrganizationOwnerKeepsAnExistingRoleWhenAuthRefuses`

An existing member whose re-enable is still pending in auth (core's row enabled, auth's membership still disabled) is named owner; auth refuses (member_disabled). Their roster role is left as it was: the promotion is written only after auth accepts.

- `svc.SetOwnershipTransferrer(&fakeTransferrer{})`: Auth accepts: the existing member is promoted (roster admin) and owns.

### `TestIsOrgMemberTreatsADisabledMembershipAsAbsent`

A member disabled in the organization is not an organization member for the team ownership check.

### `TestSetOrganizationOwnerKeepsOwnerIDOnTransferFailure`

A failed transfer must not leave core claiming an owner auth never granted.

### `TestSetOrganizationOwnerAttributesTheActingOperator`

The RBAC grant must be attributed to the operator performing the transfer, not to the incoming owner — otherwise the audit trail reads as the new owner promoting themselves, and the whole point of routing platform actions through an audited path is knowing who acted.

### `TestUpsertMemberForOrgIDRefusesToChangeTheOwnersRole`

The owner's roster row is not editable through the org-scoped member endpoints. Demoting or removing it would leave core's owner_id and the RBAC owner grant pointing at someone the roster calls a member, and auth's owner floor would refuse the RBAC half — so the two stores would drift. The frontend hides the control; this is what makes that non-negotiable.

- `if _, err := svc.UpsertMemberForOrgID(context.Background(), org.ID, 6, RoleMember); err != nil {`: A non-owner member is still editable.

### `failingOwnerWriteStore`

failingOwnerWriteStore fails the owner_id write once, after the auth-side transfer has already succeeded — the window where the two stores can split.

### `TestSetOrganizationOwnerRollsBackTheTransferWhenTheLocalWriteFails`

Auth's transfer is atomic but core's owner_id write is a separate statement. If it fails afterwards, auth has the new owner while core still names the old one — and impersonate-owner and the platform UI both read owner_id, so they would enter as someone auth no longer considers the owner. The transfer has to be put back.

### `TestAddOrganizationAdminRefusesSelfAppointment`

The platform-scoped appointment endpoints exist so an organization with no admin can be given one — appointing somebody ELSE hands the org to a person who can then be impersonated on the record. Appointing YOURSELF converts platform standing straight into org standing with no impersonation and no owner in the audit row, which is the wall's most obvious bypass.

- `store.userByEmail["colleague@example.com"] = 901`: Appointing somebody else is exactly what the endpoint is for.

### `TestSetOrganizationOwnerWithoutTransferPortNeverLeavesTheOrgOwnerless`

Without a transfer port the promotion and the demotion are two writes. The order matters: demoting first meant a failed owner_id write left the organization with NO live owner in either store — the incumbent had already stepped down and the successor was never recorded. Recording first leaves two owners on failure, which re-running the endpoint fixes; no owner is what the owner floor exists to prevent.

- `base.userByEmail["old@example.com"] = 1`: Deliberately NO ownership transferrer.
- `for _, role := range sync.roles[rolesBefore:] {`: The incumbent must NOT have been demoted, so the org still has an owner.

### `TestAutoEnrollIfAllowed_NoDefaultOrgIsNotAnError`

Nothing in the codebase ever sets is_default — it is read in two places and written in none, and no migration seeds a row — so a fresh install has no default organization, and a multi-org install has no reason to want one.

Auto-enrollment used to propagate that as an error, which travelled out of userbootstrap.Materialize to POST /v1/me/bootstrap. The OIDC callback awaits that call and treats 404 as fatal (not in its retryable set), so every login on a fresh deployment died with "Post-login setup failed (404)" and retrying never helped. Verified against a live stack before the fix.

- `store := newFakeStore()`: no organizations at all -> no default

### `TestAutoEnrollIfAllowed_StillEnrollsWhenADefaultOrgExists`

The single-org path must keep working: with a default org whose domain matches, the user is still enrolled.

### `TestAutoEnrollIfAllowed_NonMatchingDomainDoesNotEnroll`

A domain that does not match must not enrol.

### `TestAddOrganizationAdminDoesNotPromoteWhenAnOwnerIsRecorded`

TestAddOrganizationAdminDoesNotPromoteWhenAnOwnerIsRecorded: the roster read lists live users only, so an organization whose recorded owner is a soft-deleted account presents an EMPTY roster here. That must not turn the next appointed admin into a second owner — organizations.owner_id says the scope has one, and replacing it is SetOrganizationOwner's job.

## organization_lifecycle_test.go

### `lifecycleEvent`

lifecycleEvent is one emitted fact, recorded in order.

### `lifecycleEvent.from`

- `from  string`: billing subject of the (only, or absorbed) org

### `lifecycleEvent.into`

- `into  string`: merge survivor, empty otherwise

### `TestArchiveEmitsTheArchivedLifecycleFact`

TestArchiveEmitsTheArchivedLifecycleFact is the core of Q5: archiving an org must produce an EXPLICIT org.archived fact, not only the org.upsert snapshot whose archived_at a consumer would have to diff to notice.

- `if sync.orgs != 1 {`: The snapshot still goes out: auth's switcher reads the mirror row, and dropping the upsert to "replace" it with the fact would break it.

### `TestNoOpArchiveEmitsNothing`

TestNoOpArchiveEmitsNothing: archiving an already-archived org changes nothing, so it must not emit a fresh fact.

A no-op emission would carry a NEW version and a NEW occurred_at, which a consumer records as a second, later transition that never happened — and under BS-11a the higher version makes it un-ignorable.

### `TestNoOpUnarchiveEmitsNothing`

TestNoOpUnarchiveEmitsNothing is the same guard on the reverse direction.

### `TestEmittedFactFollowsTheReReadStateNotTheArgument`

TestEmittedFactFollowsTheReReadStateNotTheArgument: setArchived holds no transaction and takes no row lock, so a concurrent request can flip the row between the UPDATE and the re-read. The fact must describe what is ACTUALLY true, not what this call intended — otherwise a lost race publishes a transition that did not happen.

- `store.afterSetArchived = func() {`: Simulate the interleaving: this call asks to archive, but by the time the row is re-read a concurrent unarchive has already won.
- `if len(lifecycle.events) != 0 {`: The row ended up NOT archived, and it started NOT archived, so no transition occurred and nothing may be emitted.

### `TestArchiveRefusalEmitsNothing`

TestArchiveRefusalEmitsNothing: the default org cannot be archived, and a refused transition must not emit a fact. BS-11 wants refusals recorded, not converted into events.

### `TestLifecycleEmissionFailureFailsTheOperation`

TestLifecycleEmissionFailureFailsTheOperation: the fact and the state change must not diverge. In production both are outbox rows in the caller's transaction, so an enqueue error has to surface rather than leave the row archived with no fact emitted.

### `TestArchiveWithoutLifecycleWiringStillWorks`

TestArchiveWithoutLifecycleWiringStillWorks: the port is optional (tests, single-store setups), and an unwired emitter must not break archival.

### `TestRecordOrganizationDeletedEmitsTheTerminalFact`

TestRecordOrganizationDeletedEmitsTheTerminalFact exercises the seam a future org-deletion flow must call. It emits and does not delete — core has no org-deletion path, and the seam exists so that when one lands the fact cannot be forgotten.

### `TestRecordOrganizationMergedNamesBothSides`

TestRecordOrganizationMergedNamesBothSides: the direction is not inferable, so both subjects travel and the loser is `from` (BS-9).

## personal_org_lifecycle_test.go

### `TestEnsurePersonalOrganizationEmitsPersonalLifecycleFact`

TestEnsurePersonalOrganizationEmitsPersonalLifecycleFact pins the call organization_admin.go promised and never made: the personal-org entry point emits org.created with is_personal=true, through the same outbox path as the admin entry point, in the same transaction as the row.

- `if _, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0); err != nil {`: The RESUME path re-asserts the snapshot and the grant, but the fact is emitted once — a second org.created for the same subject would be a duplicate lifecycle event billing has to dedupe.

### `TestEnsurePersonalOrganizationRollsBackRowWhenFactFails`

TestEnsurePersonalOrganizationRollsBackRowWhenFactFails: a lifecycle fact that cannot be appended must take the org row with it (A0 BS-16), otherwise a personal org exists that billing will never provision a wallet for, and the intent can never reach ACTIVE.

### `TestIsPersonalOrgReadsColumnFirst`

TestIsPersonalOrgReadsColumnFirst: the column decides; the slug shape is belt-and-braces and a user-named "Personal" org must not pass.

### `TestHealedPersonalOrgEmitsUnarchived`

The heal has to reverse the archive for billing as well: billing refuses paid use for a subject whose last fact is org.archived.

## personal_org_ownership_test.go

### `TestPersonalOrgSlugRequiresExactlyTheUUIDsHexDigits`

TestPersonalOrgSlugRequiresExactlyTheUUIDsHexDigits pins the slug the mint can emit to the shape IsPersonalOrgSlug and the schema backfill recognise.

intentIDShape is a character-set check over 32–40 characters, so on its own it admits an id that strips to 40 hex digits (dash-free, 40 long) or to 28 (32 long with the UUID's four dashes). Either would have produced a `personal-…` slug that personalSlugShape rejects — an org the mint calls personal and the marker does not.

- `strings.Repeat("a", 40),`: 40 hex, no dashes: passes the set check, too long
- `"0f1e2d3c-4b5a-4968-8778-6655443322f",`: 32 chars incl. dashes: only 28 hex
- `dashless := strings.ReplaceAll(testIntentID, "-", "")`: The UUID with and without its dashes are the same id and the same slug.

### `TestAPlainMemberOfAnotherUsersPersonalOrgIsNotMadeItsOwner`

TestAPlainMemberOfAnotherUsersPersonalOrgIsNotMadeItsOwner: the PP-4 owner lookup (layer 3) used to fall back to ANY personal org the user was a member of when they owned none, and step 3 reconciled onto it — granting the user RBAC OWNER and rewriting owner_id to them. A user invited as a plain member into somebody else's personal org therefore had their own first-key intent silently transfer ownership of their host's org to them.

The oracle: user 42 gets a personal org of their OWN, and user 7's org keeps its owner and 42's plain membership.

- `store.members[mkey(host.ID, 42)] = &Member{OrganizationID: host.ID, UserID: 42, Role: RoleMember}`: User 42 was invited into user 7's personal org as an ordinary member.

### `TestKnownOrgIDMustNotAdoptAPersonalOrgTheUserIsMerelyAMemberOf`

TestKnownOrgIDMustNotAdoptAPersonalOrgTheUserIsMerelyAMemberOf is the knownOrgID face of the same hole. assertNamedOrgBelongsToThisHandshake asks "is this the user's own personal org" through the same lookup, so the member fallback let a corrupted intent naming the host's org pass the binding check.

## personal_org_test.go

### `TestPersonalOrgSlugIsDeterministicAndPrefixed`

- `if len(first) > 100 {`: organizations.slug is varchar(100); a slug that does not fit would fail the INSERT and take the idempotency key with it.

### `TestEnsurePersonalOrganizationDistinctPerIntent`

TestEnsurePersonalOrganizationDistinctPerIntent: two intents get two orgs. The idempotency is per intent, not global.

### `TestEnsurePersonalOrganizationReusesAConcurrentWinner`

TestEnsurePersonalOrganizationReusesAConcurrentWinner is the lost race: two core replicas poll the same REQUESTED intent, the slug's unique constraint refuses the second INSERT, and the loser must return the winner's org rather than surface the constraint violation.

- `store.orgs[900] = &Organization{ID: 900, PublicID: "org_0000000000000384", Name: PersonalOrgName, Slug: slug}`: The "winner" is already in the store under the deterministic slug, and the lookup is forced to miss it once so the code takes the INSERT path and hits the unique constraint — exactly the production race.

### `raceStore`

raceStore makes the first slug lookup miss so the caller races into the INSERT and loses on the unique constraint.

### `TestEnsurePersonalOrganizationDoesNotGuessWhenTheLookupFails`

TestEnsurePersonalOrganizationDoesNotGuessWhenTheLookupFails: an unreadable lookup means "we do not know whether an org exists". Creating one anyway is how a user ends up with two personal orgs.

### `TestEnsurePersonalOrganizationArchivesOnOwnerGrantFailure`

TestEnsurePersonalOrganizationArchivesOnOwnerGrantFailure: an org with no owner already violates the owner-floor invariant (R8), so it is archived rather than left live. The ROW survives, so the retry reuses it — which is what keeps PP-6/BS-4 true on the failure path.

- `store.memberUpsertErr = nil`: The retry finds the archived row and reuses it: no second public_id.
- `if got.IsArchived() {`: AND THE HEALED ORG IS LIVE AGAIN. The archive was a consequence of the transient failure, so a retry that fixes the cause must also clear it — otherwise `handleProvisionedCore` reads Archived == true and terminalizes the intent through `notAdmissible`, and an operator has to unarchive by hand an org whose only problem already resolved itself.

### `TestAFailedReReadAfterUnarchivingReturnsTheLiveOrg`

TestAFailedReReadAfterUnarchivingReturnsTheLiveOrg: the unarchive has COMMITTED when the re-read fails. Returning the snapshot the heal came in with handed the caller a pointer that still said ARCHIVED for a row the database held live — and `handleProvisionedCore` reads that flag for admissibility, so a transient re-read failure terminalized the intent for an org that was fine. The caller must get what is now true: the same org, live, plus the error that makes the driver retry the mirror.

- `store.afterSetArchived = func() { store.getByIDErr = errors.New("connection reset by peer") }`: Interrupt exactly at the re-read that follows the unarchive: the hook runs right after SetOrganizationArchived, and the knob fails the next lookup.

### `TestTwoIntentsForOneOwnerConvergeOnOneOrg`

TestTwoIntentsForOneOwnerConvergeOnOneOrg is PP-4: two concurrent first-key creations by the same zero-org user must converge on ONE personal org.

They normally carry DIFFERENT intent ids, so the per-intent slug does not converge them — each would mint its own org, and BS-4/BS-5 forbid retiring either public_id, so the user would permanently own two personal orgs with their spend split across both.

### `TestDifferentOwnersGetDifferentPersonalOrgs`

TestDifferentOwnersGetDifferentPersonalOrgs guards the PP-4 lookup against over-reach: convergence is per OWNER, not global.

### `TestKnownOrgIDWinsOverEverythingElse`

TestKnownOrgIDWinsOverEverythingElse: a PP-6 operator retry carries the org the intent already published. Resolving a DIFFERENT row for such an intent would adopt a second subject for a handshake that already committed to one.

The named org carries THIS intent's derived slug, which is the state a real retry finds: the org was minted by this intent, and the retry is re-asserting the work around it. (The fixture previously used an arbitrary `personal-…` slug and no membership, which describes a user owning TWO personal orgs — a state BS-4/BS-5 make unrecoverable and that this whole file exists to prevent. The knownOrgID guard now refuses it, correctly.)

- `decoy, err := svc.EnsurePersonalOrganization(context.Background(), earlierIntent, 42, 0)`: A personal org the owner is already a member of, minted by an EARLIER intent — what the PP-4 owner lookup (layer 3) would otherwise return.
- `slug, err := PersonalOrgSlug(testIntentID)`: The org THIS intent names, carrying this intent's own derived slug.

### `TestKnownOrgIDMustNotAdoptAnotherUsersPersonalOrg`

TestKnownOrgIDMustNotAdoptAnotherUsersPersonalOrg is the half a prefix check cannot cover, and the reason the guard is a BINDING check rather than a SHAPE check.

`personal-…` is a shape. Other users' personal orgs already carry it, so a corrupted `intent.OrganizationID` pointing at one sails through a prefix test and reconcilePersonalOrg grants the wrong user RBAC OWNER over it. That is the same privilege escalation the finding describes, merely aimed at a victim that happens to be personal.

- `victim, err := svc.EnsurePersonalOrganization(context.Background(), victimIntent, 7, 0)`: User 7's personal org, minted legitimately by user 7's own intent.
- `got, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, victim.ID)`: User 42's intent, corrupted to name user 7's org.

### `TestKnownOrgIDMustBePersonalBeforeGrantingOwnership`

TestKnownOrgIDMustBePersonalBeforeGrantingOwnership.

The knownOrgID fast path is the ONLY one of the three that resolves an org by raw numeric id: layer 2 looks up the intent's own derived slug and layer 3 filters on IsPersonalOrgSlug, so both are safe by construction. This one handed whatever row that id named straight to reconcilePersonalOrg, which grants ownerUserID RBAC OWNER. A wrong id — a corrupted intent row, a bad backfill, or a future admin-edit path over auth's intent store — therefore meant "silently make an arbitrary user the owner of an arbitrary organization", which is a privilege escalation with a data-integrity bug as its trigger.

The oracle is what must NOT have happened: no membership row, no mirrored RBAC role, and no org.upsert re-enqueue for the victim org.

- `victim := &Organization{ID: 900, PublicID: "org_0000000000000384", Name: "Acme Corp", Slug: "acme-corp-7f3a"}`: An ordinary shared organization with nothing to do with user 42.
- `if len(store.orgs) != 1 {`: It must REFUSE, not recover. Falling through to the slug/owner lookups would mint a second org for an intent that already published one, which is the BS-4 violation the knownOrgID branch exists to prevent — and neither BS-4 nor BS-5 lets us retire the extra public_id afterwards.

### `TestReconcileReAssertsTheSnapshotAndTheGrant`

TestReconcileReAssertsTheSnapshotAndTheGrant: the resume path must re-enqueue the org.upsert snapshot, not just confirm the row. An org whose snapshot enqueue failed is invisible to auth, so PP-3's read-back could never pass and the intent would sit until its deadline.

### `TestPostInsertFailureIsReportedAsIncomplete`

TestPostInsertFailureIsReportedAsIncomplete: a failure AFTER the row exists must be distinguishable from a failed INSERT. Reporting it as an insert failure tells an operator to look for a missing organization that is in fact present, and drives the intent to FAILED(core_insert) which asserts no wallet can exist (PP-7).

### `uniqueOwnerStore`

uniqueOwnerStore is uq_organizations_personal_owner in a fake: one personal org per owner, refused at the owner-column write exactly where the real index refuses it. missOwnerLookups makes the owner lookup miss, which is the replica that read "no personal org" before the other replica committed.

### `TestALosingIntentConvergesOnTheWinnersOrg`

TestALosingIntentConvergesOnTheWinnersOrg is the half of PP-4 the index alone does not finish. Two intents for one owner race: both insert, the second's owner-column write is refused, and it reports incomplete. Its next cycle resolves its OWN slug first (the driver never learned an org id for it), so without a guard at that step it would retry against its own row and lose to the same index until its deadline, leaving the user two live personal orgs. The retry must converge on the winner and archive the loser.

- `store.missOwnerLookups = 1`: The other replica read "no personal org" before the winner's owner column was committed, inserted its own row, granted the membership, and lost on the owner write.
- `got, err := svc.EnsurePersonalOrganization(ctx, secondIntent, 42, 0)`: The next cycle for the losing intent: its own slug resolves first.
- `again, err := svc.EnsurePersonalOrganization(ctx, secondIntent, 42, 0)`: And it stays converged on every later cycle.

### `archiveFailingStore`

archiveFailingStore fails the next N archive writes, on top of the unique owner guard, so the losing intent's convergence can be interrupted at the one step whose failure used to be swallowed.

### `TestAFailedArchiveOfTheLoserHoldsTheIntent`

TestAFailedArchiveOfTheLoserHoldsTheIntent: converging on the winner while the loser's archive failed used to succeed anyway, and the driver then advanced the intent — so the duplicate personal org stayed live forever, because this path never runs again for an intent past REQUESTED. The failure must be reported as incomplete (held, retried), and the retry must finish the job.

- `store.failArchives = 1`: The retry finds the loser, but cannot archive it this cycle.
- `got, err = svc.EnsurePersonalOrganization(ctx, secondIntent, 42, 0)`: The next cycle finishes: winner returned, loser archived.

### `TestAUserWhoJoinedAnOrganizationMeanwhileGetsPersonalOrg`

- `store.orgs[500] = &Organization{ID: 500, PublicID: "org_00000000000001f4", Name: "Acme", Slug: "acme"}`: Between the intent's admissibility check and this cycle, user 42 accepted an invitation to a real organization.
- `store.orgs[500].ArchivedAt = ptrTime(time.Now())`: An ARCHIVED ordinary org does not count: the user cannot use it.

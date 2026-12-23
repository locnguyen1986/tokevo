# tokevo-services/services/core/internal/handlers/people/adminusers: tests

## admin_errors_test.go

### `refusingRBAC`

refusingRBAC answers every change with err.

### `TestImpersonationLookupFailureIsNotNotFound`

An outage must not tell the operator that the account does not exist.

## impersonate_owner_test.go

Impersonating an org's owner is the ONLY way a platform operator reaches an org's internals once the wall is up, so its refusals matter as much as its success: an org with no owner must not silently resolve to some other member, and a disabled deployment must not mint a session at all.

### `tokenIssuerFake`

tokenIssuerFake records what an impersonation session was minted for.

### `TestImpersonateOrganizationOwnerMintsForTheRecordedOwner`

- `if _, ok := body["refresh_token"]; ok {`: Nothing could redeem one, and a refreshed token would drop the impersonator's identity.

### `TestImpersonateOrganizationOwnerRefusesOrphanedOrg`

An orphaned org must fail loudly. Falling back to "some admin" would hand the platform a way back into an org the wall says it cannot enter.

### `TestImpersonateOrganizationOwnerRefusesSelfImpersonation`

The self-impersonation guard compares ids numerically. A formatted-string comparison would still work here, but it silently fails open for any principal id that isn't a bare integer.

### `TestImpersonateOrganizationOwnerRefusesWhenOwnerAccountIsGone`

An org whose owner_id points at an account that no longer exists is unenterable and must say so, rather than minting a session for nobody. The FK is ON DELETE SET NULL so this is normally impossible — but a mirror lag or a restored backup can produce it, and the 404 is what tells the operator to assign a new owner.

- `missingOwner := uint(4242)`: not in the user repo fake

## org_invite_test.go

### `inviteDirFake`

inviteDirFake is a contract.OrgInviteDirectory that records what it was asked to do, so a test can assert an invitation was NOT consumed.

### `TestCreateOrgInvite_RefusesAnArchivedOrganization`

An archived organization is decommissioned, and ListUserOrganizations filters archived orgs out — so an invitation into one produces a membership its own holder cannot see. Verified live before the guard: the invite was accepted.

### `TestCreateOrgInvite_AllowsALiveOrganization`

- `if resp.Data.InviteToken == "" || resp.Data.AcceptURL == "" {`: The token is shown once, on create, because there is no mail sender — so a create response without it leaves the admin nothing to share.

### `TestAcceptInvite_RefusesAnArchivedOrgWithoutConsumingTheToken`

The org may be archived between issue and acceptance. Rejecting must not burn the token: unarchiving has to leave the invitation usable, or archiving briefly would silently void every outstanding invitation.

### `TestAcceptInvite_RequiresACallerEmail`

A caller with no resolvable email cannot be matched against an invitation, and must not be admitted on the strength of the token alone.

### `TestCreateOrgInvite_RefusesSomebodyAlreadyInTheOrganization`

Somebody already in the organization does not need an invitation, and issuing one would let an admin re-role an existing member through a path that skips the roster's own rules.

The lookup is two indexed queries — address to user id, then membership — rather than walking the roster and fetching each member's account, which was O(roster) sequential round trips on a path hit every time an admin invites somebody.

### `TestCreateOrgInvite_AllowsAKnownUserFromAnotherOrganization`

An address that belongs to a known user who is NOT in this organization is invitable — the membership check must be scoped to the org, not global.

## organization_members_admin_test.go

### `callerCtx`

callerCtx is orgCtx acting as a specific user of org 7.

### `seedPeople`

Roster of org 7: 1 owner, 2 and 3 admins, 4 billing admin, 5 and 6 members.

### `TestMemberWritesEnforceThePeopleMatrix`

The handlers route every member write through authorizeMemberMutation and map its refusals to 403 with the typed code.

### `TestRosterIncludeTeamsShape`

- `c, rec = callerCtx(1, http.MethodGet, "", nil)`: Without include, no teams key at all.

### `TestRosterHidesDisabledMembersFromNonAdmins`

Disabled members are listed for the owner and admins, hidden from others.

## organization_members_sync_test.go

The People writes' 200/202/409 answers, the roster's sync_state and is_self, and the last_login_at gate (M4).

### `stubMemberSync.LatestMemberStateFact`

LatestMemberStateFact: the stub's facts are not kept per member; the newest one recorded stands for it (the handler tests act on one member at a time).

### `TestRetriedPendingDisableAnswersFromTheOutstandingFact`

A retry of a pending disable changes nothing in core, and still answers from auth: 202 while the first call's fact is outstanding, 409 when auth refused it, 200 only once it is applied.

### `TestRosterLastLoginAtOnlyForOwnerAndAdmins`

M4: last_login_at is listed for the owner and admins, never for an ordinary member.

## organization_roster_test.go

### `rosterUserRepo`

rosterUserRepo is a user.Repository that records how the roster handler resolves profiles: the batched List is the path under test, and any per-row FindByID is the N+1 the handler must not fall back into.

### `fakeSuspended`

fakeSuspended stands in for auth's platform-wide suspended set. The real client answers every suspended account, members of this org or not.

### `TestMemberDirectoryResolvesProfilesInOneBatch`

TestMemberDirectoryResolvesProfilesInOneBatch: three roster rows cost one profile read, not three; the display name prefers name, then username; a user the repository no longer returns (soft-deleted) renders with neither email nor name so the client falls back to its placeholder.

- `}}`: 44 is soft-deleted: absent from every repository read.

### `TestMemberDirectorySurvivesAProfileReadFailure`

TestMemberDirectorySurvivesAProfileReadFailure: the roster is the authoritative answer; a failed profile batch degrades to bare rows instead of failing the request.

### `TestMemberDirectoryHidesSuspendedAccounts`

TestMemberDirectoryHidesSuspendedAccounts: a member auth has suspended is not listed, the lookup is one call however large the roster, a suspended account outside the org changes nothing, and the profile batch no longer asks about the hidden member.

### `TestSuspendedMembersListing`

TestSuspendedMembersListing: the admin listing returns exactly the members the roster hides, flagged, and ignores suspended accounts outside the org.

### `TestSuspendedMembersListingDoesNotDegrade`

TestSuspendedMembersListingDoesNotDegrade: where the roster lists everyone when auth cannot answer, this listing must fail — an empty list would read as "nobody is suspended".

### `TestSuspendedMembersListingWhenNobodyIsSuspended`

TestSuspendedMembersListingWhenNobodyIsSuspended: an empty set is an empty list, not an error.

### `TestMemberDirectoryListsEveryoneWhenAuthCannotSay`

TestMemberDirectoryListsEveryoneWhenAuthCannotSay: suspension refines the roster; an auth error degrades to the full roster instead of failing the page, and flags nobody.

### `TestMemberDirectoryWhenNobodyIsSuspended`

TestMemberDirectoryWhenNobodyIsSuspended: an empty set — auth answering that no account is suspended — lists every member.

### `TestMemberDirectoryWithoutSuspensionPort`

TestMemberDirectoryWithoutSuspensionPort: an unwired port (tests, auth not configured) lists every member.

## organization_test.go

### `orgStoreFake`

orgStoreFake is a minimal in-memory organization.Store for exercising the AdminOrganizationHandler active-org endpoints. Only the methods the active-org handlers touch carry real behavior; the rest are interface stubs.

### `orgStoreFake.memberTeams`

memberTeams is what ListMemberTeams returns (include=teams).

### `orgStoreFake.ListOrganizationsByEmailDomain`

interface stubs (unused by the active-org handlers)

### `orgStoreFake.GetUserIDByEmail`

GetUserIDByEmail resolves any address in usersByEmail. Org creation now requires an owner_email, so the fake has to be able to find one.

### `newHandler`

newHandler builds an AdminOrganizationHandler over the fake store. userService is nil — the active-org member list tolerates that (skips name/email enrichment).

### `orgCtx`

orgCtx builds a gin context whose AuthorizedRequest pins the active org, with optional path params and JSON body.

- `Principal: contract.Principal{OrgID: orgID, ID: 1},`: The default caller is user 1, the owner of org 7 (see newOrgStoreFake); callerCtx picks another.
- `c.Params = params`: SetAuthorizedRequest replaced c.Request with a context-augmented copy.

### `TestUpsertActiveOrgMemberRefusesANonMember`

The active-organization route changes members. It never adds one: an organization administrator could otherwise walk numeric ids and read each person's email off the roster.

### `TestUpsertAndRemoveActiveOrgMember`

- `if c.Writer.Status() != http.StatusNoContent {`: gin defers WriteHeader when there's no body, so assert on the writer's recorded status rather than the recorder code.

### `TestActiveOrgSettingsRoundTrip`

- `c, rec := orgCtx(7, http.MethodGet, "", nil)`: GET returns the active org's domains.
- `` c, rec = orgCtx(7, http.MethodPut, `{}`, nil) ``: PUT with no recognised field must not clobber the domains.

### `TestOrganizationFeaturesRoundTrip`

- `c, rec := orgCtx(0, http.MethodGet, "", gin.Params{{Key: "id", Value: "7"}})`: GET resolves every known key to its default for an untouched org.
- `` c, rec = orgCtx(0, http.MethodPatch, `{"features":{"analytics":false}}`, gin.Params{{Key: "id", Value: "7"}}) ``: PATCH a partial map: only the named key flips.
- `` c, rec = orgCtx(0, http.MethodPatch, `{"features":{"bogus":true}}`, gin.Params{{Key: "id", Value: "7"}}) ``: Unknown keys are rejected.
- `` c, rec = orgCtx(0, http.MethodPatch, `{}`, gin.Params{{Key: "id", Value: "7"}}) ``: Empty body is rejected.

### `TestCreateOrganizationSelfServe`

- `` c, rec := orgCtx(0, http.MethodPost, `{"name":"Ghost Org"}`, nil) ``: No authenticated user on the context -> unauthorized, nothing created.

### `TestListOrganizationsSelfServe`

- `c, rec := orgCtx(0, http.MethodGet, "", nil)`: No authenticated user on the context -> unauthorized.
- `store.members[mkey(7, 42)] = &organization.Member{OrganizationID: 7, UserID: 42, Role: organization.RoleMem...`: Member of org 7 only (org 1 belongs to someone else) -> sees only org 7.

### `TestCreateOrganizationRequiresAnOwnerEmail`

An organization with no owner is one nobody can administer once platform standing stops satisfying org-scoped checks, and impersonate-owner has no target to become. The platform create endpoint therefore refuses to mint one.

## person_filters_test.go

stubRepo: the People reads

### `fakeRoleAuthDir`

fakeRoleAuthDir is a fakeAuthDir that also answers the platform-role reads.

### `TestListUsersPlatformRoleAuthUnavailableIs502`

The Platform role filter must never degrade to an unfiltered page.

### `TestListUsersRowsCarryPlatformRolesAndOrgTeams`

- `repo2 := filterRepo()`: A fresh stub: the service enriches the rows it is handed in place.

### `TestFilterOrganizationsForThePicker`

- `if !reflect.DeepEqual(ids, []uint{1, 4, 2}) {`: Companies first (1, 4 by slug), the personal org last.

### `TestListUsersByIDIgnoresFiltersEvenWhenTheirReadFails`

The by-id lookup ignores every list filter, so a filter whose read is unavailable must not fail it: ids + platform_role with auth's role read down is still a 200 with exactly the asked-for person.

### `TestListUsersIncludeDisabledAndOrgDisabledFlag`

Include_disabled reaches the query only with org_id (default false: disabled members hidden), and a row's org state is on the wire as org_disabled / org_disabled_at only when the repository set it.

- `repo = filterRepo()`: No org filter: no org state on the wire.

## person_test.go

### `stubRepo`

stubRepo is the minimum persondirectory.Repository the handler needs.

### `stubRepo.lastQuery`

lastQuery captures what the handler actually asked the storage layer for, which is the only way to tell a filter pushed into the query from one applied to the page afterwards.

### `stubRepo.listCalls`

listCalls counts List calls, so a test can prove a request was refused BEFORE the storage layer ran an unfiltered query.

### `stubRepo.orgRefs`

People filters: organization and team references the stub resolves.

### `setTestPrincipal`

setTestPrincipal mirrors what the auth middleware puts on the context, so the self-targeting guards can be exercised without the middleware.

### `TestParseWindowAcceptsTheShorthandAndCapsIt`

- `{"window=365d", 91.5, 92.5},`: A 92-day ceiling, matching the analytics breakdowns.

### `TestListUsersKeepsTheOldContractAndAddsTheDirectoryColumns`

- `for _, field := range []string{"id", "email", "object", "is_admin", "enabled", "created_at", "last_login_at...`: The contract the old handler published, unchanged.
- `if row["is_admin"] != true {`: ... plus the new columns.
- `if row["primary_org"] != "Jan" {`: A real company beats the auto-provisioned personal org in the pill.

### `TestListUsersPushesTheEnabledFilterIntoTheQuery`

- `q := repo.lastQuery`: The filter must reach the storage layer, so LIMIT/OFFSET applies to the filtered set. Applying it to the page afterwards would make the total describe one page and would skip matching people outside the window.

### `TestListUsersReportsTheQueryTotalNotThePageLength`

- `repo := &stubRepo{people: []persondirectory.Person{{ID: 1}}, total: 137}`: One row returned out of a much larger filtered set: the total must describe the whole set, which is what paging depends on.

### `TestListUsersRefusesToPretendTheFilterAppliedWhenAuthIsDown`

- `if rec.Code != http.StatusBadGateway {`: Every other read on this page degrades. This one cannot: returning an unfiltered page under a filtered heading is a wrong answer, not a missing one.

### `TestGetUserAnswersTheDetailInsteadOfNotImplemented`

- `if _, ok := body["auth_organizations"]; !ok {`: Auth's mirror travels beside core's own so a sync gap stays visible.

### `TestListUserAPIKeysSurfacesAnAuthFailureAsABadGateway`

- `if rec.Code != http.StatusBadGateway {`: The keys tab has no core-owned half to fall back on, so an auth failure is reported rather than rendered as "no keys".

### `TestListUserSessionsCarriesTheDurableLoginHistory`

- `if body["cli_ephemeral"] != true {`: CLI device rows are swept, so the flag tells the console to say so rather than render an empty list as "never used the CLI".

### `TestRevokeUserSessionsDoesNotClaimSuccessWhenAuthFailed`

- `if rec.Code != http.StatusBadGateway {`: Reporting success on a security action that did not happen would be a lie; this one propagates rather than degrading.

### `TestDirectoryStatsOmitsTheSuspendedCountWhenAuthIsUnreachable`

- `if _, present := body["disabled"]; present {`: Absent, not zero: "we could not ask" is not "nobody is suspended".
